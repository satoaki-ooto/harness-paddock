# Design

## Inherited decisions

- `docs/design/2026-12-13-shared-ledger-and-join-gates.md` — Key Design Decisions:
  - *Splitting Phase 2 into 2a (Pillar 3) and 2b (Pillar 4)* (Phase 2b read-only contract stability)
  - *Ledger storage location, `<repo-key>` & atomic writes* (`XDG_STATE_HOME` / `PADDOCK_LEDGER_DIR` / `--ledger-dir`, `writeFileAtomic` without `fsync`, dotfile/`.tmp` skipping, corrupt JSON exit `1`, `<sanitized-name>-<sha256[:12]>`)
  - *Fact (`verdict`) vs Derived Memory (`memory`) separation* (`kind: "verdict"`, SHA-1 40-hex & SHA-256 64-hex via `--show-object-format` + `--verify --end-of-options <in>^{commit}`)
  - *Provenance (`verified` vs `asserted`), `SetRole` anchor clearing & `origin_mode` default* (`HERDR_ENV=1` fail-closed via `ResolvePaneContext`, empty `mode` -> `"fleet"`, no backfilling `role`/`run_id`/`slot`/`workflow`, `SetRole` clears `TerminalID` on role change)
  - *Threat model* (accidental drift prevention, not adversarial same-UID tamper defense)

## Decisions

### 1. Go Package & File Boundary Contract (Parallel WI Safety)

Split Stage 1 into three cleanly bounded file groups so WI-1 and WI-2 have **zero overlapping files and zero cross-symbol compile dependencies**, allowing both to run and pass `mise run ci` concurrently in separate worktrees before WI-3 integrates them:

| WI | Owned Files | Scope |
| :--- | :--- | :--- |
| **WI-1** *(Parallel A)* | `internal/paddock/repokey.go`, `repokey_test.go`, `gitsha.go`, `gitsha_test.go`, `state.go`, `state_test.go` | `ResolveRepoKey`, `FormatRepoKey`, `NormalizeCommitSHA`, and `SetRole` `TerminalID` anchor clearing (must NOT modify `writeFileAtomic` in `state.go`) |
| **WI-2** *(Parallel B)* | `internal/paddock/ledger.go`, `ledger_test.go` | `DefaultLedgerRoot`, `LedgerSchemaVersion`, `Event`, `RunEventsDir`, `WriteEvent`, `LoadRunEvents`, deterministic ordering |
| **WI-3** *(Integration)* | `internal/paddock/verdict.go`, `verdict_test.go`, `internal/cli/verdict.go`, `verdict_test.go`, `internal/cli/cli.go`, `cli_test.go` | `ErrInvalidInput`, `VerdictRecordRequest`, `VerdictListRequest`, `RecordVerdict`, `ListVerdicts`, `pdk verdict record\|list` CLI flags, formatting, and dispatch wiring |

**Parallel WI test helper naming contract** (to prevent symbol collisions inside `package paddock`):
- WI-1 defines `initTestGitRepo(t *testing.T, objectFormat string) string` in `internal/paddock/repokey_test.go`, which WI-3's `internal/paddock/verdict_test.go` reuses directly.
- WI-2 prefixes all test helpers in `internal/paddock/ledger_test.go` with `ledger` (e.g., `ledgerTestEvent`).
- WI-3's `internal/cli/verdict_test.go` (separate package `cli`) duplicates a minimal git fixture helper.
- Every git test fixture must run hermetically with `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_DIR`/`GIT_WORK_TREE`/`GIT_COMMON_DIR` unset, and repo-local `user.name`, `user.email`, and `commit.gpgsign=false` configured.

*Alternative considered*: Placing `repokey`/`gitsha`/`ledger`/`verdict`/`state` all in WI-1 and `internal/cli/verdict.go` in WI-2. Rejected for parallel execution because `internal/cli/verdict.go` imports new `internal/paddock` symbols and cannot compile or pass `mise run ci` in a separate worktree until WI-1 merges. Separating WI-1 (git/state primitives) and WI-2 (ledger storage/loader, reusing the existing `writeFileAtomic` in `state.go` without modifying `state.go`) gives true parallel execution with zero merge conflicts.

### 2. Phase 2b Read-Only Struct & Function Boundaries

Lock the following exported `internal/paddock` symbols as the stable read-only foundation consumed by Stage 2 (`pdk memory`), Stage 3 (`EvaluateGate` / `pdk gate check`), and Phase 2b (`pdk guard`):

```go
const LedgerSchemaVersion = 1

type Event struct {
    SchemaVersion int    `json:"schema_version"`
    EventID       string `json:"event_id"`
    Kind          string `json:"kind"` // "verdict" (Stage 1); Stage 2 adds "memory"
    Timestamp     string `json:"ts"`   // RFC3339Nano UTC
    RunID         string `json:"run_id"`
    WorkItemID    string `json:"wi_id,omitempty"`
    AttemptID     string `json:"attempt_id,omitempty"`
    Workflow      string `json:"workflow,omitempty"`
    Slot          string `json:"slot,omitempty"`
    ActorRole     string `json:"actor_role,omitempty"`
    OriginMode    string `json:"origin_mode,omitempty"`
    PaneID        string `json:"pane_id,omitempty"`

    // Fact verdict fields (Kind == "verdict")
    Provenance string `json:"provenance,omitempty"` // "verified" | "asserted"
    Verdict    string `json:"verdict,omitempty"`    // "pass" | "fail"
    CommitSHA  string `json:"commit_sha,omitempty"` // 40-hex (SHA-1) or 64-hex (SHA-256) lowercase
    Target     string `json:"target,omitempty"`     // "wi" | "spec" | "final"
    Summary    string `json:"summary,omitempty"`
}

func DefaultLedgerRoot() string
func ResolveRepoKey(ctx context.Context, dir string) (string, error)
func FormatRepoKey(rawName, canonicalPath string) string
func NormalizeCommitSHA(ctx context.Context, dir, rawSHA string) (string, error)
func RunEventsDir(ledgerRoot, repoKey, runID string) (string, error)
func WriteEvent(ledgerRoot, repoKey string, ev Event) (Event, string, error)
func LoadRunEvents(ledgerRoot, repoKey, runID string) ([]Event, error)
```

- `Event` uses a flat JSON envelope with `omitempty` on kind-specific fields so Stage 2 (`memory_type`, `body`, `refs`) extends `Event` additively while keeping `schema_version: 1` unchanged, without breaking `LoadRunEvents` or existing JSON files.
- `RunEventsDir` and `WriteEvent` validate that `ledgerRoot` is non-empty, `repoKey` matches `^[a-z0-9_-][a-z0-9._-]{0,63}-[0-9a-f]{12}$`, and `run_id`, optional `wi_id` (when non-empty), and `ev.Kind` each pass `ValidateIdentifier`. `WriteEvent` creates the directory via `os.MkdirAll(eventsDir, 0o700)`.
- `LoadRunEvents` is strictly side-effect-free (read-only), returns `[]Event{}, nil` when the run's `events/` directory does not yet exist, skips subdirectories, dotfiles (`.` prefix), `.tmp` files, and non-`.json` files, and returns a non-nil error if any `.json` file fails to read, fails `json.Unmarshal`, has `ev.RunID != runID`, has `ev.SchemaVersion < 1 || ev.SchemaVersion > LedgerSchemaVersion`, has an empty `event_id`/`kind`/`ts`/`run_id`, or has an unparseable RFC3339Nano `ts`.

### 3. Single-Instant Event ID, Filename & Deterministic Ordering

- `WriteEvent` captures `now := time.Now().UTC()` once and draws 4 bytes (`8` lowercase hex chars) from `crypto/rand`:
  - `ev.SchemaVersion = LedgerSchemaVersion`
  - `ev.EventID = fmt.Sprintf("evt-%d-%s", now.UnixNano(), randHex)`
  - `ev.Timestamp = now.Format(time.RFC3339Nano)`
  - Filename: `fmt.Sprintf("%d-%s-%s.json", now.UnixNano(), randHex, ev.Kind)`
- `WriteEvent` reuses `writeFileAtomic(eventsDir, filepath.Join(eventsDir, filename), data)` from `internal/paddock/state.go` (which creates `.state-*.tmp` in the target directory and atomically renames it into place). Because temp files are dotfiles ending in `.tmp`, concurrent `LoadRunEvents` calls skip them cleanly.
- `LoadRunEvents` sorts returned events deterministically by `(parsed UTC time ascending, lexical ev.EventID ascending)`. Stage 3's `EvaluateGate` will apply its own fail-wins-on-tie key when selecting the latest verdict.

### 4. Canonical `<repo-key>` and Commit SHA Normalization

- Production `git` invocations in `repokey.go` and `gitsha.go` route through the existing `runCmd` seam in `internal/paddock`.
- `ResolveRepoKey(ctx, dir)` executes `git -C <dir> rev-parse --path-format=absolute --git-common-dir`, resolves symlinks via `filepath.EvalSymlinks`, and passes `(rawName, canonicalCommonDir)` to `FormatRepoKey`:
  - If `filepath.Base(canonicalCommonDir) == ".git"`, `rawName = filepath.Base(filepath.Dir(canonicalCommonDir))`.
  - Otherwise (bare repository), `rawName = strings.TrimSuffix(filepath.Base(canonicalCommonDir), ".git")`.
  - `FormatRepoKey` hashes `canonicalCommonDir` (`sha256[:12]` lowercase hex) *before* sanitizing `rawName`. Sanitization calls `strings.ToLower` and then replaces every **rune** outside `[a-z0-9._-]` with `'-'` (e.g., test vector `"My Repo日本"` -> `"my-repo--"`), strips leading `.`, falls back to `"repo"` if empty, and truncates to at most 64 characters.
  - Keeping `FormatRepoKey` exported lets Stage 2 implement non-git `cwd` fallback for `pdk memory` without duplicating sanitization or hashing logic.
- `NormalizeCommitSHA(ctx, dir, rawSHA)`:
  - Rejects empty `rawSHA` or leading `-` immediately (defense-in-depth).
  - Queries `git -C <dir> rev-parse --show-object-format` (`sha1` -> 40 hex, `sha256` -> 64 hex).
  - Executes `git -C <dir> rev-parse --verify --end-of-options <rawSHA>^{commit}` and verifies the trimmed output length and lowercase hex character set.

### 5. `SetRole` Anchor Clearing Semantics

- In `internal/paddock/state.go`, `SetRole(st *State, target string, meta RoleMeta)` checks `if existing.Role != meta.Role { existing.TerminalID = "" }` before assigning `existing.Role = meta.Role` and `existing.Purpose = meta.Purpose`, and updates `SetRole`'s doc comment to document this behavior. WI-1 MUST NOT modify `writeFileAtomic` in `state.go`.
- When `existing.Role == meta.Role` (e.g., updating `Purpose` only), `TerminalID` is untouched.
- Applied uniformly to both `ByPaneID` and `ByAgentName`.
- Downstream effects require zero changes to `context.go` or `snapshot.go`: `ResolvePaneContext` already fails closed when `meta.TerminalID == ""`, and `BuildEntries`/`FilterEntries` already exclude entries with empty `TerminalID` from `pdk list --run <id>` without erroring.

### 6. Verdict Recording, Provenance Enforcement & CLI Contract

Export sentinel error and request structs in `internal/paddock/verdict.go` (WI-3, keeping WI-1 and WI-2 free of cross-file dependencies):

```go
var ErrInvalidInput = errors.New("invalid input")

type VerdictRecordRequest struct {
    SHA        string
    Result     string
    RunID      string
    WorkItemID string
    Target     string
    Summary    string
    Role       string
    Slot       string
    Mode       string
    LedgerDir  string
    StateFile  string
    PaneID     string
    CWD        string
}

type VerdictListRequest struct {
    RunID      string
    WorkItemID string
    SHA        string
    LedgerDir  string
    CWD        string
}
```

- Empty string means unset on all request fields. The CLI passes `os.Getenv("HERDR_PANE_ID")` as `PaneID` and `os.Getwd()` as `CWD`.
- `RecordVerdict(ctx context.Context, req VerdictRecordRequest, fetchSnapshot func(context.Context) (Snapshot, error)) (Event, string, error)`:
  - Validates `--sha` non-empty and not starting with `-`, `--result` (`pass` | `fail`), `--target` (default `"wi"`, allowed `wi` | `spec` | `final`), `--mode` (if set: `fleet` | `swarm`), and any provided `--run`/`--wi`/`--slot` via `ValidateIdentifier` — wrapping all input validation errors with `%w` around `ErrInvalidInput`.
  - Branches on `os.Getenv("HERDR_ENV") == "1"`:
    - **Verified (`HERDR_ENV=1`)**: Calls `ResolvePaneContext(ctx, req.StateFile, req.PaneID, fetchSnapshot)`. On error or empty `pc.RunID` / `pc.Role`, fails closed (NOT wrapped in `ErrInvalidInput` -> exit `1`) with an actionable message directing the caller to `pdk spawn --slot reviewer --run <id>`. Rejects any explicit `--run`, `--role`, `--slot`, `--wi`, or `--mode` that contradicts a non-empty `pc` field, and rejects explicit `--slot` when `pc.Slot == ""` (no backfilling `role`, `run_id`, `slot`, or `workflow`), wrapping contradiction/backfill errors in `ErrInvalidInput` (exit `2`). Note: `--workflow` is intentionally not a defined flag on `pdk verdict record`, so passing `--workflow` exits `2` via `flag.FlagSet`. Allows `--wi` and `--mode` when `pc.WorkItemID == ""` / `pc.Mode == ""`. Normalizes empty resolved `origin_mode` to `"fleet"`. Sets `provenance: "verified"`.
    - **Asserted (`HERDR_ENV != 1`)**: Requires non-empty `--run` (validated via `ValidateIdentifier`) and non-empty `--role` (non-empty check only; `ValidateIdentifier` is NOT applied to `--role`); optional `--wi` and `--slot` apply `ValidateIdentifier` when set. Missing/invalid fields wrap `ErrInvalidInput` (exit `2`). Normalizes empty `--mode` to `"fleet"`, leaves `PaneID`, `Workflow`, and `AttemptID` empty on the written `Event`, and sets `provenance: "asserted"`.
  - Normalizes `--sha` via `NormalizeCommitSHA(ctx, req.CWD, req.SHA)` and resolves `<repo-key>` via `ResolveRepoKey(ctx, req.CWD)` (rejecting non-git directories -> exit `1`).
- `ListVerdicts(ctx context.Context, req VerdictListRequest) ([]Event, error)`:
  - Validates `req.RunID` (required, `ValidateIdentifier`), optional `req.WorkItemID` (`ValidateIdentifier`), and optional `req.SHA` (not starting with `-`), wrapping input errors in `ErrInvalidInput`.
  - Resolves `<repo-key>` via `ResolveRepoKey`, normalizes optional `req.SHA` via `NormalizeCommitSHA`, loads events via `LoadRunEvents`, and filters to `ev.Kind == "verdict"` (+ optional `wi_id` and `commit_sha`).
- CLI exit codes (`internal/cli/verdict.go`): `0` = success, `2` = CLI flag parse error or `errors.Is(err, paddock.ErrInvalidInput)` (input validation, missing required flags, `--sha` empty/leading `-`, contradictory flags, backfill attempts), `1` = all other errors (git/non-git rejection, `ResolvePaneContext` fail-closed, corrupt JSON ledger, I/O). `pdk verdict list --json` encodes an empty slice as `[]` (never `null`).

## Risks / Trade-offs

- **Existing `TestStateIdentitySetRolePreserves` assertion change** → `internal/paddock/state_test.go` currently asserts `TerminalID` is preserved when `SetRole` changes `coder` to `reviewer`; WI-1 updates this test to assert `TerminalID` is cleared on role change and adds a dedicated purpose-only preservation test.
- **`git >= 2.31` requirement for `ResolveRepoKey` / `NormalizeCommitSHA`** → `--path-format=absolute` and `--show-object-format` require Git 2.31+ (widely available on modern Linux/macOS dev environments); offline unit tests create real temporary SHA-1 and SHA-256 git repositories (`git init` / `git worktree add`) inside `t.TempDir()` with hermetic git env (`GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_DIR`/`GIT_WORK_TREE`/`GIT_COMMON_DIR` unset, `user.name`/`user.email`/`commit.gpgsign=false`).
- **No `fsync` in `writeFileAtomic`** → Inherited from the Design Doc for fast lock-free parallel writes; power-loss durability is explicitly deferred unless triggered by the Design Doc's revisit trigger.

## Escalation

<!-- Empty. Record here and stop if implementation hits a Design Doc Revisit Trigger. -->
