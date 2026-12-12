# Design

## Inherited decisions

- `docs/design/2026-12-12-workflow-definitions-and-run-identity.md` — Key Design Decisions:
  - Child identity resolution (`$HERDR_PANE_ID` + `state.json` + `terminal_id` anchor, fail-closed on mismatch, `--state-file` alignment is caller responsibility)
  - Threat model (accidental drift prevention; identity is not an authorization boundary)

## Decisions

1. **Strict fail-closed on missing `terminal_id` anchor**: Any entry lacking a recorded `terminal_id` (including legacy `{role, purpose}` entries) fails closed in `pdk context` so callers and future Phase 2 hooks never receive unverified metadata.
2. **Lookup strictly via `ByPaneID` and deterministic check order**: Resolve `statePath` first (pure path resolution, no I/O), then evaluate checks in fixed order: `HERDR_ENV == 1` -> `HERDR_PANE_ID != ""` -> `LoadState(statePath)` -> `ByPaneID` presence -> `fetchSnapshot(ctx)` -> `terminal_id` non-empty & exact match. All error messages include `statePath` for immediate diagnosis.
3. **JSON & text output contract**: `PaneContext` serializes `pane_id` and `role` always, and optional fields (`purpose`, `workflow`, `slot`, `run_id`, `wi_id`, `attempt_id`, `parent_run`, `ref`, `mode`) with `omitempty`. Text output prints `key=value` lines omitting empty optional fields. Errors are written strictly to stderr (no partial JSON on stdout).
4. **Testable pure core with injected snapshot fetcher**: Implement `ResolvePaneContext(ctx context.Context, statePath, paneID string, fetchSnapshot func(context.Context) (Snapshot, error)) (PaneContext, error)` in `internal/paddock/context.go` so `ByPaneID` lookup runs strictly *before* `fetchSnapshot` (avoiding duplicate checks in CLI), and use the existing snapshot seam (`internal/paddock/seam_test.go`) for CLI tests in `internal/cli/context_test.go`.

## Risks / Trade-offs

- **`terminal_id` stability across `herdr agent start`** -> If live Stage 5 verification reveals `terminal_id` changes when `herdr agent start` launches inside a pane, this triggers the Design Doc Revisit Trigger for `terminal_id` anchoring.
- **Wave 1 schema adjustments** -> Re-check `RoleMeta` and shared anchor helper after #23 merges before Track B1 `reviewer` gate.

## Escalation

<!-- Empty. Record here and stop if implementation hits a Design Doc Revisit Trigger. -->
