# Proposal

## Issue

- Issue: #39
- Design doc: `docs/design/2026-12-13-shared-ledger-and-join-gates.md` — Stage 4

## Why

Stage 1 (#36) and Stage 3 (#38) delivered the shared event ledger, provenance-tagged verdict recording, and deterministic Join Gate evaluation (`pdk gate check`), but without an automated push-time check an agent or human can still run `git push` on an unreviewed or stale commit SHA. Stage 4 provides an opt-in, non-destructive `git pre-push` hook manager (`pdk hook`) that enforces `pdk gate check` whenever a paddock run is active across all 7 agent kinds while passing through unrelated personal pushes cleanly.

## What Changes

- Add `pdk hook install pre-push`, `pdk hook uninstall pre-push`, and `pdk hook status pre-push [--json]` to manage a thin, paddock-identified `pre-push` hook script (`# paddock-managed-hook: pre-push`) in the hooks directory returned by `git rev-parse --git-path hooks` (respecting `core.hooksPath`).
- Protect existing user hooks: `install` refuses with a non-zero error to overwrite a non-paddock `pre-push` hook, and `uninstall` removes only a paddock-managed hook while refusing to remove a non-paddock hook.
- Export typed sentinel errors from `ResolvePaneContext` (`internal/paddock/context.go`) without altering `pdk context`'s existing check order or success contract, and add a dedicated hook run-context resolver that classifies an empty recorded `run_id` before anchor verification.
- Add `pdk hook run pre-push` (invoked by the installed hook script) implementing the full failure-mode decision table:
  - Pass-through (`exit 0`) when no run is active (outside Herdr / empty `HERDR_PANE_ID`, untracked pane, or tracked pane with empty recorded `run_id` such as `pdk role set` alone, when `PADDOCK_RUN_ID` is empty).
  - Fail-closed (`exit 1`) when a tracked pane with a non-empty recorded `run_id` has a stale or missing `terminal_id` anchor (including after `pdk role set` changes its role) or snapshot lookup fails, or when verified pane `run_id` and `PADDOCK_RUN_ID` are both present and disagree.
  - Active-run enforcement: parse stdin `<local ref> <local sha> <remote ref> <remote sha>` lines, skip ref deletions (all-zero `local sha` matching the repository's 40-hex SHA-1 or 64-hex SHA-256 object format), evaluate each pushed ref's tip commit SHA via `CheckGate` without ever passing `--allow-asserted`, apply `--workflow <wf> --gate push` only when the active workflow defines `gate_push` (falling back to default `reviewer:pass` otherwise), abort the entire push if any ref fails (`exit 1`, `2`, or `3`), and exit `0` when all pushed tip SHAs pass.

## Capabilities

### New Capabilities
- `git-hooks`: Opt-in paddock-managed `git pre-push` hook lifecycle (`pdk hook install|uninstall|status pre-push`) and push-time Join Gate enforcement (`pdk hook run pre-push`) with non-destructive hook protection, deterministic failure-mode classification, SHA-1/SHA-256 deletion handling, workflow `gate_push` fallback, and exit code contract (`0`/`1`/`2`/`3`).

### Modified Capabilities
<!-- None. `pane-self-context` requirements and `pdk context` behavior are unchanged; adding sentinel error wrapping inside `ResolvePaneContext` is an internal implementation detail preserving its existing contract. -->

## Impact

- Affected code:
  - `internal/paddock/hook_manage.go`, `hook_manage_test.go` — `ResolveHooksDir`, `InstallHook`, `UninstallHook`, `GetHookStatus`, paddock sentinel marker, atomic executable (`0o755`) script writing, and non-destructive hook guards.
  - `internal/paddock/context.go`, `context_test.go` — exported typed sentinel errors (`ErrOutsideHerdr`, `ErrEmptyPaneID`, `ErrPaneUntracked`, `ErrSnapshotFailed`, `ErrPaneStale`) wrapped into `ResolvePaneContext` without changing its check order or success contract.
  - `internal/paddock/hook_run.go`, `hook_run_test.go` — `ResolveHookRunContext` (classifying empty recorded `run_id` before anchor verification), `ParsePrePushRefs`, `RunPrePushHook` (40/64-hex zero-SHA deletion skip, `gate_push` lookup with `reviewer:pass` fallback, `CheckGate` delegation with `AllowAsserted: false`, multi-ref abort), and unit tests.
  - `internal/cli/hook.go`, `hook_test.go`, `internal/cli/cli.go`, `cli_test.go` — `pdk hook install|uninstall|status|run pre-push` CLI dispatch, flag parsing, exit code mapping (`0`/`1`/`2`/`3`), and offline integration tests executing real `git push` against a temporary local bare repository.
- Dependencies: Depends on Stage 1 (#36) (`LoadState`, `SetRole` anchor clearing, `ResolveRepoKey`, `NormalizeCommitSHA`, `LoadRunEvents`) and Stage 3 (#38) (`CheckGate`, `WorkflowSpec.Gates`, `ErrInvalidInput`). Go standard library only.
- Negative scope (intentionally unchanged):
  - `pdk context` CLI and `openspec/specs/pane-self-context/spec.md` — existing success contract (including anchored panes with empty `run_id`) and check order remain unchanged.
  - `pdk gate check` CLI and `openspec/specs/join-gates/spec.md` — reused read-only via `CheckGate` with `AllowAsserted: false`; no changes to gate evaluation rules or `--workflow`/`--gate` CLI semantics.
  - Git wrapper commands (`pdk push` / `pdk integrate`) and other git hooks (`pre-commit`, `pre-merge-commit`).
  - Starter workflow updates (`.paddock/workflows/issue-to-pr.md`), documentation/skill sync, and live `HERDR_ENV=1` E2E verification (Stage 5).
  - Adversarial bypass prevention such as `git push --no-verify`.
