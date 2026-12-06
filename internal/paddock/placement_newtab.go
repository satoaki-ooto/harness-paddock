package paddock

import "context"

// createTabPane implements --target tab placement (herdr tab create) in
// Phase 2a; unreachable from the CLI until then.
func createTabPane(ctx context.Context, plan placementPlan, cwd, workspaceID string) (paneTarget, error) {
	return paneTarget{}, errPlacementNotImplemented
}
