# Design

## Inherited decisions

- `docs/design/2026-12-19-approval-history.md` — Key design decisions (all locked; none reopened):
  - *Provide observations for external analysis* — Paddock records and lists only. It does no aggregation, ranking, `eval` or `max_scope`.
  - *Record once after the interaction* — one submission appends one event. Paddock does no automatic retry or deduplication, and a retry after an interrupted write can duplicate an event.
  - *Preserve unknowns without follow-up* — every dimension has an explicit `unknown`, and nothing is inferred.
  - *Separate the approval stream from run events* — a dedicated `<ledger-root>/approvals/events/` stream with its own record type, schema version, reader and writer. The run schema stays unchanged and Paddock creates no synthetic runs.
  - *Use a user-wide history with optional context* — one history per ledger root, independent of cwd, Git, Herdr and runs.
  - *Store only structured fields* — code-defined enumerations only. Paddock never stores raw commands, arguments, paths, dialog text, rule strings, labels or explanations.
  - *Keep approval handling with humans and harnesses* — Paddock sends no keys, does not approve or enforce, and installs no hooks.
- `docs/design/2026-12-13-shared-ledger-and-join-gates.md` (via archived change `36-shared-event-ledger`):
  - Ledger root selection: `--ledger-dir` > `PADDOCK_LEDGER_DIR` > `$XDG_STATE_HOME/paddock/ledger` > `~/.local/state/paddock/ledger` (`DefaultLedgerRoot`, `internal/paddock/ledger.go:59-71`).
  - Atomic publication through `writeFileAtomic` (`internal/paddock/state.go:144-164`): a temp file `.state-*.tmp` in the target directory plus `rename`, with no `fsync`.
  - Readers skip dotfiles, `*.tmp`, non-`.json` files and subdirectories. A corrupt `.json` file fails the whole read.
  - Threat model: the design prevents accidental drift. It does not defend against tampering by the same UID.
- Design Doc §Optional repository correlation: the identifier must be opaque, stable within one ledger root and shared across linked worktrees. It must not use the name-bearing `<repo-key>`. Anonymity is not promised.

## Decisions

### 1. File boundaries and work items (parallel safety)

| WI | Owned files (exclusive) | Depends on | Scope |
|---|---|---|---|
| **WI-1** (parallel A) | `internal/paddock/approval.go`, `internal/paddock/approval_test.go`, `internal/paddock/approval_unix_test.go` (`//go:build unix`) | existing code only | Schema types, enumerations, strict payload parser and validator, writer, loader, ordering, permissions, and the isolation test against memory, verdict and gate |
| **WI-2** (parallel B) | `internal/paddock/approval_repo.go`, `internal/paddock/approval_repo_test.go`, `internal/paddock/repokey.go` (extract one unexported helper only) | existing code only | Opt-in repository correlation key and the per-ledger-root secret |
| **WI-4** (parallel C) | `README.md`, `AGENTS.md` | the locked contract in this document | Command reference for `pdk approval record|list` and the AGENTS.md Layout and CLI surface entries |
| **WI-3** (after WI-1 and WI-2 integrate) | `internal/cli/approval.go`, `internal/cli/approval_test.go`, `internal/cli/cli.go` (dispatch case and one usage line), `internal/cli/cli_test.go` (usage assertion only) | WI-1, WI-2 | CLI flags, stdin payload, output, exit codes, the no-echo guarantees, and end-to-end Done-when tests |

- WI-1 and WI-2 share no symbols. WI-2 returns a plain `string`, and WI-1 validates its format with its own regexp. Either can pass `mise run ci` alone.
- Symbol prefixes inside `package paddock`:
  - WI-1 uses `approval*` / `Approval*` and never starts a name with `approvalRepo`.
  - WI-2 uses `approvalRepo*` / `ApprovalRepo*` only.
- Test helper prefixes:
  - WI-1: `approvalTest*`
  - WI-2: `approvalRepoTest*` (it may call the existing `initTestGitRepo` / `initGitRepoAt` in `repokey_test.go` read-only)
  - WI-3: `approvalCLITest*`
- No WI may modify `ledger.go`, `verdict.go`, `memory.go`, `gate.go`, `gate_check.go`, `context.go`, `state.go`, `skills/paddock/SKILL.md`, `docs/workflow/**`, `.paddock/**`, `docs/memo/**` or `docs.local/**`.
- `skills/paddock/SKILL.md`, `docs/workflow/team-development.md` and `.paddock/workflows/issue-to-pr.md` are workflow adoption, so they belong to Stage 2.

*Alternative rejected*: putting the CLI in WI-1. `internal/cli/approval.go` cannot compile without the WI-1 and WI-2 symbols, so the per-WI `mise run ci` would fail until integration.

### 2. Storage and persistence contract (WI-1)

```go
const ApprovalSchemaVersion = 1

func ApprovalEventsDir(ledgerRoot string) (string, error)                // <ledgerRoot>/approvals/events; error if ledgerRoot == ""; no I/O
func WriteApproval(ledgerRoot string, ev ApprovalEvent) (ApprovalEvent, error)
func LoadApprovals(ledgerRoot string) ([]ApprovalEvent, error)           // always non-nil slice
```

- **Layout**: `<ledger-root>/approvals/events/<unixnano>-<16hex>.json`, one immutable file per event.
- **No collision with the run ledger**: `approvals` can never match `ledgerRepoKeyRe` (`ledger.go:24`), because that pattern requires a `-<12hex>` suffix. Run readers only open `<root>/<repo-key>/runs/...`, so they never see approval files, and approval code never opens run directories.
- **Event ID and time**: `WriteApproval` captures `now := time.Now().UTC()` once and draws 8 bytes from `crypto/rand`, then sets:
  - `schema_version = ApprovalSchemaVersion`
  - `event_id = fmt.Sprintf("apv-%d-%s", now.UnixNano(), hex16)`, matching `^apv-[0-9]{1,19}-[0-9a-f]{16}$`
  - `ts = now.Format(time.RFC3339Nano)`, always UTC with a trailing `Z`
  - filename `fmt.Sprintf("%d-%s.json", now.UnixNano(), hex16)`
- **Writer input**: any caller-supplied `schema_version`, `event_id` or `ts` is overwritten. Before any I/O, `WriteApproval` re-runs the full field validation (Decision 3/4), the `repository` format check (Decision 5) and the subject validation. A validation failure creates no directory and no file.
- **Atomic write**: `os.MkdirAll(eventsDir, 0o700)`, then `writeFileAtomic(eventsDir, path, data)`. `data` is `json.MarshalIndent(ev, "", "  ")` plus `\n`.
- **Permissions**:
  - Newly created directories are `0700` and files are `0600`. `MkdirAll` and `os.CreateTemp` already use `0600`, and `rename` preserves the mode.
  - A umask can only remove bits, so umask `000` still yields `0700` / `0600`. No `Chmod` is needed.
  - Pre-existing directories are not re-moded.
  - `approval_unix_test.go` sets `syscall.Umask(0)` (restored with `t.Cleanup`, and not run with `t.Parallel`) and asserts that `<root>/approvals`, `<root>/approvals/events` and each event file are exactly `0700` / `0600` when Paddock creates them.
- **Concurrency**:
  - Each submission gets its own filename, so there is no shared file and no lock.
  - Temp names are unique through `os.CreateTemp`, and `rename` within one directory is atomic.
  - Two writes collide only if both the nanosecond and the 64-bit random suffix match.
  - Mark this in the code with: `// deliberate: no O_EXCL/link publish; 64-bit random + nanos makes rename-overwrite negligible. Switch to link(2)-publish if collisions are ever observed.`
- **Deterministic order**: `LoadApprovals` sorts by parsed UTC `ts` ascending, then lexical `event_id` ascending. This is the same key as `ledgerSortEvents`, but WI-1 implements it locally and does not touch `ledger.go`.
- **Loader**:
  - A missing `events/` directory returns `[]ApprovalEvent{}, nil`.
  - It skips subdirectories, dotfiles, `*.tmp` and non-`.json` files.
  - Every `.json` file is decoded with the same strict decoder in *stored* mode (Decision 4).
  - The first failure returns `approval event file <path>: <fixed reason>` and exits `1`. The message never includes file content.
- **Isolation**:
  - A malformed approval file fails only `LoadApprovals` and `pdk approval list`.
  - Test in WI-1 (`approval_test.go`): build a hermetic Git repository and a run with one memory event and one `verified` `reviewer` `pass` verdict. Capture `ListMemory`, `ListVerdicts` and `CheckGate`. Plant a malformed `<root>/approvals/events/1-0000000000000000.json`. Assert that `LoadApprovals` errors and that all three results are deep-equal to the captures.

### 3. JSON schema v1 and enumerations (WI-1)

**Stored event and `--json` output** (field order follows the Go struct):

```json
{
  "schema_version": 1,
  "event_id": "apv-1766102400123456789-0123456789abcdef",
  "kind": "approval",
  "ts": "2026-12-19T00:00:00.123456789Z",
  "harness": "agy",
  "request_kind": "command",
  "operation": "git",
  "offered": [
    {"choice": "once"},
    {"choice": "session", "match": "prefix"},
    {"choice": "persistent", "match": "prefix"},
    {"choice": "deny"}
  ],
  "recommendation": "once",
  "choice": "unknown",
  "choice_source": "unknown",
  "effective_scope": {"duration": "unknown", "match": "unknown", "target": "unknown"},
  "subject": {"run_id": "r-abc", "role": "coder"},
  "repository": "rc1-0123456789abcdef0123456789abcdef"
}
```

**Go types:**

```go
type ApprovalOption struct {
    Choice string `json:"choice"`
    Match  string `json:"match,omitempty"`
}
type ApprovalScope struct {
    Duration string `json:"duration"`
    Match    string `json:"match"`
    Target   string `json:"target"`
}
type ApprovalSubject struct {
    RunID string `json:"run_id,omitempty"`
    Role  string `json:"role,omitempty"`
}
type ApprovalEvent struct {
    SchemaVersion  int               `json:"schema_version"`
    EventID        string            `json:"event_id"`
    Kind           string            `json:"kind"` // always "approval"
    Timestamp      string            `json:"ts"`
    Harness        string            `json:"harness"`
    RequestKind    string            `json:"request_kind"`
    Operation      string            `json:"operation"`
    // Offered: nil = unseen/partial (null); non-nil empty = confirmed none ([]); non-empty = full list.
    Offered        []ApprovalOption  `json:"offered"` // no omitempty: nil marshals as null
    Recommendation string            `json:"recommendation"`
    Choice         string            `json:"choice"`
    ChoiceSource   string            `json:"choice_source"`
    EffectiveScope ApprovalScope     `json:"effective_scope"`
    Subject        *ApprovalSubject  `json:"subject,omitempty"`
    Repository     string            `json:"repository,omitempty"`
}
```

The parser must produce `[]ApprovalOption{}` (non-nil) for `[]` and `nil` for `null`. A round-trip test locks the three states byte for byte.

**Enumerations** (closed sets in `approval.go`; `unknown` is always allowed except where noted):

| Field | Allowed values |
|---|---|
| `kind` | `approval` (required, exact) |
| `harness` | `claude`, `agy`, `devin`, `droid`, `pi`, `pig`, `octet`, `unknown` |
| `request_kind` | `command`, `file_read`, `file_write`, `network`, `mcp_tool`, `workspace_trust`, `unknown` |
| `operation` | `git`, `gh`, `go`, `mise`, `make`, `npm`, `npx`, `pnpm`, `yarn`, `cargo`, `python`, `node`, `docker`, `kubectl`, `curl`, `wget`, `ssh`, `rm`, `pdk`, `herdr`, `wt`, `openspec`, `unknown` |
| `offered[].choice` | `once`, `session`, `persistent`, `deny` (**no `unknown`**: an option whose meaning cannot be mapped makes the list not fully observed, so record `offered: null`) |
| `offered[].match` | `exact`, `prefix`, `pattern`, `any`, `unknown` |
| `recommendation` | `once`, `session`, `persistent`, `deny`, `none`, `unknown` |
| `choice` | `once`, `session`, `persistent`, `deny`, `unknown` |
| `choice_source` | `observed`, `human_report`, `unknown` |
| `effective_scope.duration` | `once`, `session`, `persistent`, `unknown` (no `deny`: a refusal is a choice, never a duration) |
| `effective_scope.match` | `exact`, `prefix`, `pattern`, `any`, `unknown` |
| `effective_scope.target` | `command`, `file`, `directory`, `worktree`, `repository`, `host`, `tool`, `unknown` |

- **`none` vs `unknown`**: `recommendation: "none"` means the observer knows no recommendation was given. `"unknown"` means it was not observed. Both round-trip as distinct values.
- **Harness drift guard**: a WI-1 test asserts that every key of `agentProfiles` (`agents.go:22-30`) is in the `harness` set.
- **Schema evolution**: adding, removing or renaming any enum value or field bumps `ApprovalSchemaVersion`. The loader accepts versions `1..ApprovalSchemaVersion`, so an older binary fails visibly with `unsupported schema_version` instead of reporting an invalid value.
- **No cross-field checks** beyond Decision 4. In particular:
  - `recommendation` is not required to appear in `offered`.
  - `effective_scope` is not constrained by `choice`, so the observed facts round-trip independently.

### 4. Payload validation contract (WI-1 `ParseApprovalPayload`)

```go
func ParseApprovalPayload(r io.Reader) (ApprovalEvent, error) // errors satisfy errors.Is(err, ErrInvalidInput)
type ApprovalInputError struct{ /* unexported: field path, reason code, allowed values */ }
func (e *ApprovalInputError) Error() string  // built ONLY from schema constants
func (e *ApprovalInputError) Unwrap() error  // ErrInvalidInput (existing, verdict.go:14)
```

**Decoding:**
- Read at most 65536 bytes through `io.LimitReader(r, 65537)`. Larger input fails with `payload exceeds 65536 bytes`.
- The input must be exactly one JSON value: a second `Decode` must return `io.EOF`.
- Decode each object level into `map[string]json.RawMessage`. This allows checking key presence, rejecting unknown keys and telling `null` from a missing key.
- Never use `DisallowUnknownFields` alone.
- Never surface `*json.SyntaxError` or `*json.UnmarshalTypeError` text. Both map to the fixed reasons below.

**Top-level payload keys:**
- Required: `kind`, `harness`, `request_kind`, `operation`, `offered`, `recommendation`, `choice`, `choice_source`, `effective_scope`.
- Optional: `subject`.
- Anything else is rejected. That includes Paddock-assigned keys (`schema_version`, `event_id`, `ts`, `repository`), raw-content keys (`command`, `args`, `path`, `prompt`, `rule`, `label`, `text`, ...) and anything else.

**`offered`:**
- The key is required.
- The value must be JSON `null` or an array of objects.
- The scalar `"unknown"`, any string, number or boolean, and any non-object element (for example `["unknown"]`) are rejected.
- Each option object allows only the keys `choice` and `match`.
- `match` is **required** when `choice` is `session` or `persistent` (use `"unknown"` if it was not shown).
- `match` **must be absent** when `choice` is `once` or `deny`.
- **Duplicates**: two options with an identical `(choice, match)` pair are rejected (`offered[i] duplicates an earlier option`). The same choice with different matches is allowed and preserved.
- **Canonical ordering**: after validation, sort stably by choice rank (`once` < `session` < `persistent` < `deny`), then match rank (absent < `exact` < `prefix` < `pattern` < `any` < `unknown`). The stored record and its output always use canonical order, and display order is not preserved.

**Choice consistency:**
- If `offered` is non-empty and `choice != "unknown"`, at least one option must have `option.choice == choice`.
- If `offered` is `null` or `[]`, any valid `choice` is accepted (it may come from a human report).
- `choice == "unknown"` requires `choice_source == "unknown"`.
- A known `choice` requires `choice_source` to be `observed` or `human_report`.

**`effective_scope`:**
- Must be an object with exactly the keys `duration`, `match` and `target`, all required.

**`subject`** (optional; explicit only):
- If present, it must be an object with at least one of `run_id` or `role` and no other key.
- `subject: null` and `subject: {}` are rejected.
- Each value must match `^[a-z0-9][a-z0-9._-]{0,63}$`. Validate with `paddockIdentRe.MatchString` and **do not** call `ValidateIdentifier`, whose error message echoes the input (`identity.go:21`).
- There is no `pane_id` subject field, since a pane ID is not a supported identifier.

**Any other field:**
- A JSON `null` for any field other than `offered` is rejected as a type error.
- Every string value must be an exact member of its enum (case-sensitive, no trimming).
- Because operation is a closed enum, token-like values (for example `ghp_…`) are rejected.

**Diagnostics** (exhaustive forms). `<path>` comes from the schema (for example `effective_scope.match` or `offered[2].match`, where the index is generated by the parser). Rejected values and unknown key names are **never** printed:
- `invalid payload: payload exceeds 65536 bytes`
- `invalid payload: payload must be a single JSON object`
- `invalid payload: missing required field "<path>"`
- `invalid payload: unsupported field in <object-path|top-level object>; allowed fields: <comma list>`
- `invalid payload: field "<path>" must be one of: <comma list>`
- `invalid payload: field "offered" must be null or an array of option objects`
- `invalid payload: field "<path>" must be an object`
- `invalid payload: offered[<i>] duplicates an earlier option`
- `invalid payload: field "offered[<i>].match" is required when choice is session or persistent`
- `invalid payload: field "offered[<i>].match" must be omitted when choice is once or deny`
- `invalid payload: field "choice" must match an offered option when offered is nonempty`
- `invalid payload: field "choice_source" must be unknown when choice is unknown`
- `invalid payload: field "choice_source" must be observed or human_report when choice is known`
- `invalid payload: field "subject" must contain run_id and/or role`
- `invalid payload: field "subject.<run_id|role>" must match ^[a-z0-9][a-z0-9._-]{0,63}$`

**Duplicate JSON keys** are decoded last-wins. Mark this in the code with: `// deliberate: duplicate keys are last-wins; only validated enum values are ever stored or printed, so no rejected input can leak. Switch to token-level decoding if canonical-input strictness is required.`

**Stored mode** (the `LoadApprovals` path) uses the same decoder with these differences:
- It additionally requires `schema_version` (an integer in `1..ApprovalSchemaVersion`), `event_id` (matching the event-ID regex) and `ts` (RFC3339Nano, UTC, `Z` suffix).
- It allows `repository`, which must match `^rc1-[0-9a-f]{32}$`.
- It applies all payload rules, including canonical-order and duplicate checks.

### 5. Opt-in repository correlation key (WI-2)

```go
func ApprovalRepoCorrelationKey(ctx context.Context, ledgerRoot, dir string) (string, error) // "rc1-" + 32 lowercase hex
```

- **Canonical common dir**:
  - WI-2 extracts `resolveCanonicalGitCommonDir(ctx, dir string, runner cmdRunner) (string, error)` from `resolveRepoKeyWith` (`repokey.go:350-361`). It runs `git -C <dir> rev-parse --path-format=absolute --git-common-dir`, then `filepath.EvalSymlinks`.
  - `resolveRepoKeyWith` calls the helper. Its behavior and existing tests stay unchanged.
  - The approval key uses `runCmd`.
  - It has **no cwd fallback**: outside Git it returns an error.
- **Key derivation**: `HMAC-SHA256(secret, "paddock-approval-repo-v1\x00" + canonicalCommonDir)`, truncated to the first 16 bytes (32 hex), prefixed `rc1-`.
  - Linked worktrees share one common dir, so they share the key.
  - Different ledger roots have different secrets, so they produce different keys. This matches "within one ledger root".
- **Why HMAC instead of plain SHA-256**: plain `sha256(path)` can be reversed by guessing common paths such as `/home/<user>/src/<repo>`. It also equals the hash suffix of the name-bearing `<repo-key>` directory (`FormatRepoKey`, `repokey.go:431-435`), which would let anyone holding an export plus a ledger listing join back to the repository name. The keyed digest prevents both while the secret stays local. This does not promise anonymity (Design Doc).
- **Secret file**: `<ledger-root>/approvals/repo-correlation.key` contains 64 lowercase hex characters plus `\n` (32 random bytes), with mode `0600`. Its parent is created with `MkdirAll(..., 0o700)`.
- **Concurrency-safe create-if-absent**:
  1. Write the secret to a `.key-*.tmp` file in the same directory through `os.CreateTemp`.
  2. Publish it with `os.Link(tmp, final)`.
  3. On `EEXIST`, discard the temp file and read the existing file.
  4. Always remove the temp file.

  Readers never see a partial key.
- **A malformed or unreadable existing key** returns an error and is **never** regenerated automatically, since regeneration would silently split correlation.
- **Placement**: the key file lives outside `approvals/events/`, so `LoadApprovals` never reads it.
- **Tests** (hermetic Git environment, as in the archived 36 design):
  - The primary checkout and a `git worktree add` linked worktree in `t.TempDir()` produce identical keys.
  - An unrelated repository produces a different key.
  - A different ledger root produces a different key for the same repository.
  - The key matches `^rc1-[0-9a-f]{32}$` and contains neither the repository base name nor any path segment.
  - A non-Git directory returns an error.
  - Concurrent first calls (16 goroutines) all return the same key, and exactly one key file exists, with mode `0600`.

### 6. Subject context rules (WI-1/WI-3)

- Approval code never reads `HERDR_ENV`, `HERDR_PANE_ID`, `PADDOCK_RUN_ID`, `state.json` or `herdr`, and never calls `ResolvePaneContext`.
- `subject` comes only from the payload.
- WI-3 test: set `HERDR_ENV=1`, `HERDR_PANE_ID=w1:p1`, `PADDOCK_RUN_ID=r-observer` and a `--state-file`-style state with that pane anchored to a run and role. Record a payload without `subject`. Assert that:
  - the stored file and the `--json` output have no `subject` key;
  - neither contains `r-observer`, the role or `w1:p1`.

### 7. CLI contract (WI-3, `internal/cli/approval.go`)

**Dispatch** (`cli.go`):
- Add `case "approval": return runApproval(prog, args[1:], os.Stdin, stdout, stderr)`.
- Add the usage line `approval Record and list approval observations (record, list)`.
- Signature: `runApproval(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer) int`.

```
pdk approval record [--repo-context] [--ledger-dir DIR] [--json] < payload.json
pdk approval list   [--ledger-dir DIR] [--json]
```

**`record` flags:**
- `--repo-context` (bool, default false) sets `repository` from `ApprovalRepoCorrelationKey(ctx, ledgerRoot, cwd)`.
- `--ledger-dir` overrides `DefaultLedgerRoot()`.
- `--json` prints the stored event.
- There are no subject, run, role or field flags, and no positional arguments. All content comes from stdin.

**`record` order of operations:**
1. Parse flags.
2. Read stdin and call `ParseApprovalPayload`.
3. Only then resolve the ledger root.
4. If `--repo-context` is set, compute the key.
5. Call `WriteApproval`.

Invalid input therefore creates no directory, key file or event.

**`record` output:**
- Text: `recorded approval event_id=<id> ts=<ts>`.
- `--json`: the event object (indented, no file path).

**`list` behavior:**
- `list` takes only `--ledger-dir` and `--json`. It applies no filters, ignores cwd and never runs Git.
- `--json` prints the array from `LoadApprovals`; an empty history prints `[]`.
- Text output is a `tabwriter` table with the columns `TS HARNESS REQUEST OPERATION RECOMMENDATION CHOICE SOURCE EVENT`. Every value is an enum or generated ID, so no terminal escaping is needed.

**Exit codes:**
| Exit | Meaning |
|---|---|
| `0` | Success, including `-h` / `--help` (usage printed to stdout) and an empty list |
| `2` | Argument or flag parse error, unexpected positional argument, unknown `approval` subcommand, or payload validation error (`errors.Is(err, ErrInvalidInput)`). Nothing is appended. |
| `1` | Runtime failure: stdin read error, empty ledger root, I/O error, `--repo-context` resolution or key failure, or a malformed stored approval file during `list` |

**No-echo guarantee for argument parsing** (Go's `flag` package echoes input through `flag provided but not defined: -X`, `invalid boolean value "V" for -X`, `bad flag syntax: X` and similar):
- Each FlagSet uses `flag.ContinueOnError`, `fs.SetOutput(io.Discard)` and `fs.Usage = func() {}`.
- On `fs.Parse` error:
  - If `errors.Is(err, flag.ErrHelp)`, print usage to stdout and exit `0`.
  - Otherwise print exactly `<prog> approval <sub>: invalid arguments (see '<prog> approval <sub> --help')` to stderr and exit `2`.
  - **`err.Error()` is never printed.**
- `fs.NArg() > 0` prints `<prog> approval <sub>: unexpected positional argument` and never `fs.Arg(i)`. This deliberately differs from `internal/cli/memory.go:89`.
- An unknown subcommand prints `<prog> approval: unknown subcommand` with usage on stderr, and never `args[0]`.
- Payload errors print `<prog> approval record: <ApprovalInputError.Error()>`.
- `--repo-context` failures print the fixed message `<prog> approval record: --repo-context: cannot resolve repository correlation key`. They never include the cwd, Git stderr or the common dir.

**No-echo test** (WI-3): use a canary such as `ghp_CANARY0123456789abcdefABCDEF` and run each case below. Assert that the canary never appears on stdout or stderr, that the exit code is `2`, and that `<root>/approvals/events` does not exist or contains zero `.json` files.
- `--operation=<canary>`
- `--<canary>`
- `--json=<canary>`
- `-<canary>=x`
- the positional argument `<canary>`
- the subcommand `<canary>`
- a payload with `"command": "<canary>"`
- a payload with `"<canary>": "x"`
- `"operation": "<canary>"`
- `"offered": ["<canary>"]`
- `"subject": {"run_id": "<CANARY>"}`
- a malformed JSON payload containing the canary

### 8. Done-when to test mapping

| Done-when | Test (owner) |
|---|---|
| Empty list is `[]`; record the Git example outside Git and without Herdr; list from two unrelated repositories returns the same single event with an ID, UTC ts, and unknown choice and scope | CLI E2E: isolated `--ledger-dir`, cwd set to a non-Git temp dir, `HERDR_ENV` unset, then list from two `git init` repositories and compare the two outputs byte for byte (WI-3) |
| 0700 / 0600 on Unix | `approval_unix_test.go` with umask 0 (WI-1) |
| Observer context is not used as subject | Decision 6 test (WI-3) |
| Opt-in correlation, shared by linked worktrees, no name or path | Decision 5 tests (WI-2), plus a CLI check that the record has no `repository` without `--repo-context` and that the record and output contain neither repo name nor path with it (WI-3) |
| Recommendation, choice, source and scope round-trip independently; `none` differs from `unknown` | Table round-trip test (WI-1) |
| Three `offered` states, per-option match, rejection of omission, placeholder and choice-not-offered | Round-trip and rejection table (WI-1); CLI round-trip of all three (WI-3) |
| Unsupported field, raw command or token-like operation fails without append or echo, including argument parsing | Decision 7 canary test (WI-3); parser canary unit test (WI-1) |
| Concurrent submissions readable in ts and event-ID order; malformed file fails list while memory, verdict and gate stay unchanged | 32 concurrent `WriteApproval` calls, then a `LoadApprovals` count, sort and uniqueness check (WI-1); isolation test (WI-1); CLI exit `1` on a malformed file (WI-3) |

## Risks / Trade-offs

- **Coarse vocabulary** → unfamiliar UI concepts map to `unknown`, and an option list that cannot be represented becomes `offered: null`. This loses detail by design. If a retrospective needs a missing distinction, that hits the Design Doc trigger "a concrete improvement requires distinctions the vocabulary cannot express". It is not hit now.
- **Enum changes bump `ApprovalSchemaVersion`** → older binaries fail visibly (exit `1`) when listing newer records instead of silently misreporting.
- **Canonical sort of `offered`** → display order is discarded so equal observations compare equal.
- **Last-wins duplicate JSON keys** (marked `deliberate`) → stored output only ever contains validated enum values.
- **Retry after an interrupted write can duplicate an event; no `fsync`** → inherited from the Design Doc and from Phase 2a.
- **Pre-existing ledger root permissions are not tightened** → only directories and files that Paddock creates are guaranteed `0700` / `0600`, as the Done-when wording requires.
- **The correlation secret is a single point** → deleting it splits correlation, and a corrupt key fails `--repo-context` (exit `1`) without regeneration. Recording without `--repo-context` is unaffected. Publishing the secret needs hard-link support. On filesystems without it, `--repo-context` fails closed and plain recording still works.
- **Full-history load into memory** → `list` reads every file under one root. The Design Doc trigger "cannot fit the full history in memory" is not hit at Stage 1 scale.
- **Shared history across projects** → any same-UID reader of the ledger root sees cross-project metadata. This is inherited and documented, and no anonymity is promised.
- **`go test` umask manipulation is process-global** → the permission test must not call `t.Parallel()`.

## Escalation

None. No Design Doc `Revisit trigger` (docs/design/2026-12-19-approval-history.md, Key design decisions table) is hit by this design.
