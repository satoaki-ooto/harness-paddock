# Proposal

## Issue

- Issue: #25
- Design doc: `docs/design/2026-12-12-workflow-definitions-and-run-identity.md` — Stage 4

## What Changes

- Add `pdk context [--state-file <path>] [--json]` allowing child agents and future guardrail hooks inside a Herdr pane to query their own recorded workflow and run identity.
- Resolve the calling pane from `$HERDR_PANE_ID` and the configured state file (`--state-file` > `PADDOCK_STATE_FILE` > default path).
- Require `HERDR_ENV=1` and verify the recorded `terminal_id` anchor against the live Herdr snapshot, failing closed on missing `HERDR_PANE_ID`, untracked pane (naming the consulted state file path), missing/mismatched `terminal_id`, or absent pane.

## Capabilities

### New Capabilities
- `pane-self-context`: Fail-closed, `terminal_id`-verified self-identity lookup (`pdk context`) for agents and hooks running inside Herdr panes.

### Modified Capabilities
<!-- None. -->

## Impact

- Affected code:
  - `internal/paddock/context.go`, `context_test.go` — core `ResolvePaneContext` helper and fixture-based unit tests.
  - `internal/cli/context.go`, `context_test.go`, `internal/cli/cli.go` — `pdk context [--state-file <path>] [--json]` subcommand, text/JSON output, dispatch wiring, and CLI tests.
- Dependencies: Depends on #23 (`run-identity`, which persists `terminal_id` and reserves `workflow`/`slot` in `state.json`). Parallelizable with #24. Go standard library only.
- Negative scope (intentionally unchanged):
  - Starter `.paddock/workflows/issue-to-pr.md`, docs/skill sync, and live E2E verification (#26 / Stage 5).
  - Injecting `PADDOCK_*` environment variables into child processes.
  - Using `pdk context` as an adversarial authorization boundary.
