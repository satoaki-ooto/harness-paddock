package paddock

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCreateTabPaneArgv(t *testing.T) {
	tests := []struct {
		name     string
		plan     placementPlan
		wantArgs []string
	}{
		{
			name:     "without label omits --label",
			plan:     placementPlan{mode: placementNewTab},
			wantArgs: []string{"tab", "create", "--workspace", "w-1", "--cwd", "/work", "--no-focus"},
		},
		{
			name:     "with label",
			plan:     placementPlan{mode: placementNewTab, tabLabel: "reviewers"},
			wantArgs: []string{"tab", "create", "--workspace", "w-1", "--cwd", "/work", "--label", "reviewers", "--no-focus"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubRunCmd(t, func(_ context.Context, name string, args ...string) ([]byte, error) {
				if name != "herdr" {
					t.Fatalf("unexpected command name: %s", name)
				}
				if !slices.Equal(args, tt.wantArgs) {
					t.Fatalf("args = %q, want %q", args, tt.wantArgs)
				}
				if slices.Contains(args, "--json") {
					t.Fatalf("herdr tab create rejects --json: %q", args)
				}
				return []byte(`{"result":{"tab":{"tab_id":"t1","workspace_id":"w-1","label":"x"},"root_pane":{"pane_id":"p1","workspace_id":"w-1","tab_id":"t1"}}}`), nil
			})
			if _, err := createTabPane(context.Background(), tt.plan, "/work", "w-1"); err != nil {
				t.Fatalf("createTabPane failed: %v", err)
			}
		})
	}
}

func TestParseTabCreateResult(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		want    paneTarget
		wantErr string
	}{
		{
			name: "normal response",
			data: `{"result":{"tab":{"tab_id":"t1","workspace_id":"w1","label":"reviewers"},"root_pane":{"pane_id":"p1","workspace_id":"w1","tab_id":"t1"}}}`,
			want: paneTarget{workspaceID: "w1", tabID: "t1", tabLabel: "reviewers", paneID: "p1"},
		},
		{
			name: "workspace falls back to root_pane",
			data: `{"result":{"tab":{"tab_id":"t1","label":"reviewers"},"root_pane":{"pane_id":"p1","workspace_id":"w9","tab_id":"t1"}}}`,
			want: paneTarget{workspaceID: "w9", tabID: "t1", tabLabel: "reviewers", paneID: "p1"},
		},
		{
			name: "empty label kept verbatim",
			data: `{"result":{"tab":{"tab_id":"t1","workspace_id":"w1","label":""},"root_pane":{"pane_id":"p1","workspace_id":"w1","tab_id":"t1"}}}`,
			want: paneTarget{workspaceID: "w1", tabID: "t1", paneID: "p1"},
		},
		{
			name: "missing label kept empty",
			data: `{"result":{"tab":{"tab_id":"t1","workspace_id":"w1"},"root_pane":{"pane_id":"p1","workspace_id":"w1","tab_id":"t1"}}}`,
			want: paneTarget{workspaceID: "w1", tabID: "t1", paneID: "p1"},
		},
		{
			name:    "invalid JSON",
			data:    `{"result":`,
			wantErr: "parse herdr tab create output",
		},
		{
			name:    "missing pane_id",
			data:    `{"result":{"tab":{"tab_id":"t1","workspace_id":"w1","label":"l"},"root_pane":{"workspace_id":"w1","tab_id":"t1"}}}`,
			wantErr: "no pane_id",
		},
		{
			name:    "missing tab_id",
			data:    `{"result":{"tab":{"workspace_id":"w1","label":"l"},"root_pane":{"pane_id":"p1","workspace_id":"w1","tab_id":"t1"}}}`,
			wantErr: "no tab_id",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseTabCreateResult([]byte(tt.data))
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error %q does not contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("target = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestCreateTabPaneRunCmdError(t *testing.T) {
	wantErr := errors.New("herdr exploded")
	stubRunCmd(t, func(context.Context, string, ...string) ([]byte, error) {
		return nil, wantErr
	})
	if _, err := createTabPane(context.Background(), placementPlan{mode: placementNewTab}, "/work", "w-1"); !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
}

func TestCreateTabPaneWorkspaceIDFallback(t *testing.T) {
	stubRunCmd(t, func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "herdr" {
			t.Fatalf("unexpected command name: %s", name)
		}
		return []byte(`{"result":{"tab":{"tab_id":"t1","label":"x"},"root_pane":{"pane_id":"p1"}}}`), nil
	})
	target, err := createTabPane(context.Background(), placementPlan{mode: placementNewTab}, "/work", "w-1")
	if err != nil {
		t.Fatalf("createTabPane failed: %v", err)
	}
	if target.workspaceID != "w-1" {
		t.Fatalf("workspaceID = %q, want %q", target.workspaceID, "w-1")
	}
	if target.tabID != "t1" || target.paneID != "p1" {
		t.Fatalf("unexpected target: %+v", target)
	}
}

func TestExecuteSpawnNewTabPropagatesTabLabel(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	const roleTOML = `name = "coder"
default_kind = "claude"
`
	stubFetchSnapshot(t, nil)
	stubRunCmd(t, func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch {
		case name == "herdr" && slices.Equal(args, []string{"tab", "create", "--workspace", "w-1", "--cwd", "/work", "--label", "reviewers", "--no-focus"}):
			return []byte(`{"result":{"tab":{"tab_id":"t9","workspace_id":"w-1","label":"reviewers"},"root_pane":{"pane_id":"p9","workspace_id":"w-1","tab_id":"t9"}}}`), nil
		case name == "herdr" && slices.Equal(args, []string{"agent", "start", "coder-p9", "--kind", "claude", "--pane", "p9"}):
			return []byte(`{}`), nil
		default:
			t.Fatalf("unexpected command: %s %v", name, args)
			return nil, nil
		}
	})
	res, err := Spawn(context.Background(), SpawnRequest{
		Role:              "coder",
		RoleSources:       writeSpawnRole(t, roleTOML),
		Target:            strPtr("tab"),
		TabLabel:          strPtr("reviewers"),
		CWD:               "/work",
		CallerWorkspaceID: "w-1",
		StateFile:         filepath.Join(t.TempDir(), "state.json"),
	})
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	if res.WorkspaceID != "w-1" || res.TabID != "t9" || res.TabLabel != "reviewers" || res.PaneID != "p9" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.AgentName != "coder-p9" {
		t.Fatalf("agent name = %q, want %q", res.AgentName, "coder-p9")
	}
}

func TestExecuteSpawnCurrentPaneLeavesTabLabelEmpty(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	const roleTOML = `name = "coder"
default_kind = "claude"
`
	stubFetchSnapshot(t, nil)
	stubRunCmd(t, func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch {
		case name == "herdr" && slices.Equal(args, []string{"pane", "split", "--current", "--direction", "right", "--cwd", "/work", "--no-focus"}):
			return []byte(`{"result":{"pane":{"workspace_id":"w1","tab_id":"t1","pane_id":"p1"}}}`), nil
		case name == "herdr" && slices.Equal(args, []string{"agent", "start", "coder-p1", "--kind", "claude", "--pane", "p1"}):
			return []byte(`{}`), nil
		default:
			t.Fatalf("unexpected command: %s %v", name, args)
			return nil, nil
		}
	})
	res, err := Spawn(context.Background(), SpawnRequest{
		Role:        "coder",
		RoleSources: writeSpawnRole(t, roleTOML),
		CWD:         "/work",
		StateFile:   filepath.Join(t.TempDir(), "state.json"),
	})
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	if res.TabID != "t1" || res.TabLabel != "" || res.PaneID != "p1" {
		t.Fatalf("unexpected result: %+v", res)
	}
}
