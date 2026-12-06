package paddock

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func stubFetchSnapshotError(t *testing.T, err error) {
	t.Helper()
	orig := fetchSnapshot
	fetchSnapshot = func(context.Context) (Snapshot, error) {
		return Snapshot{}, err
	}
	t.Cleanup(func() { fetchSnapshot = orig })
}

func TestSplitExistingTabPane(t *testing.T) {
	const (
		cwd       = "/work/dir"
		workspace = "w-1"
	)
	tests := []struct {
		name         string
		snap         Snapshot
		plan         placementPlan
		wantPane     string
		wantTabID    string
		wantTabLabel string
	}{
		{
			name: "matches by exact tab_id and prefers focused pane",
			snap: Snapshot{
				Tabs: []Tab{
					{TabID: "t-main", WorkspaceID: "w-1", Label: "main"},
					{TabID: "t-rev", WorkspaceID: "w-1", Label: "review"},
				},
				Panes: []Pane{
					{PaneID: "p-main-1", TabID: "t-main", WorkspaceID: "w-1"},
					{PaneID: "p-main-2", TabID: "t-main", WorkspaceID: "w-1", Focused: true},
					{PaneID: "p-rev-1", TabID: "t-rev", WorkspaceID: "w-1"},
				},
			},
			plan:         placementPlan{mode: placementExistingTab, direction: "right", tab: "t-main"},
			wantPane:     "p-main-2",
			wantTabID:    "t-main",
			wantTabLabel: "main",
		},
		{
			name: "tab_id wins over another tab's label",
			snap: Snapshot{
				Tabs: []Tab{
					{TabID: "t-b", WorkspaceID: "w-1", Label: "t-a"},
					{TabID: "t-a", WorkspaceID: "w-1", Label: "alpha"},
				},
				Panes: []Pane{
					{PaneID: "p-b", TabID: "t-b", WorkspaceID: "w-1", Focused: true},
					{PaneID: "p-a", TabID: "t-a", WorkspaceID: "w-1"},
				},
			},
			plan:         placementPlan{mode: placementExistingTab, direction: "right", tab: "t-a"},
			wantPane:     "p-a",
			wantTabID:    "t-a",
			wantTabLabel: "alpha",
		},
		{
			name: "tab_id wins over multiple tabs sharing the label",
			snap: Snapshot{
				Tabs: []Tab{
					{TabID: "t-b", WorkspaceID: "w-1", Label: "t-a"},
					{TabID: "t-c", WorkspaceID: "w-1", Label: "t-a"},
					{TabID: "t-a", WorkspaceID: "w-1", Label: "alpha"},
				},
				Panes: []Pane{
					{PaneID: "p-b", TabID: "t-b", WorkspaceID: "w-1", Focused: true},
					{PaneID: "p-c", TabID: "t-c", WorkspaceID: "w-1"},
					{PaneID: "p-a", TabID: "t-a", WorkspaceID: "w-1"},
				},
			},
			plan:         placementPlan{mode: placementExistingTab, direction: "right", tab: "t-a"},
			wantPane:     "p-a",
			wantTabID:    "t-a",
			wantTabLabel: "alpha",
		},
		{
			name: "matches by unique label",
			snap: Snapshot{
				Tabs: []Tab{
					{TabID: "t-main", WorkspaceID: "w-1", Label: "main"},
					{TabID: "t-rev", WorkspaceID: "w-1", Label: "review"},
				},
				Panes: []Pane{
					{PaneID: "p-main-1", TabID: "t-main", WorkspaceID: "w-1"},
					{PaneID: "p-rev-1", TabID: "t-rev", WorkspaceID: "w-1"},
				},
			},
			plan:         placementPlan{mode: placementExistingTab, direction: "right", tab: "review"},
			wantPane:     "p-rev-1",
			wantTabID:    "t-rev",
			wantTabLabel: "review",
		},
		{
			name: "label match is scoped to workspace",
			snap: Snapshot{
				Tabs: []Tab{
					{TabID: "t-main", WorkspaceID: "w-1", Label: "main"},
					{TabID: "t-oth", WorkspaceID: "w-2", Label: "main"},
				},
				Panes: []Pane{
					{PaneID: "p-main", TabID: "t-main", WorkspaceID: "w-1"},
					{PaneID: "p-oth", TabID: "t-oth", WorkspaceID: "w-2", Focused: true},
				},
			},
			plan:         placementPlan{mode: placementExistingTab, direction: "right", tab: "main"},
			wantPane:     "p-main",
			wantTabID:    "t-main",
			wantTabLabel: "main",
		},
		{
			name: "falls back to first pane ignoring focused panes elsewhere",
			snap: Snapshot{
				Tabs: []Tab{
					{TabID: "t-x", WorkspaceID: "w-1", Label: "x"},
					{TabID: "t-y", WorkspaceID: "w-2", Label: "y"},
					{TabID: "t-t", WorkspaceID: "w-1", Label: "target"},
				},
				Panes: []Pane{
					{PaneID: "p-x", TabID: "t-x", WorkspaceID: "w-1", Focused: true},
					{PaneID: "p-y", TabID: "t-y", WorkspaceID: "w-2", Focused: true},
					{PaneID: "p-t1", TabID: "t-t", WorkspaceID: "w-1"},
					{PaneID: "p-t2", TabID: "t-t", WorkspaceID: "w-1"},
				},
			},
			plan:         placementPlan{mode: placementExistingTab, direction: "right", tab: "t-t"},
			wantPane:     "p-t1",
			wantTabID:    "t-t",
			wantTabLabel: "target",
		},
		{
			name: "forwards direction down",
			snap: Snapshot{
				Tabs:  []Tab{{TabID: "t-main", WorkspaceID: "w-1", Label: "main"}},
				Panes: []Pane{{PaneID: "p-main-1", TabID: "t-main", WorkspaceID: "w-1"}},
			},
			plan:         placementPlan{mode: placementExistingTab, direction: "down", tab: "t-main"},
			wantPane:     "p-main-1",
			wantTabID:    "t-main",
			wantTabLabel: "main",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubFetchSnapshot(t, &tt.snap)
			calls := 0
			stubRunCmd(t, func(_ context.Context, name string, args ...string) ([]byte, error) {
				calls++
				want := []string{"pane", "split", "--pane", tt.wantPane, "--direction", tt.plan.direction, "--cwd", cwd, "--no-focus"}
				if name != "herdr" || !slices.Equal(args, want) {
					t.Fatalf("unexpected command: %s %v", name, args)
				}
				return []byte(fmt.Sprintf(`{"result":{"pane":{"workspace_id":"w-1","tab_id":%q,"pane_id":"p-new"}}}`, tt.wantTabID)), nil
			})
			target, err := splitExistingTabPane(context.Background(), tt.plan, cwd, workspace)
			if err != nil {
				t.Fatalf("splitExistingTabPane failed: %v", err)
			}
			if calls != 1 {
				t.Fatalf("runCmd called %d times, want 1", calls)
			}
			if target.workspaceID != "w-1" || target.tabID != tt.wantTabID || target.paneID != "p-new" {
				t.Fatalf("unexpected target ids: %+v", target)
			}
			if target.tabLabel != tt.wantTabLabel {
				t.Fatalf("tabLabel = %q, want %q", target.tabLabel, tt.wantTabLabel)
			}
			if target.worktreePath != "" {
				t.Fatalf("worktreePath must stay empty, got %q", target.worktreePath)
			}
		})
	}
}

func TestSplitExistingTabPaneErrors(t *testing.T) {
	const workspace = "w-1"
	tests := []struct {
		name       string
		snap       Snapshot
		fetchErr   error
		plan       placementPlan
		runErr     error
		runOut     []byte
		wantSubs   []string
		wantAbsent []string
	}{
		{
			name: "no tab matches",
			snap: Snapshot{
				Tabs:  []Tab{{TabID: "t-1", WorkspaceID: "w-1", Label: "a"}, {TabID: "t-9", WorkspaceID: "w-2", Label: "b"}},
				Panes: []Pane{{PaneID: "p-1", TabID: "t-1", WorkspaceID: "w-1"}},
			},
			plan:     placementPlan{mode: placementExistingTab, direction: "right", tab: "missing"},
			wantSubs: []string{"missing", "w-1"},
		},
		{
			name: "tab_id in other workspace does not match",
			snap: Snapshot{
				Tabs:  []Tab{{TabID: "t-9", WorkspaceID: "w-2", Label: "other"}},
				Panes: []Pane{{PaneID: "p-9", TabID: "t-9", WorkspaceID: "w-2"}},
			},
			plan:     placementPlan{mode: placementExistingTab, direction: "right", tab: "t-9"},
			wantSubs: []string{"t-9", "w-1"},
		},
		{
			name: "duplicate label matches list tab_ids and prompt tab_id",
			snap: Snapshot{
				Tabs: []Tab{
					{TabID: "t-d1", WorkspaceID: "w-1", Label: "dup"},
					{TabID: "t-d2", WorkspaceID: "w-1", Label: "dup"},
					{TabID: "t-dx", WorkspaceID: "w-2", Label: "dup"},
					{TabID: "t-u", WorkspaceID: "w-1", Label: "uniq"},
				},
				Panes: []Pane{{PaneID: "p-d1", TabID: "t-d1", WorkspaceID: "w-1"}},
			},
			plan:       placementPlan{mode: placementExistingTab, direction: "right", tab: "dup"},
			wantSubs:   []string{"t-d1", "t-d2", "tab_id"},
			wantAbsent: []string{"t-dx"},
		},
		{
			name: "matched tab has no panes in workspace",
			snap: Snapshot{
				Tabs: []Tab{
					{TabID: "t-e", WorkspaceID: "w-1", Label: "empty"},
					{TabID: "t-o", WorkspaceID: "w-1", Label: "other"},
				},
				Panes: []Pane{
					{PaneID: "p-o", TabID: "t-o", WorkspaceID: "w-1"},
					{PaneID: "p-x", TabID: "t-e", WorkspaceID: "w-2"},
				},
			},
			plan:     placementPlan{mode: placementExistingTab, direction: "right", tab: "t-e"},
			wantSubs: []string{"t-e", "w-1"},
		},
		{
			name:     "fetchSnapshot error propagates",
			fetchErr: errors.New("snapshot unavailable"),
			plan:     placementPlan{mode: placementExistingTab, direction: "right", tab: "t-1"},
			wantSubs: []string{"snapshot unavailable"},
		},
		{
			name: "runCmd error propagates",
			snap: Snapshot{
				Tabs:  []Tab{{TabID: "t-1", WorkspaceID: "w-1", Label: "main"}},
				Panes: []Pane{{PaneID: "p-1", TabID: "t-1", WorkspaceID: "w-1"}},
			},
			plan:     placementPlan{mode: placementExistingTab, direction: "right", tab: "t-1"},
			runErr:   errors.New("herdr pane split: boom"),
			wantSubs: []string{"boom"},
		},
		{
			name: "malformed pane split output",
			snap: Snapshot{
				Tabs:  []Tab{{TabID: "t-1", WorkspaceID: "w-1", Label: "main"}},
				Panes: []Pane{{PaneID: "p-1", TabID: "t-1", WorkspaceID: "w-1"}},
			},
			plan:     placementPlan{mode: placementExistingTab, direction: "right", tab: "t-1"},
			runOut:   []byte(`{"result":`),
			wantSubs: []string{"parse herdr pane split output"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.fetchErr != nil {
				stubFetchSnapshotError(t, tt.fetchErr)
			} else {
				stubFetchSnapshot(t, &tt.snap)
			}
			stubRunCmd(t, func(context.Context, string, ...string) ([]byte, error) {
				if tt.runErr == nil && tt.runOut == nil {
					t.Error("runCmd called unexpectedly")
				}
				return tt.runOut, tt.runErr
			})
			_, err := splitExistingTabPane(context.Background(), tt.plan, "/work/dir", workspace)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			for _, sub := range tt.wantSubs {
				if !strings.Contains(err.Error(), sub) {
					t.Fatalf("error %q does not mention %q", err, sub)
				}
			}
			for _, absent := range tt.wantAbsent {
				if strings.Contains(err.Error(), absent) {
					t.Fatalf("error %q must not mention %q", err, absent)
				}
			}
		})
	}
}

func TestExecuteSpawnExistingTabPropagatesTabLabel(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	const roleTOML = `name = "coder"
default_kind = "claude"
`
	stubFetchSnapshot(t, &Snapshot{
		Tabs: []Tab{
			{TabID: "t-rev", WorkspaceID: "w-1", Label: "reviewers"},
		},
		Panes: []Pane{
			{PaneID: "p-rev-1", TabID: "t-rev", WorkspaceID: "w-1"},
		},
	})
	stubRunCmd(t, func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch {
		case name == "herdr" && slices.Equal(args, []string{"pane", "split", "--pane", "p-rev-1", "--direction", "right", "--cwd", "/work", "--no-focus"}):
			return []byte(`{"result":{"pane":{"workspace_id":"w-1","tab_id":"t-rev","pane_id":"p-new"}}}`), nil
		case name == "herdr" && slices.Equal(args, []string{"agent", "start", "coder-p-new", "--kind", "claude", "--pane", "p-new"}):
			return []byte(`{}`), nil
		default:
			t.Fatalf("unexpected command: %s %v", name, args)
			return nil, nil
		}
	})
	res, err := Spawn(context.Background(), SpawnRequest{
		Role:              "coder",
		RoleSources:       writeSpawnRole(t, roleTOML),
		Tab:               strPtr("reviewers"),
		CWD:               "/work",
		CallerWorkspaceID: "w-1",
		StateFile:         filepath.Join(t.TempDir(), "state.json"),
	})
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	if res.WorkspaceID != "w-1" || res.TabID != "t-rev" || res.TabLabel != "reviewers" || res.PaneID != "p-new" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.AgentName != "coder-p-new" {
		t.Fatalf("agent name = %q, want %q", res.AgentName, "coder-p-new")
	}
}
