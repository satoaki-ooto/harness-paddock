# Tasks

## 1. Core Pane Context Resolver (`internal/paddock`)

- [ ] 1.1 Implement `PaneContext` and `ResolvePaneContext(ctx context.Context, statePath, paneID string, fetchSnapshot func(context.Context) (Snapshot, error))` in `internal/paddock/context.go` with fail-closed `terminal_id` verification (`ByPaneID` check strictly before `fetchSnapshot`) and `TestResolvePaneContext*` unit tests in `context_test.go`. 検証: `go test -v ./internal/paddock -run TestResolvePaneContext`

## 2. CLI Subcommand (`pdk context`)

- [ ] 2.1 Implement `pdk context [--state-file <path>] [--json]` in `internal/cli/context.go` (enforcing `HERDR_ENV=1`, honoring `--state-file` > `PADDOCK_STATE_FILE` > `DefaultStatePath()`, naming consulted state path on error) and wire dispatch in `internal/cli/cli.go`, with `TestContextCLI*` tests in `context_test.go`. 検証: `go test -v ./internal/cli -run TestContextCLI`

## 3. Verification

- [ ] 3.1 Verify full test suite and build pass offline. 検証: `mise run ci`

## Workflow follow-up

- Re-check against merged #23 before Track B1 reviewer gate.
