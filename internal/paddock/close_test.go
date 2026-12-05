package paddock

import "testing"

func TestResolveCloseTargetGuards(t *testing.T) {
	snap := Snapshot{
		Workspaces: []Workspace{{WorkspaceID: "w0", Label: "demo"}},
		Tabs:       []Tab{{TabID: "w0:t1", WorkspaceID: "w0", Label: "1"}},
		Panes: []Pane{
			{PaneID: "w0:p1", TabID: "w0:t1", WorkspaceID: "w0"},
			{PaneID: "w0:p6", TabID: "w0:t1", WorkspaceID: "w0", Agent: "claude"},
			{PaneID: "w0:p9", TabID: "w0:t1", WorkspaceID: "w0"},
		},
		Agents: []Agent{
			{PaneID: "w0:p6", TabID: "w0:t1", WorkspaceID: "w0", Kind: "claude", Name: "inspector-w0p6"},
		},
	}
	st := State{
		ByPaneID: map[string]RoleMeta{
			"w0:p6": {Role: "inspector"},
		},
	}

	got, err := ResolveCloseTarget(snap, st, "inspector-w0p6", "w0:p1", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.PaneID != "w0:p6" || got.Role != "inspector" {
		t.Fatalf("unexpected result: %+v", got)
	}

	if _, err := ResolveCloseTarget(snap, st, "w0:p1", "w0:p1", true); err == nil {
		t.Fatal("expected error when closing self pane")
	}
	if _, err := ResolveCloseTarget(snap, st, "w0:p9", "w0:p1", false); err == nil {
		t.Fatal("expected error when closing unmanaged pane without --force")
	}
	if _, err := ResolveCloseTarget(snap, st, "w0:p9", "w0:p1", true); err != nil {
		t.Fatalf("expected --force to allow closing unmanaged pane, got: %v", err)
	}
}
