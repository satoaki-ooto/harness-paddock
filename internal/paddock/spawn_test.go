package paddock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeSpawnRole(t *testing.T, toml string) []RoleSource {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "role.toml")
	if err := os.WriteFile(path, []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	return []RoleSource{{Dir: dir, Scope: "test"}}
}

func TestResolveSpawnConfigKindOverrideGuard(t *testing.T) {
	const pinnedRole = `name = "coder"
default_kind = "claude"
model = "opus"
effort = "low"
`
	const unpinnedRole = `name = "free"
`
	tests := []struct {
		name       string
		roleName   string
		roleTOML   string
		kind       string
		model      string
		effort     string
		wantErr    bool
		errIs      error
		wantKind   string
		wantModel  string
		wantEffort string
		wantArgs   []string
	}{
		{
			name:     "kind mismatch is rejected",
			roleName: "coder",
			roleTOML: pinnedRole,
			kind:     "agy",
			wantErr:  true,
			errIs:    ErrKindOverride,
		},
		{
			name:       "matching kind is allowed",
			roleName:   "coder",
			roleTOML:   pinnedRole,
			kind:       "claude",
			wantKind:   "claude",
			wantModel:  "opus",
			wantEffort: "low",
		},
		{
			name:       "empty kind falls back to default_kind",
			roleName:   "coder",
			roleTOML:   pinnedRole,
			wantKind:   "claude",
			wantModel:  "opus",
			wantEffort: "low",
		},
		{
			name:     "unpinned role accepts kind override",
			roleName: "free",
			roleTOML: unpinnedRole,
			kind:     "agy",
			wantKind: "agy",
		},
		{
			name:     "unpinned role without kind errors",
			roleName: "free",
			roleTOML: unpinnedRole,
			wantErr:  true,
		},
		{
			name:       "model and effort may be overridden",
			roleName:   "coder",
			roleTOML:   pinnedRole,
			model:      "sonnet",
			effort:     "high",
			wantKind:   "claude",
			wantModel:  "sonnet",
			wantEffort: "high",
			wantArgs:   []string{"--model", "sonnet", "--effort", "high"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := SpawnRequest{
				Role:        tt.roleName,
				RoleSources: writeSpawnRole(t, tt.roleTOML),
				Kind:        tt.kind,
				Model:       tt.model,
				Effort:      tt.effort,
			}
			got, err := resolveSpawnConfig(req)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tt.errIs != nil {
					if !errors.Is(err, tt.errIs) {
						t.Fatalf("error %v does not wrap %v", err, tt.errIs)
					}
				} else if errors.Is(err, ErrKindOverride) {
					t.Fatalf("unexpected ErrKindOverride: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.profile.Kind != tt.wantKind {
				t.Fatalf("kind = %q, want %q", got.profile.Kind, tt.wantKind)
			}
			if got.model != tt.wantModel {
				t.Fatalf("model = %q, want %q", got.model, tt.wantModel)
			}
			if got.effort != tt.wantEffort {
				t.Fatalf("effort = %q, want %q", got.effort, tt.wantEffort)
			}
			if tt.wantArgs != nil && !slices.Equal(got.agentArgs, tt.wantArgs) {
				t.Fatalf("agentArgs = %q, want %q", got.agentArgs, tt.wantArgs)
			}
		})
	}
}

func TestSpawnDryRunHerdrNativeArgOrder(t *testing.T) {
	roleTOML := `name = "coder"
default_kind = "claude"
model = "opus"
effort = "low"
extra_args = ["--allowed-tools", "Bash(git *)", "path with 'quote'"]
`
	req := SpawnRequest{
		Role:        "coder",
		RoleSources: writeSpawnRole(t, roleTOML),
		Model:       "sonnet",
		Effort:      "high",
		ExtraArgs:   []string{"--cli-flag", "cli value"},
		DryRun:      true,
		CWD:         "/tmp/work",
	}
	res, err := Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("Spawn dry-run failed: %v", err)
	}
	if !res.DryRun {
		t.Fatal("expected DryRun result")
	}
	if len(res.PlannedCommands) != 2 {
		t.Fatalf("got %d planned commands, want 2: %q", len(res.PlannedCommands), res.PlannedCommands)
	}
	start := res.PlannedCommands[1]
	sep := slices.Index(start, "--")
	if sep < 0 {
		t.Fatalf("agent start command missing -- separator: %q", start)
	}
	wantHead := []string{"herdr", "agent", "start", MakeAgentName("coder", "<pane>"), "--kind", "claude", "--pane", "<pane_id>"}
	if !slices.Equal(start[:sep], wantHead) {
		t.Fatalf("command head = %q, want %q", start[:sep], wantHead)
	}
	wantArgs := []string{
		"--model", "sonnet", "--effort", "high",
		"--allowed-tools", "Bash(git *)", "path with 'quote'",
		"--cli-flag", "cli value",
	}
	if got := start[sep+1:]; !slices.Equal(got, wantArgs) {
		t.Fatalf("agent args = %q, want %q", got, wantArgs)
	}
}

func TestSpawnDryRunPaneRunArgOrderAndQuoting(t *testing.T) {
	tests := []struct {
		name     string
		roleTOML string
		req      SpawnRequest
		wantKind string
		wantCmd  string
	}{
		{
			name: "pig preserves order and quotes unsafe args",
			roleTOML: `name = "worker"
default_kind = "pig"
model = "claude-sonnet"
effort = "medium"
extra_args = ["--allowed-tools", "Bash(git *)", "path with 'quote'"]
`,
			req: SpawnRequest{
				Role:      "worker",
				Model:     "opus",
				Effort:    "low",
				ExtraArgs: []string{"--cli", "a b"},
				DryRun:    true,
				CWD:       "/tmp/work",
			},
			wantKind: "pig",
			wantCmd:  `pig --model opus --thinking low --allowed-tools 'Bash(git *)' 'path with '\''quote'\''' --cli 'a b'`,
		},
		{
			name: "octet uses reasoning flag and quotes spaced paths",
			roleTOML: `name = "analyst"
default_kind = "octet"
extra_args = ["--add-dir", "/tmp/my dir"]
`,
			req: SpawnRequest{
				Role:      "analyst",
				Model:     "sonnet",
				Effort:    "high",
				ExtraArgs: []string{"--json"},
				DryRun:    true,
				CWD:       "/tmp/work",
			},
			wantKind: "octet",
			wantCmd:  `octet --model sonnet --reasoning high --add-dir '/tmp/my dir' --json`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := tt.req
			req.RoleSources = writeSpawnRole(t, tt.roleTOML)
			res, err := Spawn(context.Background(), req)
			if err != nil {
				t.Fatalf("Spawn dry-run failed: %v", err)
			}
			if res.Kind != tt.wantKind || res.Launcher != "herdr-pane-run" || res.AgentName != "" {
				t.Fatalf("unexpected result: %+v", res)
			}
			if len(res.PlannedCommands) != 2 {
				t.Fatalf("got %d planned commands, want 2: %q", len(res.PlannedCommands), res.PlannedCommands)
			}
			run := res.PlannedCommands[1]
			wantHead := []string{"herdr", "pane", "run", "<pane_id>"}
			if !slices.Equal(run[:4], wantHead) || len(run) != 5 {
				t.Fatalf("pane run command = %q, want head %q plus joined command", run, wantHead)
			}
			if run[4] != tt.wantCmd {
				t.Fatalf("joined command = %q, want %q", run[4], tt.wantCmd)
			}
		})
	}
}
