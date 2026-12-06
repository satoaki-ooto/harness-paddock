package paddock

import (
	"context"
	"fmt"
	"strings"
)

// splitExistingTabPane implements --tab placement: resolve the tab inside the
// caller's workspace by exact tab_id then exact label, anchor the split on the
// focused pane in that tab (or its first pane), and split with --no-focus.
func splitExistingTabPane(ctx context.Context, plan placementPlan, cwd, workspaceID string) (paneTarget, error) {
	snap, err := fetchSnapshot(ctx)
	if err != nil {
		return paneTarget{}, err
	}
	matched, err := resolveExistingTab(snap.Tabs, workspaceID, plan.tab)
	if err != nil {
		return paneTarget{}, err
	}
	basePane := findTabAnchorPane(snap.Panes, matched.TabID, workspaceID)
	if basePane == "" {
		return paneTarget{}, fmt.Errorf("no panes found in tab %q (tab_id %s, workspace %s)", plan.tab, matched.TabID, workspaceID)
	}
	out, err := runCmd(ctx, "herdr", "pane", "split", "--pane", basePane, "--direction", plan.direction, "--cwd", cwd, "--no-focus")
	if err != nil {
		return paneTarget{}, err
	}
	target, err := parsePaneSplitResult(out, "")
	if err != nil {
		return paneTarget{}, err
	}
	target.tabLabel = matched.Label
	return target, nil
}

// resolveExistingTab matches query against tabs in workspaceID only: exact
// tab_id wins over exact label, and label matches must be unique.
func resolveExistingTab(tabs []Tab, workspaceID, query string) (Tab, error) {
	var labelMatches []Tab
	for _, t := range tabs {
		if t.WorkspaceID != workspaceID {
			continue
		}
		if t.TabID == query {
			return t, nil
		}
		if t.Label == query {
			labelMatches = append(labelMatches, t)
		}
	}
	switch len(labelMatches) {
	case 0:
		return Tab{}, fmt.Errorf("no tab matching %q in workspace %s", query, workspaceID)
	case 1:
		return labelMatches[0], nil
	default:
		ids := make([]string, len(labelMatches))
		for i, t := range labelMatches {
			ids[i] = t.TabID
		}
		return Tab{}, fmt.Errorf("tab label %q matches %d tabs in workspace %s (tab_ids: %s); pass a tab_id instead", query, len(ids), workspaceID, strings.Join(ids, ", "))
	}
}

// findTabAnchorPane picks the split anchor inside tabID: the focused pane when
// present, otherwise the first pane in snapshot order. Returns "" when the tab
// has no panes in this workspace.
func findTabAnchorPane(panes []Pane, tabID, workspaceID string) string {
	first := ""
	for _, p := range panes {
		if p.TabID != tabID || p.WorkspaceID != workspaceID {
			continue
		}
		if p.Focused {
			return p.PaneID
		}
		if first == "" {
			first = p.PaneID
		}
	}
	return first
}
