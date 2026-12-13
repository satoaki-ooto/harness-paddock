# Design

## Inherited decisions

- `docs/design/2026-12-13-shared-ledger-and-join-gates.md` — Key Design Decisions:
  - *Ledger storage location, `<repo-key>` & atomic writes* (`XDG_STATE_HOME` / `PADDOCK_LEDGER_DIR` / `--ledger-dir`, 1-file-per-event via `writeFileAtomic` without `fsync`, dotfile/`.tmp` skipping, corrupt JSON exit `1`, `<sanitized-name>-<sha256[:12]>`, canonical `cwd` fallback for `pdk memory` outside git)
  - *Fact (`verdict`) vs Derived Memory (`memory`) separation* (shared run ledger directory, strict separation by `kind`: `"verdict"` vs `"memory"`, `memory_type` in `"decision"` | `"nit"` | `"handoff"`, `body`, optional `refs`)
  - *Derived Memory resolution lifecycle* (append-only `pdk memory add` and `pdk memory list` only; defer `pdk memory resolve` and `--open-only`)
  - *Threat model* (accidental drift prevention, not adversarial same-UID tamper defense)

## Decisions

### 1. Go Package & File Boundary Contract (Parallel WI Safety)

Split Stage 2 into two cleanly disjoint parallel WIs plus one integration WI so WI-1 and WI-2 have **zero overlapping files and zero cross-symbol compile dependencies**, allowing both to run and pass `mise run ci` concurrently in separate worktrees before WI-3 integrates them:

| WI | Owned Files | Scope |
| :--- | :--- | :--- |
| **WI-1** *(Parallel A)* | `internal/paddock/repokey.go`, `repokey_test.go` | `ResolveRepoKeyOrCWD(ctx, dir)` with canonical `cwd` fallback outside git (`ResolveRepoKey` remains strictly git-only) |
| **WI-2** *(Parallel B)* | `internal/paddock/ledger.go`, `ledger_test.go` | Additive `Event` memory fields (`MemoryType`, `Body`, `Refs` keeping `LedgerSchemaVersion = 1`) and read-only `LoadAllRunEvents(ledgerRoot, repoKey)` |
| **WI-3** *(Integration)* | `internal/paddock/memory.go`, `memory_test.go`, `internal/cli/memory.go`, `memory_test.go`, `internal/cli/cli.go`, `cli_test.go` | `MemoryAddRequest`, `MemoryListRequest`, `AddMemory`, `ListMemory`, `pdk memory add\|list` CLI flags/formatting/dispatch, and verdict/memory cross-isolation tests |

**Parallel WI test helper naming contract** (to prevent symbol collisions):
- WI-1 reuses `initTestGitRepo` in `internal/paddock/repokey_test.go` and names new tests `TestResolveRepoKeyOrCWD*`.
- WI-2 prefixes new helpers/tests in `internal/paddock/ledger_test.go` with `ledger` / `TestLedger*`.
- WI-3 prefixes helpers/tests in `internal/paddock/memory_test.go` with `memory` / `TestAddMemory*` / `TestListMemory*` (reusing `initTestGitRepo`), and in `internal/cli/memory_test.go` reuses `verdictInitRepo` from `internal/cli/verdict_test.go` for git fixtures and names new tests `TestMemoryCLI*`.

### 2. Additive `Event` Fields (`schema_version = 1`) & `LoadAllRunEvents`

Extend `Event` in `internal/paddock/ledger.go` additively without bumping `LedgerSchemaVersion = 1`:

```go
type Event struct {
	// ... existing common envelope and verdict fields unchanged ...

	// Derived memory fields (Kind == "memory")
	MemoryType string   `json:"memory_type,omitempty"` // "decision" | "nit" | "handoff"
	Body       string   `json:"body,omitempty"`
	Refs       []string `json:"refs,omitempty"`
}
```

- `LedgerSchemaVersion` stays `1`; all new fields carry `omitempty` so existing `verdict` JSON output and `LoadRunEvents` remain 100% backward compatible.
- `Event.Kind` comment is updated to `// "verdict" | "memory"`.
- Add read-only `LoadAllRunEvents(ledgerRoot, repoKey string) ([]Event, error)` in `internal/paddock/ledger.go`:
  - Validates `ledgerRoot != ""` and `ledgerRepoKeyRe.MatchString(repoKey)` (same invariants as `RunEventsDir`).
  - Reads `<ledgerRoot>/<repoKey>/runs`; returns `[]Event{}, nil` when the `runs/` directory does not exist (`os.ErrNotExist`).
  - Skips non-directories, dotfiles (`.` prefix), and entries whose name fails `ValidateIdentifier`.
  - Calls `LoadRunEvents(ledgerRoot, repoKey, entry.Name())` for each valid run directory (propagating any corrupt `.json` or I/O error -> exit `1`).
  - Merges and sorts all returned events deterministically by `(parsed UTC ts ascending, lexical EventID ascending)`, matching `LoadRunEvents`.

### 3. Canonical `cwd` Fallback (`ResolveRepoKeyOrCWD`)

Add `ResolveRepoKeyOrCWD(ctx context.Context, dir string) (string, error)` in `internal/paddock/repokey.go`:

```go
func ResolveRepoKeyOrCWD(ctx context.Context, dir string) (string, error)
```

- Defaults empty `dir` to `"."`.
- Both `ResolveRepoKey` and `ResolveRepoKeyOrCWD` delegate to a shared internal helper `resolveRepoKeyWith(ctx, dir, runner)`:
  - `ResolveRepoKey` passes the existing `runCmd` seam unchanged (preserving its existing behavior, seam, and non-git rejection for `pdk verdict record|list`).
  - `ResolveRepoKeyOrCWD` passes a package-level testable seam `repoKeyGitCmd` (backed by `exec.CommandContext` with `LC_ALL=C` and `LANGUAGE=C` appended to `os.Environ()`) to `resolveRepoKeyWith` rather than calling `ResolveRepoKey` directly, so `git`'s `"not a git repository"` error message is never localized via gettext under non-English locales.
- When `resolveRepoKeyWith(ctx, dir, repoKeyGitCmd)` succeeds (normal repo, linked `git worktree`, or bare repo), `ResolveRepoKeyOrCWD` returns the exact git `<repo-key>` so `pdk memory` and `pdk verdict` share the same ledger namespace.
- Falls back to canonical `cwd` **only** when `resolveRepoKeyWith(ctx, dir, repoKeyGitCmd)` fails because `git rev-parse` reports that `dir` is not a git repository (`ctx.Err() == nil` and `strings.Contains(strings.ToLower(err.Error()), "not a git repository")`): resolves `absDir, err := filepath.Abs(dir)` and `canonical, err := filepath.EvalSymlinks(absDir)`, then returns `FormatRepoKey(filepath.Base(canonical), canonical), nil`.
- Any other error from `resolveRepoKeyWith` (missing `git` binary, dubious ownership / `safe.directory`, corrupt `.git`, context cancellation/deadline, `filepath.EvalSymlinks` failure, etc.) MUST NOT fall back and is returned directly as an error (CLI exit `1`).

### 4. Memory Domain Service Contract (`internal/paddock/memory.go`)

Export request structs and functions reusing `ErrInvalidInput` (defined in `internal/paddock/verdict.go`, same `package paddock`):

```go
type MemoryAddRequest struct {
	Type       string
	Body       string
	RunID      string
	WorkItemID string
	Refs       []string
	Role       string
	Mode       string
	LedgerDir  string
	StateFile  string
	PaneID     string
	CWD        string
}

type MemoryListRequest struct {
	RunID      string
	WorkItemID string
	Type       string
	LedgerDir  string
	CWD        string
}

func AddMemory(ctx context.Context, req MemoryAddRequest, fetchSnapshot func(context.Context) (Snapshot, error)) (Event, string, error)
func ListMemory(ctx context.Context, req MemoryListRequest) ([]Event, error)
```

**`AddMemory` validation & resolution rules**:
- Input validation (all failures wrap `ErrInvalidInput` -> CLI exit `2`, writing no file):
  - `req.Type` must be `"decision"`, `"nit"`, or `"handoff"`.
  - `strings.TrimSpace(req.Body)` must be non-empty (preserves original `req.Body` value when valid).
  - If `req.RunID != ""`, must pass `ValidateIdentifier`.
  - If `req.WorkItemID != ""`, must pass `ValidateIdentifier`.
  - If `req.Mode != ""`, must be `"fleet"` or `"swarm"`.
  - Each entry in `req.Refs` must pass `validateRef` (non-empty, `<= 256` bytes, no ASCII control characters, reused from `internal/paddock/identity.go`).
- Context resolution:
  - Under `HERDR_ENV == "1"`, call `pc, err := ResolvePaneContext(ctx, req.StateFile, req.PaneID, fetchSnapshot)`.
    - If `err == nil` (verified pane context available):
      - **Different `--run` override (`req.RunID != "" && req.RunID != pc.RunID`)**: Clear all pane-derived attributes (`AttemptID`, `Workflow`, `Slot`, `PaneID`) and use only explicit flags (`RunID: req.RunID`, `WorkItemID: req.WorkItemID`, `ActorRole: req.Role`, `OriginMode: req.Mode`) so another run's ledger is never polluted with the original pane's `attempt_id`/`workflow`/`slot`/`pane_id` or identity defaults.
      - **Same run (`req.RunID == "" || req.RunID == pc.RunID`)**: Populate defaults from `pc` (`RunID`, `WorkItemID`, `ActorRole`, `OriginMode`, `AttemptID`, `Workflow`, `Slot`, `PaneID`), with explicit non-empty flags (`req.WorkItemID`, `req.Role`, `req.Mode`) overriding the corresponding defaults. If `req.Role != "" && req.Role != pc.Role`, clear `Slot` (`""`) to prevent an `actor_role`/`slot` contradiction.
    - If `err != nil` (untracked, unanchored, stale pane, unset `HERDR_PANE_ID`, or snapshot error): do NOT fail closed; fall back cleanly to explicit flags (`PaneID`, `Workflow`, `Slot`, `AttemptID` remain empty).
  - Outside Herdr (`HERDR_ENV != "1"`): use explicit flags directly (`PaneID`, `Workflow`, `Slot`, `AttemptID` remain empty).
  - After resolution:
    - If resolved `RunID == ""`, return `fmt.Errorf("%w: --run is required when no verified pane run_id is available", ErrInvalidInput)` (exit `2`).
    - If resolved `OriginMode == ""`, normalize to `"fleet"`.
    - `ActorRole` is optional (may remain `""` when neither `--role` nor pane context supplies one).
    - `Provenance` is intentionally left `""` (`omitempty`) on `kind: "memory"` events.
- Persistence:
  - Resolve `<repo-key>` via `ResolveRepoKeyOrCWD(ctx, cwd)` (defaulting empty `CWD` to `"."`).
  - Resolve `ledgerRoot` (`req.LedgerDir`, falling back to `DefaultLedgerRoot()`).
  - Set `ev.Kind = "memory"`, `ev.MemoryType = req.Type`, `ev.Body = req.Body`, `ev.Refs = req.Refs`, and call `WriteEvent(ledgerRoot, repoKey, ev)`.

**`ListMemory` validation & filtering rules**:
- Input validation (all failures wrap `ErrInvalidInput` -> CLI exit `2`):
  - If `req.RunID != ""`, must pass `ValidateIdentifier`.
  - If `req.WorkItemID != ""`, must pass `ValidateIdentifier`.
  - If `req.Type != ""`, must be `"decision"`, `"nit"`, or `"handoff"`.
- Querying:
  - Resolve `<repo-key>` via `ResolveRepoKeyOrCWD(ctx, cwd)`.
  - Resolve `ledgerRoot` (`req.LedgerDir`, falling back to `DefaultLedgerRoot()`).
  - Load events via `LoadRunEvents(ledgerRoot, repoKey, req.RunID)` when `req.RunID != ""`, or `LoadAllRunEvents(ledgerRoot, repoKey)` when `req.RunID == ""`.
  - Filter strictly to `ev.Kind == "memory"`, plus optional `ev.WorkItemID == req.WorkItemID` and `ev.MemoryType == req.Type`.
  - Always return an initialized empty slice (`[]Event{}`) rather than `nil` so `--json` encodes `[]` (never `null`).

### 5. CLI Contract (`internal/cli/memory.go` & `internal/cli/cli.go`)

- Wire `case "memory": return runMemory(prog, args[1:], stdout, stderr)` in `internal/cli/cli.go` and add `memory` to `printUsage`.
- Subcommands:
  - `pdk memory add --type decision|nit|handoff --body <text> [--run <id>] [--wi <id>] [--ref <ref>...] [--role <role>] [--mode fleet|swarm] [--ledger-dir <dir>] [--state-file <path>] [--json]`
  - `pdk memory list [--run <id>] [--wi <id>] [--type decision|nit|handoff] [--ledger-dir <dir>] [--json]`
- Repeatable `--ref` flag implemented with a local `stringSliceFlag` (`flag.Value`) in `internal/cli/memory.go`.
- Exit codes (consistent with `internal/cli/verdict.go`):
  - `0`: success (`-h`/`--help` on `pdk memory` also exits `0`).
  - `2`: unknown subcommand, flag parse error, extra positional arguments (`fs.NArg() > 0`), or `errors.Is(err, paddock.ErrInvalidInput)`.
  - `1`: all other errors (ledger I/O, corrupt JSON event files, `cwd` symlink resolution failure).
- Output formatting:
  - `--json`: indented JSON (`Event` for `add`; `[]Event` for `list`, encoding empty results as `[]`).
  - Text output: single-line confirmation for `add` (`recorded memory_type=... run_id=... event_id=... file=...`); `tabwriter` table for `list` (`TS`, `TYPE`, `RUN`, `WI`, `ROLE`, `BODY`, `REFS`, `EVENT`) applying `escapeForTerminal` to user-controlled text fields (`Body`, `Refs`, `ActorRole`).

## Risks / Trade-offs

- **Best-effort `HERDR_ENV=1` fallback silently hides a stale pane on `pdk memory add`** → Intentional per Design Doc: derived memory never affects Join Gate evaluation, so allowing an operator or stale pane to record a note via explicit `--run` avoids blocking note capture during handoffs. Strict fail-closed provenance remains enforced on `pdk verdict record`.
- **Cross-run scan in `pdk memory list` without `--run`** → Reading all runs under `<ledger-root>/<repo-key>/runs/` is O(total events in repo) and fails with exit `1` if any run contains a corrupt `.json` event file. Acceptable for Phase 2a's single-host file-per-event ledger; callers needing scoped reads pass `--run <id>`.
- **No `pdk memory resolve` / `--open-only`** → Explicitly out of scope for Phase 2a per Design Doc and Issue #37.

## Escalation

<!-- Empty. Record here and stop if implementation hits a Design Doc Revisit Trigger. -->
