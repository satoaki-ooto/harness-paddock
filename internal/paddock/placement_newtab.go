package paddock

import (
	"context"
	"encoding/json"
	"fmt"
)

// createTabPane implements --target tab placement via herdr tab create.
// herdr tab create rejects --json but always prints a JSON response.
func createTabPane(ctx context.Context, plan placementPlan, cwd, workspaceID string) (paneTarget, error) {
	args := []string{"tab", "create", "--workspace", workspaceID, "--cwd", cwd}
	if plan.tabLabel != "" {
		args = append(args, "--label", plan.tabLabel)
	}
	args = append(args, "--no-focus")
	out, err := runCmd(ctx, "herdr", args...)
	if err != nil {
		return paneTarget{}, err
	}
	target, err := parseTabCreateResult(out)
	if err != nil {
		return paneTarget{}, err
	}
	target.workspaceID = firstNonEmpty(target.workspaceID, workspaceID)
	return target, nil
}

func parseTabCreateResult(data []byte) (paneTarget, error) {
	var resp struct {
		Result struct {
			Tab struct {
				TabID       string `json:"tab_id"`
				WorkspaceID string `json:"workspace_id"`
				Label       string `json:"label"`
			} `json:"tab"`
			RootPane struct {
				PaneID      string `json:"pane_id"`
				WorkspaceID string `json:"workspace_id"`
			} `json:"root_pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return paneTarget{}, fmt.Errorf("parse herdr tab create output: %w", err)
	}
	tab := resp.Result.Tab
	root := resp.Result.RootPane
	if tab.TabID == "" {
		return paneTarget{}, fmt.Errorf("herdr tab create returned no tab_id")
	}
	if root.PaneID == "" {
		return paneTarget{}, fmt.Errorf("herdr tab create returned no pane_id")
	}
	return paneTarget{
		workspaceID: firstNonEmpty(tab.WorkspaceID, root.WorkspaceID),
		tabID:       tab.TabID,
		tabLabel:    tab.Label,
		paneID:      root.PaneID,
	}, nil
}
