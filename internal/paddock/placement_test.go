package paddock

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestResolvePlacement(t *testing.T) {
	tests := []struct {
		name    string
		req     SpawnRequest
		want    placementPlan
		wantErr bool
		wantSub string
	}{
		{name: "defaults to current-pane right", req: SpawnRequest{}, want: placementPlan{mode: placementCurrentPane, direction: "right"}},
		{name: "explicit pane target", req: SpawnRequest{Target: strPtr("pane")}, want: placementPlan{mode: placementCurrentPane, direction: "right"}},
		{name: "direction down alone", req: SpawnRequest{Direction: strPtr("down")}, want: placementPlan{mode: placementCurrentPane, direction: "down"}},
		{name: "explicit pane with direction down", req: SpawnRequest{Target: strPtr("pane"), Direction: strPtr("down")}, want: placementPlan{mode: placementCurrentPane, direction: "down"}},
		{name: "target tab", req: SpawnRequest{Target: strPtr("tab")}, want: placementPlan{mode: placementNewTab}},
		{name: "target tab with label", req: SpawnRequest{Target: strPtr("tab"), TabLabel: strPtr("reviewers")}, want: placementPlan{mode: placementNewTab, tabLabel: "reviewers"}},
		{name: "tab alone splits existing tab", req: SpawnRequest{Tab: strPtr("tab-1")}, want: placementPlan{mode: placementExistingTab, direction: "right", tab: "tab-1"}},
		{name: "explicit pane with tab", req: SpawnRequest{Target: strPtr("pane"), Tab: strPtr("tab-1")}, want: placementPlan{mode: placementExistingTab, direction: "right", tab: "tab-1"}},
		{name: "existing tab direction down", req: SpawnRequest{Tab: strPtr("tab-1"), Direction: strPtr("down")}, want: placementPlan{mode: placementExistingTab, direction: "down", tab: "tab-1"}},
		{name: "tab value not trimmed", req: SpawnRequest{Tab: strPtr("  tab-1  ")}, want: placementPlan{mode: placementExistingTab, direction: "right", tab: "  tab-1  "}},
		{name: "tab label not trimmed", req: SpawnRequest{Target: strPtr("tab"), TabLabel: strPtr("  lbl  ")}, want: placementPlan{mode: placementNewTab, tabLabel: "  lbl  "}},
		{name: "branch alone is worktree", req: SpawnRequest{Branch: "feat/x"}, want: placementPlan{mode: placementWorktree}},

		{name: "target case sensitive", req: SpawnRequest{Target: strPtr("Tab")}, wantErr: true, wantSub: "--target"},
		{name: "target uppercase", req: SpawnRequest{Target: strPtr("TAB")}, wantErr: true, wantSub: "--target"},
		{name: "target surrounding space", req: SpawnRequest{Target: strPtr(" pane ")}, wantErr: true, wantSub: "--target"},
		{name: "target unknown", req: SpawnRequest{Target: strPtr("tabs")}, wantErr: true, wantSub: "--target"},
		{name: "target empty string", req: SpawnRequest{Target: strPtr("")}, wantErr: true, wantSub: "--target"},
		{name: "direction case sensitive", req: SpawnRequest{Direction: strPtr("Down")}, wantErr: true, wantSub: "--direction"},
		{name: "direction uppercase", req: SpawnRequest{Direction: strPtr("RIGHT")}, wantErr: true, wantSub: "--direction"},
		{name: "direction unknown", req: SpawnRequest{Direction: strPtr("left")}, wantErr: true, wantSub: "--direction"},
		{name: "direction surrounding space", req: SpawnRequest{Direction: strPtr(" right ")}, wantErr: true, wantSub: "--direction"},
		{name: "direction empty string", req: SpawnRequest{Direction: strPtr("")}, wantErr: true, wantSub: "--direction"},
		{name: "tab empty string", req: SpawnRequest{Tab: strPtr("")}, wantErr: true, wantSub: "--tab"},
		{name: "tab whitespace only", req: SpawnRequest{Tab: strPtr("  \t ")}, wantErr: true, wantSub: "--tab"},
		{name: "tab label empty string", req: SpawnRequest{Target: strPtr("tab"), TabLabel: strPtr("")}, wantErr: true, wantSub: "--tab-label"},
		{name: "tab label whitespace only", req: SpawnRequest{Target: strPtr("tab"), TabLabel: strPtr("   ")}, wantErr: true, wantSub: "--tab-label"},

		{name: "branch with explicit pane target", req: SpawnRequest{Branch: "b", Target: strPtr("pane")}, wantErr: true, wantSub: "--branch"},
		{name: "branch with tab target", req: SpawnRequest{Branch: "b", Target: strPtr("tab")}, wantErr: true, wantSub: "--branch"},
		{name: "branch with tab", req: SpawnRequest{Branch: "b", Tab: strPtr("t")}, wantErr: true, wantSub: "--branch"},
		{name: "branch with tab label", req: SpawnRequest{Branch: "b", Target: strPtr("tab"), TabLabel: strPtr("l")}, wantErr: true, wantSub: "--branch"},
		{name: "branch with explicit right direction", req: SpawnRequest{Branch: "b", Direction: strPtr("right")}, wantErr: true, wantSub: "--branch"},
		{name: "branch with down direction", req: SpawnRequest{Branch: "b", Direction: strPtr("down")}, wantErr: true, wantSub: "--branch"},
		{name: "branch with all placement flags", req: SpawnRequest{Branch: "b", Target: strPtr("tab"), TabLabel: strPtr("l"), Direction: strPtr("down")}, wantErr: true, wantSub: "--branch"},

		{name: "target tab with tab", req: SpawnRequest{Target: strPtr("tab"), Tab: strPtr("t")}, wantErr: true, wantSub: "--target"},
		{name: "target tab with explicit right", req: SpawnRequest{Target: strPtr("tab"), Direction: strPtr("right")}, wantErr: true, wantSub: "--target"},
		{name: "target tab with down", req: SpawnRequest{Target: strPtr("tab"), Direction: strPtr("down")}, wantErr: true, wantSub: "--target"},
		{name: "target tab with tab label and direction", req: SpawnRequest{Target: strPtr("tab"), Tab: strPtr("t"), Direction: strPtr("down")}, wantErr: true, wantSub: "--target"},
		{name: "tab label without target", req: SpawnRequest{TabLabel: strPtr("l")}, wantErr: true, wantSub: "--tab-label"},
		{name: "tab label with explicit pane", req: SpawnRequest{Target: strPtr("pane"), TabLabel: strPtr("l")}, wantErr: true, wantSub: "--tab-label"},
		{name: "tab label with existing tab", req: SpawnRequest{Tab: strPtr("t"), TabLabel: strPtr("l")}, wantErr: true, wantSub: "--tab-label"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolvePlacement(tt.req)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if !errors.Is(err, ErrInvalidPlacement) {
					t.Fatalf("error %v does not wrap ErrInvalidPlacement", err)
				}
				if tt.wantSub != "" && !strings.Contains(err.Error(), tt.wantSub) {
					t.Fatalf("error %q does not mention %q", err, tt.wantSub)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("plan = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestResolveSpawnConfigPlacementValidatedBeforeRole(t *testing.T) {
	const roleTOML = `name = "coder"
default_kind = "claude"
`
	req := SpawnRequest{
		Role:        "missing-role",
		RoleSources: writeSpawnRole(t, roleTOML),
		Target:      strPtr("bogus"),
		DryRun:      true,
	}
	if _, err := resolveSpawnConfig(req); !errors.Is(err, ErrInvalidPlacement) {
		t.Fatalf("resolveSpawnConfig error = %v, want ErrInvalidPlacement", err)
	}
	if _, err := Spawn(context.Background(), req); !errors.Is(err, ErrInvalidPlacement) {
		t.Fatalf("Spawn error = %v, want ErrInvalidPlacement", err)
	}

	req.Target = nil
	if _, err := resolveSpawnConfig(req); err == nil || errors.Is(err, ErrInvalidPlacement) {
		t.Fatalf("valid placement should reach role lookup, got %v", err)
	}
}

func TestSpawnDryRunPlacementCommands(t *testing.T) {
	const roleTOML = `name = "coder"
default_kind = "claude"
`
	tests := []struct {
		name string
		req  SpawnRequest
		want [][]string
	}{
		{
			name: "current-pane defaults to right",
			req:  SpawnRequest{},
			want: [][]string{{"herdr", "pane", "split", "--current", "--direction", "right", "--cwd", "/tmp/work", "--no-focus"}},
		},
		{
			name: "current-pane down",
			req:  SpawnRequest{Direction: strPtr("down")},
			want: [][]string{{"herdr", "pane", "split", "--current", "--direction", "down", "--cwd", "/tmp/work", "--no-focus"}},
		},
		{
			name: "explicit pane target",
			req:  SpawnRequest{Target: strPtr("pane")},
			want: [][]string{{"herdr", "pane", "split", "--current", "--direction", "right", "--cwd", "/tmp/work", "--no-focus"}},
		},
		{
			name: "new-tab without label",
			req:  SpawnRequest{Target: strPtr("tab")},
			want: [][]string{{"herdr", "tab", "create", "--workspace", "<workspace_id>", "--cwd", "/tmp/work", "--no-focus"}},
		},
		{
			name: "new-tab with label",
			req:  SpawnRequest{Target: strPtr("tab"), TabLabel: strPtr("reviewers")},
			want: [][]string{{"herdr", "tab", "create", "--workspace", "<workspace_id>", "--cwd", "/tmp/work", "--label", "reviewers", "--no-focus"}},
		},
		{
			name: "new-tab keeps placeholder with caller workspace",
			req:  SpawnRequest{Target: strPtr("tab"), CallerWorkspaceID: "w-123"},
			want: [][]string{{"herdr", "tab", "create", "--workspace", "<workspace_id>", "--cwd", "/tmp/work", "--no-focus"}},
		},
		{
			name: "existing-tab right",
			req:  SpawnRequest{Tab: strPtr("tab-42")},
			want: [][]string{{"herdr", "pane", "split", "--pane", "<tab_pane_id>", "--direction", "right", "--cwd", "/tmp/work", "--no-focus"}},
		},
		{
			name: "existing-tab down",
			req:  SpawnRequest{Tab: strPtr("tab-42"), Direction: strPtr("down")},
			want: [][]string{{"herdr", "pane", "split", "--pane", "<tab_pane_id>", "--direction", "down", "--cwd", "/tmp/work", "--no-focus"}},
		},
		{
			name: "existing-tab keeps placeholder with caller workspace",
			req:  SpawnRequest{Tab: strPtr("tab-42"), CallerWorkspaceID: "w-123"},
			want: [][]string{{"herdr", "pane", "split", "--pane", "<tab_pane_id>", "--direction", "right", "--cwd", "/tmp/work", "--no-focus"}},
		},
		{
			name: "worktree",
			req:  SpawnRequest{Branch: "feat/x"},
			want: [][]string{
				{"wt", "switch", "feat/x", "--no-cd", "--format=json"},
				{"herdr", "worktree", "open", "--path", "<wt_path>", "--label", "feat/x", "--no-focus", "--json"},
			},
		},
		{
			name: "worktree create",
			req:  SpawnRequest{Branch: "feat/x", Create: true},
			want: [][]string{
				{"wt", "switch", "--create", "feat/x", "--no-cd", "--format=json"},
				{"herdr", "worktree", "open", "--path", "<wt_path>", "--label", "feat/x", "--no-focus", "--json"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := tt.req
			req.Role = "coder"
			req.RoleSources = writeSpawnRole(t, roleTOML)
			req.DryRun = true
			req.CWD = "/tmp/work"
			res, err := Spawn(context.Background(), req)
			if err != nil {
				t.Fatalf("Spawn dry-run failed: %v", err)
			}
			if !res.DryRun {
				t.Fatal("expected DryRun result")
			}
			if len(res.PlannedCommands) != len(tt.want)+1 {
				t.Fatalf("got %d planned commands, want %d target + 1 launch: %q", len(res.PlannedCommands), len(tt.want), res.PlannedCommands)
			}
			for i, want := range tt.want {
				if !slices.Equal(res.PlannedCommands[i], want) {
					t.Fatalf("planned command %d = %q, want %q", i, res.PlannedCommands[i], want)
				}
			}
			if res.WorkspaceID != "" || res.TabID != "" || res.TabLabel != "" || res.PaneID != "" {
				t.Fatalf("dry-run result must keep IDs empty: %+v", res)
			}
		})
	}
}

func TestEnsureTargetPaneCurrentPane(t *testing.T) {
	for _, direction := range []string{"right", "down"} {
		t.Run(direction, func(t *testing.T) {
			stubRunCmd(t, func(_ context.Context, name string, args ...string) ([]byte, error) {
				want := []string{"pane", "split", "--current", "--direction", direction, "--cwd", "/work", "--no-focus"}
				if name != "herdr" || !slices.Equal(args, want) {
					t.Fatalf("unexpected command: %s %v", name, args)
				}
				return []byte(`{"result":{"pane":{"workspace_id":"w1","tab_id":"t1","pane_id":"p1"}}}`), nil
			})
			stubFetchSnapshot(t, nil)
			target, err := ensureTargetPane(context.Background(), SpawnRequest{CWD: "/work"}, placementPlan{mode: placementCurrentPane, direction: direction})
			if err != nil {
				t.Fatalf("ensureTargetPane failed: %v", err)
			}
			if target.workspaceID != "w1" || target.tabID != "t1" || target.paneID != "p1" {
				t.Fatalf("unexpected target: %+v", target)
			}
		})
	}
}

func TestEnsureTargetPaneRequiresCallerWorkspace(t *testing.T) {
	plans := map[placementMode]placementPlan{
		placementNewTab:      {mode: placementNewTab},
		placementExistingTab: {mode: placementExistingTab, direction: "right", tab: "tab-1"},
	}
	for mode, plan := range plans {
		t.Run(string(mode), func(t *testing.T) {
			stubRunCmd(t, func(context.Context, string, ...string) ([]byte, error) {
				t.Error("runCmd called unexpectedly")
				return nil, errors.New("unexpected runCmd call")
			})
			stubFetchSnapshot(t, nil)
			_, err := ensureTargetPane(context.Background(), SpawnRequest{CWD: "/work"}, plan)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), "HERDR_WORKSPACE_ID") || !strings.Contains(err.Error(), string(mode)) {
				t.Fatalf("error %q must mention HERDR_WORKSPACE_ID and mode %q", err, mode)
			}
			if errors.Is(err, ErrInvalidPlacement) {
				t.Fatalf("error must not wrap ErrInvalidPlacement: %v", err)
			}
		})
	}
}

func TestEnsureTargetPanePlacementStubsNotImplemented(t *testing.T) {
	plans := map[placementMode]placementPlan{
		placementNewTab:      {mode: placementNewTab},
		placementExistingTab: {mode: placementExistingTab, direction: "right", tab: "tab-1"},
	}
	for mode, plan := range plans {
		t.Run(string(mode), func(t *testing.T) {
			stubRunCmd(t, func(context.Context, string, ...string) ([]byte, error) {
				t.Error("runCmd called unexpectedly")
				return nil, errors.New("unexpected runCmd call")
			})
			stubFetchSnapshot(t, nil)
			_, err := ensureTargetPane(context.Background(), SpawnRequest{CWD: "/work", CallerWorkspaceID: "w-1"}, plan)
			if !errors.Is(err, errPlacementNotImplemented) {
				t.Fatalf("error = %v, want errPlacementNotImplemented", err)
			}
		})
	}
}

func TestEnsureTargetPaneWorktree(t *testing.T) {
	t.Run("opens new workspace when none matches", func(t *testing.T) {
		stubFetchSnapshot(t, &Snapshot{})
		stubRunCmd(t, func(_ context.Context, name string, args ...string) ([]byte, error) {
			switch {
			case name == "wt" && slices.Equal(args, []string{"switch", "feat/x", "--no-cd", "--format=json"}):
				return []byte(`{"path":"/wt/feat"}`), nil
			case name == "herdr" && slices.Equal(args, []string{"worktree", "list", "--cwd", "/repo", "--json"}):
				return []byte(`{"result":{"source":{"repo_root":"/repo"}}}`), nil
			case name == "herdr" && slices.Equal(args, []string{"worktree", "open", "--cwd", "/repo", "--path", "/wt/feat", "--label", "feat/x", "--no-focus", "--json"}):
				return []byte(`{"result":{"workspace":{"workspace_id":"w9"},"tab":{"tab_id":"t9"},"root_pane":{"pane_id":"p9"}}}`), nil
			default:
				t.Fatalf("unexpected command: %s %v", name, args)
				return nil, nil
			}
		})
		target, err := ensureTargetPane(context.Background(), SpawnRequest{Branch: "feat/x", CWD: "/repo"}, placementPlan{mode: placementWorktree})
		if err != nil {
			t.Fatalf("ensureTargetPane failed: %v", err)
		}
		if target.workspaceID != "w9" || target.tabID != "t9" || target.paneID != "p9" || target.worktreePath != "/wt/feat" {
			t.Fatalf("unexpected target: %+v", target)
		}
	})

	t.Run("splits pane in existing workspace", func(t *testing.T) {
		snap := Snapshot{
			Workspaces: []Workspace{{WorkspaceID: "w9", ActiveTabID: "t9", Worktree: &Worktree{CheckoutPath: "/wt/feat"}}},
			Panes:      []Pane{{PaneID: "p9", WorkspaceID: "w9", TabID: "t9"}},
		}
		stubFetchSnapshot(t, &snap)
		stubRunCmd(t, func(_ context.Context, name string, args ...string) ([]byte, error) {
			switch {
			case name == "wt" && slices.Equal(args, []string{"switch", "feat/x", "--no-cd", "--format=json"}):
				return []byte(`{"path":"/wt/feat"}`), nil
			case name == "herdr" && slices.Equal(args, []string{"pane", "split", "--pane", "p9", "--direction", "right", "--cwd", "/wt/feat", "--no-focus"}):
				return []byte(`{"result":{"pane":{"workspace_id":"w9","tab_id":"t9","pane_id":"p10"}}}`), nil
			default:
				t.Fatalf("unexpected command: %s %v", name, args)
				return nil, nil
			}
		})
		target, err := ensureTargetPane(context.Background(), SpawnRequest{Branch: "feat/x", CWD: "/repo"}, placementPlan{mode: placementWorktree})
		if err != nil {
			t.Fatalf("ensureTargetPane failed: %v", err)
		}
		if target.workspaceID != "w9" || target.tabID != "t9" || target.paneID != "p10" || target.worktreePath != "/wt/feat" {
			t.Fatalf("unexpected target: %+v", target)
		}
	})
}

func TestSeamStubsRestoreOriginals(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	// Registered before the stub cleanups so LIFO ordering runs it last,
	// after both originals have been restored.
	t.Cleanup(func() {
		if _, err := runCmd(context.Background(), "paddock-seam-test-missing-binary"); err == nil {
			t.Error("runCmd stub was not restored")
		}
		if _, err := fetchSnapshot(context.Background()); err == nil {
			t.Error("fetchSnapshot stub was not restored")
		}
	})
	stubRunCmd(t, func(context.Context, string, ...string) ([]byte, error) {
		return []byte("stubbed"), nil
	})
	stubFetchSnapshot(t, &Snapshot{FocusedPaneID: "stub-sentinel"})

	out, err := runCmd(context.Background(), "anything")
	if err != nil || string(out) != "stubbed" {
		t.Fatalf("runCmd stub not active: %q, %v", out, err)
	}
	snap, err := fetchSnapshot(context.Background())
	if err != nil || snap.FocusedPaneID != "stub-sentinel" {
		t.Fatalf("fetchSnapshot stub not active: %+v, %v", snap, err)
	}
}
