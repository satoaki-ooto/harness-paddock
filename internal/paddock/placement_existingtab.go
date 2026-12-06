package paddock

import "context"

// splitExistingTabPane implements --tab placement (split inside an existing
// tab) in Phase 2b; unreachable from the CLI until then.
func splitExistingTabPane(ctx context.Context, plan placementPlan, cwd, workspaceID string) (paneTarget, error) {
	return paneTarget{}, errPlacementNotImplemented
}
