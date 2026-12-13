# Design

## Inherited decisions

- `docs/design/2026-12-13-shared-ledger-and-join-gates.md` — Key Design Decisions:
  - *Join Gate enforcement point & `pre-push` hook failure modes* (opt-in `pdk hook install|uninstall|status|run pre-push`, `git rev-parse --git-path hooks`, non-destructive install/uninstall, typed context error classification, full 6-row failure-mode decision table, non-deletion tip-SHA checking for 40-hex SHA-1 and 64-hex SHA-256, workflow `gate_push` fallback to `reviewer:pass`, multi-ref abort, exit codes `0`/`1`/`2`/`3`; per the PR #35 handoff note on Issue #39, `ResolvePaneContext` does not add a `no-run` error and empty recorded `run_id` is classified in `ResolveHookRunContext` before anchor verification)
  - *Provenance (`verified` vs `asserted`), `SetRole` anchor clearing & `origin_mode` default* (`pdk hook` never passes `--allow-asserted`; a run pane whose `TerminalID` was cleared by `SetRole` fails closed in `pdk hook run pre-push`)
  - *Threat model* (accidental drift prevention, not adversarial bypass such as `git push --no-verify`)

## Decisions

### 1. Go Package & File Boundary Contract (Parallel WI Safety)

Split Stage 4 into three cleanly bounded file groups so **WI-1** and **WI-2** have **zero overlapping files and zero cross-symbol compile dependencies**, allowing both to run and pass `mise run ci` concurrently in separate worktrees before **WI-3** integrates them:

| WI | Owned Files | Scope |
| :--- | :--- | :--- |
| **WI-1** *(Parallel A)* | `internal/paddock/hook_manage.go`, `hook_manage_test.go` | `HookPrePush`, `HookPrePushMarker`, `HookStatus`, `ResolveHooksDir`, `InstallHook`, `UninstallHook`, `GetHookStatus`, atomic `0o755` writer, non-destructive guards, and offline unit tests |
| **WI-2** *(Parallel B)* | `internal/paddock/context.go`, `context_test.go`, `internal/paddock/hook_run.go`, `hook_run_test.go` | Exported typed sentinel errors in `ResolvePaneContext` (preserving `pdk context` contract), `ResolveHookRunContext` (empty `run_id` classified before anchor check), `ParsePrePushRefs`, `RunPrePushHook`, and unit tests covering all decision-table rows |
| **WI-3** *(Integration)* | `internal/cli/hook.go`, `hook_test.go`, `internal/cli/cli.go`, `cli_test.go` | `pdk hook install\|uninstall\|status\|run pre-push` CLI wiring, exit code mapping (`0`/`1`/`2`/`3`), and offline bare-repo `git push` integration tests |

**Parallel WI helper naming contract** (to prevent symbol collisions inside `package paddock`):
- Unexported production helpers: WI-1 (`hook_manage.go`) prefixes unexported helpers with `hookManage*`; WI-2 (`hook_run.go`) prefixes unexported helpers with `hookRun*`.
- Test helpers: WI-1 (`hook_manage_test.go`) prefixes local helpers with `hookManageTest*`; WI-2 (`hook_run_test.go`) prefixes local helpers with `hookRunTest*` (reusing `initTestGitRepo` from `repokey_test.go` and `writeContextState` / `contextSnapshot` from `context_test.go`).

### 2. Preserving `pdk context` Success Contract & Empty `run_id` Classification (PR #35 Note)

Per the PR #35 handoff note on Issue #39, `ResolvePaneContext` (`internal/paddock/context.go`) **MUST preserve its existing success contract and check order**: an anchored pane with `role: "reviewer", terminal_id: "term-2"` and empty `run_id` MUST continue to succeed in `pdk context` (as locked by `openspec/specs/pane-self-context/spec.md` and `TestResolvePaneContextMinimalEntry`).

At the same time, a human pane labelled only via `pdk role set` has `RunID == ""` AND `TerminalID == ""`. If the hook called `ResolvePaneContext` directly before checking `meta.RunID`, `ResolvePaneContext` would fetch the live snapshot and fail with a missing `terminal_id` stale-identity error — causing a false fail-closed block instead of pass-through.

**Design choice**:
1. In `internal/paddock/context.go`, export five sentinel errors and wrap them into `ResolvePaneContext`'s existing error returns without altering its check order, message text, or success contract:
   ```go
   var (
       ErrOutsideHerdr   = errors.New("not running inside Herdr")
       ErrEmptyPaneID    = errors.New("HERDR_PANE_ID is not set")
       ErrPaneUntracked  = errors.New("pane is not tracked")
       ErrSnapshotFailed = errors.New("fetch live snapshot failed")
       ErrPaneStale      = errors.New("stale pane identity")
   )
   ```
   (`ResolvePaneContext` wraps `ErrPaneStale` for pane absent from snapshot, empty recorded `terminal_id`, and `terminal_id` mismatch; `ErrSnapshotFailed` for `fetchSnapshot` errors; `ErrPaneUntracked` for missing `ByPaneID` including `ByAgentName`-only entries.)
2. In `internal/paddock/hook_run.go`, provide a dedicated helper `ResolveHookRunContext(ctx context.Context, opts HookRunContextOptions) (HookRunContext, error)` where `HookRunContextOptions` carries:
   ```go
   type HookRunContextOptions struct {
       HerdrEnv      string                                    // e.g. os.Getenv("HERDR_ENV")
       PaneID        string                                    // e.g. os.Getenv("HERDR_PANE_ID")
       EnvRunID      string                                    // e.g. os.Getenv("PADDOCK_RUN_ID")
       StatePath     string                                    // resolved once via DefaultStatePath() when empty
       FetchSnapshot func(context.Context) (Snapshot, error)   // defaults to FetchSnapshot when nil
   }
   ```
   Resolve `statePath := opts.StatePath` (falling back to `DefaultStatePath()` when empty) once upfront and pass that same resolved `statePath` to both `LoadState` and `ResolvePaneContext`:
   - **Step 1 (Outside Herdr / empty pane ID)**: If `opts.HerdrEnv != "1" || opts.PaneID == ""`:
     - If `opts.EnvRunID == ""` -> `HookRunContext{Active: false}`, `nil` (pass-through).
     - Else -> `HookRunContext{Active: true, RunID: opts.EnvRunID}`, `nil`.
   - **Step 2 (Load state & classify empty `run_id` BEFORE anchor verification)**:
     - Load `state.json` via `LoadState(statePath)`; corrupt/unreadable state fails closed (returns error -> exit `1`).
     - Look up `meta, ok := st.ByPaneID[opts.PaneID]`.
     - If `!ok` (untracked, including `ByAgentName`-only):
       - If `opts.EnvRunID == ""` -> `HookRunContext{Active: false}`, `nil` (pass-through, no snapshot fetch).
       - Else -> `HookRunContext{Active: true, RunID: opts.EnvRunID}`, `nil`.
     - If `meta.RunID == ""` (tracked pane with empty recorded `run_id`, e.g. `pdk role set` only):
       - **Classify here before anchor verification or snapshot fetch**:
       - If `opts.EnvRunID == ""` -> `HookRunContext{Active: false}`, `nil` (pass-through).
       - Else -> `HookRunContext{Active: true, RunID: opts.EnvRunID}`, `nil`.
   - **Step 3 (Anchor verification for tracked run pane, `meta.RunID != ""`)**:
     - Call `ResolvePaneContext(ctx, statePath, opts.PaneID, fetchSnapshot)`.
     - Any error (`ErrSnapshotFailed`, `ErrPaneStale`, etc.) fails closed (returns error -> exit `1`), regardless of `PADDOCK_RUN_ID`.
   - **Step 4 (Verified `run_id` guard & `PADDOCK_RUN_ID` agreement check)**:
     - If `pc.RunID == ""` (e.g., concurrent `state.json` mutation cleared `run_id` between Step 2 and Step 3) -> fail closed (returns error -> exit `1`).
     - If `opts.EnvRunID != "" && opts.EnvRunID != pc.RunID` -> fail closed (returns mismatch error -> exit `1`).
     - Return `HookRunContext{Active: true, RunID: pc.RunID, Workflow: pc.Workflow}`, `nil`.

*Alternative considered*: Returning `ErrNoRun` from `ResolvePaneContext` when `meta.RunID == ""`. Rejected because it breaks `pdk context`'s documented success contract for anchored non-run panes (`TestResolvePaneContextMinimalEntry`).

### 3. Paddock Hook Script, Sentinel Marker & Atomic Executable Write

- **Supported hook name**: `HookPrePush = "pre-push"`. Any other or missing hook name returns `ErrInvalidInput` (CLI exit `2`).
- **Sentinel marker**: `HookPrePushMarker = "# paddock-managed-hook: pre-push"`, checked line-exact (`strings.Split` trimmed of `\r`) so arbitrary comments or partial substrings do not false-match.
- **Installed hook script**:
  ```sh
  #!/bin/sh
  # paddock-managed-hook: pre-push
  exec pdk hook run pre-push -- "$@"
  ```
  Passing `-- "$@"` forwards git's `<remote-name> <remote-url>` arguments safely even if a remote name/URL starts with `-`, while keeping `pdk` invocation thin and in-process.
- **Hooks directory resolution**: `ResolveHooksDir(ctx, cwd)` runs `git -C <cwd> rev-parse --git-path hooks`. If the returned path is relative, resolve it against `cwd` (`filepath.Clean(filepath.Join(cwd, raw))`). This uniformly honors default `.git/hooks`, linked worktrees, and relative or absolute `core.hooksPath`.
- **Non-destructive guards (`os.Lstat`)**:
  - `InstallHook`: uses `os.Lstat(hookPath)` so symlinks are not silently followed. If the path exists and is a symlink, directory, or regular file lacking `HookPrePushMarker`, return an error naming `hookPath` without modifying it. If it is a regular file containing `HookPrePushMarker`, overwrite idempotently. Create `hooksDir` via `os.MkdirAll(hooksDir, 0o755)` if missing.
  - `UninstallHook`: uses `os.Lstat(hookPath)`. If absent, symlink, directory, or regular file lacking `HookPrePushMarker`, return an error naming `hookPath` without removing anything. Remove only a paddock-managed regular file.
  - `GetHookStatus`: returns `HookStatus` with fixed JSON tags for `pdk hook status pre-push --json`:
    ```go
    type HookStatus struct {
        Hook       string `json:"hook"`
        Path       string `json:"path"`
        Status     string `json:"status"`     // "installed" | "not_installed" | "other"
        Managed    bool   `json:"managed"`
        Executable bool   `json:"executable"`
    }
    ```
    where `Status` is `"not_installed"`, `"installed"` (regular file with marker), or `"other"` (non-paddock file, symlink, or directory).
- **Executable permissions**: `writeFileAtomic` in `state.go` uses `os.CreateTemp` (`0o600`), which git refuses to execute as a hook. `hookManageWriteExecutableAtomic` creates a temp file in `hooksDir`, writes the script, calls `os.Chmod(tmpPath, 0o755)` before `os.Rename`, and cleans up on error.

### 4. `RunPrePushHook` Stdin Parsing, Zero-SHA Deletion Skip, Workflow Fallback & Exit Codes

- **Stdin parsing (`ParsePrePushRefs`)**: Read `io.Reader` line-by-line via `bufio.Scanner`, skipping blank lines. Each non-blank line must split (`strings.Fields`) into 4 tokens `<local ref> <local sha> <remote ref> <remote sha>`; any malformed line fails closed (exit `1`).
- **Zero-SHA deletion detection**: Query `git -C <cwd> rev-parse --show-object-format` (`sha1` -> 40 `'0'`s, `sha256` -> 64 `'0'`s) using the same `commitSHAHexLen` helper in `gitsha.go`. Skip any ref where `ref.LocalSHA == zeroSHA`. Only non-deletion pushed ref tip SHAs are evaluated (intermediate commits are not walked).
- **Workflow `gate_push` lookup with `reviewer:pass` fallback**:
  - If `runCtx.Workflow != ""`: load workflow specs via `LoadWorkflowSpecsFromSources` (using `opts.WorkflowsDir` if set, else `DefaultWorkflowSources(cwd)`). A directory/parse I/O error fails closed (exit `1`). If a spec with `Name == runCtx.Workflow` exists AND `len(spec.Gates["push"]) > 0`, pass `Workflow: spec.Name, Gate: "push"` to `CheckGate`. Otherwise (workflow not found, or `gate_push` absent/empty), pass `Workflow: "", Gate: ""` so `CheckGate` evaluates the default `reviewer:pass`.
  - If `runCtx.Workflow == ""` (e.g., activated via `PADDOCK_RUN_ID` alone): pass `Workflow: "", Gate: ""` (default `reviewer:pass`).
- **`CheckGate` invocation**: For each non-deletion ref, explicitly forward all directory/context fields into `CheckGate`:
  ```go
  CheckGate(ctx, GateCheckRequest{
      RunID:         runCtx.RunID,
      WorkItemID:    "",
      SHA:           ref.LocalSHA,
      Workflow:      wf,   // set only when active workflow declares gate_push
      Gate:          gate, // "push" when wf != "", else ""
      AllowAsserted: false,
      LedgerDir:     opts.LedgerDir,
      WorkflowsDir:  opts.WorkflowsDir,
      CWD:           cwd,
  })
  ```
  Forwarding `LedgerDir`, `WorkflowsDir`, and `CWD` ensures `--ledger-dir` / `--workflows-dir` overrides are honored while preserving `Workflow`/`Gate` metadata in `GateCheckResult`. Never expose an `--allow-asserted` flag on `pdk hook run`.
- **Multi-ref abort & exit code precedence**:
  - Precedence across multiple refs: **`exit 1`/`2` aborts immediately > after evaluating all non-deletion refs, any gate failure exits `3` > all pass exits `0`**.
  - `0`: pass-through (no active run), all refs were deletions / stdin empty, or all non-deletion pushed tip SHAs passed `CheckGate`.
  - `1`: fail-closed context error (stale/missing anchor, snapshot failure, `run_id` mismatch, empty verified `pc.RunID`, corrupt `state.json`), malformed stdin (any non-blank line not splitting into 4 tokens), or git/workflow/ledger runtime or I/O error.
  - `2`: CLI usage/validation error (unsupported hook name, unknown flag, excess positional args, or invalid `PADDOCK_RUN_ID` failing `CheckGate` with `ErrInvalidInput`).
  - `3`: one or more non-deletion pushed tip SHAs failed Join Gate evaluation (`!res.Passed`), printing diagnostics for every failing ref to stderr before aborting the push.
- **CLI flags & positional argument limits on `pdk hook`**:
  - `pdk hook install pre-push`
  - `pdk hook uninstall pre-push`
  - `pdk hook status pre-push [--json]`
  - `pdk hook run pre-push [--state-file PATH] [--ledger-dir DIR] [--workflows-dir DIR] [-- <remote-name> [<remote-url>]]`
  - Uses `parseInterleaved` (already in `internal/cli/workflow.go`) so flags work before or after `pre-push` and `--` cleanly terminates flag parsing for git's `<remote-name> <remote-url>` args. After `pre-push`, `pdk hook run` accepts at most 2 positional arguments (`<remote-name>` and `<remote-url>`); passing more than 2 trailing positional arguments exits `2`.

### 5. Offline Bare-Repo Integration Test & Environment Isolation Strategy

Because `pdk hook run pre-push` never passes `--allow-asserted` and `mise run ci` runs offline without a live Herdr daemon:
- **Hermetic child-process environment isolation (`internal/cli/hook_test.go`)**: Every `git push` integration test explicitly sets or unsets `HERDR_ENV`, `HERDR_PANE_ID`, `PADDOCK_RUN_ID`, `PADDOCK_STATE_FILE`, `PADDOCK_LEDGER_DIR`, `PADDOCK_WORKFLOWS_DIR`, `XDG_STATE_HOME`, `XDG_CONFIG_HOME`, and `HOME` on the child process environment, pointing ledger, state, and workflows into `t.TempDir()` so tests never leak or read host Herdr/paddock state.
- **Hermetic unit-test environment isolation (`internal/paddock/hook_run_test.go`)**: WI-2 unit tests pin/clear those same `HERDR_*`, `PADDOCK_*`, `XDG_*`, and `HOME` variables via `t.Setenv` (critical because `ResolvePaneContext` reads `os.Getenv("HERDR_ENV")` directly).
- Integration tests in `internal/cli/hook_test.go` compile the `pdk` binary once into `t.TempDir()` (`go build -o <dir>/pdk ../../cmd/pdk`) and prepend `<dir>` to `PATH` so real `git push` invokes the compiled `pdk` binary via the installed `pre-push` script.
- Tests create hermetic temporary bare remotes and working clones (`GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_DIR`/`GIT_WORK_TREE`/`GIT_COMMON_DIR` unset) in both **SHA-1** and **SHA-256** object formats.
- To test passing pushes without `--allow-asserted`, tests write `provenance: "verified"`, `origin_mode: "fleet"`, `verdict: "pass"` event fixtures directly into the test `PADDOCK_LEDGER_DIR` via `paddock.WriteEvent` (using `paddock.ResolveRepoKey` on the working repo).
- To test `HERDR_ENV=1` rows through real `git push`, tests place a small executable fake `herdr` shell script in a per-test `t.TempDir()` prepended to `PATH` that emits deterministic `herdr api snapshot` JSON (or exits non-zero to simulate snapshot failure).
- Both WI-2 unit tests and WI-3 integration tests explicitly cover malformed stdin (non-4-token line -> `exit 1`) and invalid `PADDOCK_RUN_ID` (-> `exit 2`).

## Risks / Trade-offs

- **Global `core.hooksPath` affects multiple repositories** → `git rev-parse --git-path hooks` returns whatever git itself uses; `pdk hook install`/`status` prints the resolved absolute hook path so users see immediately if a global `core.hooksPath` is active, and non-run pushes pass through cleanly across other repos.
- **`pdk` must be on `PATH` when `git push` executes the hook** → Kept intentionally thin (`exec pdk hook run pre-push -- "$@"`) rather than hardcoding an absolute binary path that breaks on upgrades or across environments (matching Design Doc).
- **Large `pre-push` stdin line or many refs** → Each non-deletion ref calls `CheckGate` (which loads the single run's event directory). For typical pushes (1–few refs) this is sub-millisecond; if needed later, `LoadRunEvents` could be cached per `RunPrePushHook` call without changing any external contract.

## Escalation

<!-- Empty. Record here and stop if implementation hits a Design Doc Revisit Trigger. -->
