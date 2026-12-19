package paddock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func TestSpawnCodexModelDryRun(t *testing.T) {
	const model = "gpt-5.1-codex"
	tests := []struct {
		name     string
		roleTOML string
		kind     string
		model    string
	}{
		{
			name:     "CLI kind and model",
			roleTOML: "name = \"coder\"\n",
			kind:     "codex",
			model:    model,
		},
		{
			name: "role default kind and model",
			roleTOML: `name = "coder"
default_kind = "codex"
model = "gpt-5.1-codex"
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := SpawnRequest{
				Role:        "coder",
				RoleSources: writeSpawnRole(t, tt.roleTOML),
				Kind:        tt.kind,
				Model:       tt.model,
				DryRun:      true,
				CWD:         "/tmp/work",
			}
			res, err := Spawn(context.Background(), req)
			if err != nil {
				t.Fatalf("Spawn dry-run failed: %v", err)
			}
			if res.Kind != "codex" || res.Launcher != "herdr-agent" || res.Model != model || res.Effort != "" {
				t.Fatalf("unexpected result: %+v", res)
			}
			if len(res.PlannedCommands) != 2 {
				t.Fatalf("got %d planned commands, want 2: %q", len(res.PlannedCommands), res.PlannedCommands)
			}
			start := res.PlannedCommands[1]
			sep := slices.Index(start, "--")
			if sep < 0 {
				t.Fatalf("agent start command missing -- separator: %q", start)
			}
			wantHead := []string{"herdr", "agent", "start", MakeAgentName("coder", "<pane>"), "--kind", "codex", "--pane", "<pane_id>"}
			if !slices.Equal(start[:sep], wantHead) {
				t.Fatalf("command head = %q, want %q", start[:sep], wantHead)
			}
			if got := start[sep+1:]; !slices.Equal(got, []string{"--model", model}) {
				t.Fatalf("agent args = %q, want %q", got, []string{"--model", model})
			}
		})
	}
}

func TestSpawnCodexEffortFailsFast(t *testing.T) {
	tests := []struct {
		name     string
		roleTOML string
		kind     string
		effort   string
	}{
		{
			name:     "CLI effort with unpinned role",
			roleTOML: "name = \"coder\"\n",
			kind:     "codex",
			effort:   "high",
		},
		{
			name: "role effort with pinned default_kind",
			roleTOML: `name = "coder"
default_kind = "codex"
effort = "high"
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := SpawnRequest{
				Role:        "coder",
				RoleSources: writeSpawnRole(t, tt.roleTOML),
				Kind:        tt.kind,
				Effort:      tt.effort,
				DryRun:      true,
				CWD:         "/tmp/work",
			}
			wantErr := `agent "codex" does not support --effort via CLI flag`
			if _, err := Spawn(context.Background(), req); err == nil {
				t.Fatal("expected effort rejection, got nil")
			} else if err.Error() != wantErr {
				t.Fatalf("error = %q, want %q", err.Error(), wantErr)
			}

			// resolveSpawnConfig runs before the HERDR_ENV gate, so live
			// spawn fails fast with the same error and no side effects.
			t.Setenv("HERDR_ENV", "")
			req.DryRun = false
			if _, err := Spawn(context.Background(), req); err == nil {
				t.Fatal("expected effort rejection without dry-run, got nil")
			} else if err.Error() != wantErr {
				t.Fatalf("error = %q, want %q", err.Error(), wantErr)
			}
		})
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

func TestSpawnNonNativeTaskFailsBeforeSideEffects(t *testing.T) {
	tests := []struct {
		name   string
		kind   string
		task   string
		dryRun bool
	}{
		{name: "pig dry-run rejects task", kind: "pig", task: "do work", dryRun: true},
		{name: "pig live rejects task", kind: "pig", task: "do work", dryRun: false},
		{name: "octet dry-run rejects task", kind: "octet", task: "do work", dryRun: true},
		{name: "octet live rejects task", kind: "octet", task: "do work", dryRun: false},
		{name: "pig dry-run rejects whitespace-only task", kind: "pig", task: " \n\t ", dryRun: true},
		{name: "octet live rejects whitespace-only task", kind: "octet", task: " \n\t ", dryRun: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HERDR_ENV", "1")
			roleTOML := fmt.Sprintf("name = \"worker\"\ndefault_kind = %q\n", tt.kind)
			stateFile := filepath.Join(t.TempDir(), "state.json")
			if err := SaveState(stateFile, State{}); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(stateFile)
			if err != nil {
				t.Fatal(err)
			}

			var runCalls int
			stubRunCmd(t, func(ctx context.Context, name string, args ...string) ([]byte, error) {
				runCalls++
				if len(args) >= 2 && args[0] == "pane" && args[1] == "split" {
					return []byte(`{"result":{"pane":{"workspace_id":"w1","tab_id":"t1","pane_id":"w1:p9"}}}`), nil
				}
				return []byte(`{}`), nil
			})
			stubFetchSnapshot(t, nil)

			req := SpawnRequest{
				Role:        "worker",
				RoleSources: writeSpawnRole(t, roleTOML),
				Task:        tt.task,
				DryRun:      tt.dryRun,
				CWD:         "/tmp/work",
				StateFile:   stateFile,
			}
			wantErr := fmt.Sprintf("--task auto-prompt is only supported for Herdr-native agents (not %q); use pane directly or pass prompt via --", tt.kind)
			if _, err := Spawn(context.Background(), req); err == nil {
				t.Fatal("expected --task guard error, got nil")
			} else if err.Error() != wantErr {
				t.Fatalf("error %q does not equal %q", err.Error(), wantErr)
			}
			if runCalls != 0 {
				t.Fatalf("runCmd called %d times despite fail-fast guard", runCalls)
			}
			after, err := os.ReadFile(stateFile)
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Fatalf("state.json must not be mutated on fail-fast (before %q, after %q)", before, after)
			}
		})
	}
}

func TestSpawnExtraArgsConflictErrors(t *testing.T) {
	const plainRole = `name = "coder"
default_kind = "claude"
`
	tests := []struct {
		name     string
		roleTOML string
		cliArgs  []string
		wantErr  error
	}{
		{
			name: "duplicate bare flag across role extra_args and CLI args",
			roleTOML: `name = "coder"
default_kind = "claude"
extra_args = ["--add-dir", "/role"]
`,
			cliArgs: []string{"--add-dir", "/cli"},
			wantErr: ErrDuplicateFlag,
		},
		{
			name: "equals flag in role duplicates bare flag in CLI",
			roleTOML: `name = "coder"
default_kind = "claude"
extra_args = ["--mode=plan"]
`,
			cliArgs: []string{"--mode", "fast"},
			wantErr: ErrDuplicateFlag,
		},
		{
			name: "bare flag in role duplicates equals flag in CLI",
			roleTOML: `name = "coder"
default_kind = "claude"
extra_args = ["--mode", "plan"]
`,
			cliArgs: []string{"--mode=fast"},
			wantErr: ErrDuplicateFlag,
		},
		{
			name: "model flag in role extra_args",
			roleTOML: `name = "coder"
default_kind = "claude"
extra_args = ["--model", "sonnet"]
`,
			wantErr: ErrReservedFlag,
		},
		{
			name: "effort flag in role extra_args",
			roleTOML: `name = "coder"
default_kind = "claude"
extra_args = ["--effort=high"]
`,
			wantErr: ErrReservedFlag,
		},
		{
			name:     "model flag in CLI args",
			roleTOML: plainRole,
			cliArgs:  []string{"--model", "sonnet"},
			wantErr:  ErrReservedFlag,
		},
		{
			name:     "effort flag in CLI args",
			roleTOML: plainRole,
			cliArgs:  []string{"--effort=high"},
			wantErr:  ErrReservedFlag,
		},
		{
			name: "effort flag name differs per agent kind",
			roleTOML: `name = "coder"
default_kind = "pi"
extra_args = ["--thinking", "low"]
`,
			wantErr: ErrReservedFlag,
		},
		{
			name: "reasoning flag reserved for octet CLI args",
			roleTOML: `name = "coder"
default_kind = "octet"
`,
			cliArgs: []string{"--reasoning", "low"},
			wantErr: ErrReservedFlag,
		},
		{
			name: "codex model flag in role extra_args",
			roleTOML: `name = "coder"
default_kind = "codex"
extra_args = ["--model", "gpt-5.1-codex"]
`,
			wantErr: ErrReservedFlag,
		},
		{
			name: "codex model flag in CLI args",
			roleTOML: `name = "coder"
default_kind = "codex"
`,
			cliArgs: []string{"--model", "gpt-5.1-codex"},
			wantErr: ErrReservedFlag,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := SpawnRequest{
				Role:        "coder",
				RoleSources: writeSpawnRole(t, tt.roleTOML),
				ExtraArgs:   tt.cliArgs,
				DryRun:      true,
				CWD:         "/tmp/work",
			}
			if _, err := Spawn(context.Background(), req); err == nil {
				t.Fatal("expected error, got nil")
			} else if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error %v does not wrap %v", err, tt.wantErr)
			}

			t.Setenv("HERDR_ENV", "")
			req.DryRun = false
			if _, err := Spawn(context.Background(), req); err == nil {
				t.Fatal("expected error without dry-run, got nil")
			} else if !errors.Is(err, tt.wantErr) {
				t.Fatalf("non-dry-run error %v does not wrap %v", err, tt.wantErr)
			}
		})
	}
}

func TestSpawnDryRunExtraArgsSameSideRepeats(t *testing.T) {
	t.Run("herdr native preserves model/effort -> role -> CLI order", func(t *testing.T) {
		roleTOML := `name = "coder"
default_kind = "claude"
model = "opus"
effort = "low"
extra_args = ["--add-dir", "/role-a", "--add-dir", "/role-b"]
`
		req := SpawnRequest{
			Role:        "coder",
			RoleSources: writeSpawnRole(t, roleTOML),
			Model:       "sonnet",
			Effort:      "high",
			ExtraArgs:   []string{"--plugin-dir", "/cli-a", "--plugin-dir", "/cli-b"},
			DryRun:      true,
			CWD:         "/tmp/work",
		}
		res, err := Spawn(context.Background(), req)
		if err != nil {
			t.Fatalf("Spawn dry-run failed: %v", err)
		}
		if len(res.PlannedCommands) != 2 {
			t.Fatalf("got %d planned commands, want 2: %q", len(res.PlannedCommands), res.PlannedCommands)
		}
		start := res.PlannedCommands[1]
		sep := slices.Index(start, "--")
		if sep < 0 {
			t.Fatalf("agent start command missing -- separator: %q", start)
		}
		wantArgs := []string{
			"--model", "sonnet", "--effort", "high",
			"--add-dir", "/role-a", "--add-dir", "/role-b",
			"--plugin-dir", "/cli-a", "--plugin-dir", "/cli-b",
		}
		if got := start[sep+1:]; !slices.Equal(got, wantArgs) {
			t.Fatalf("agent args = %q, want %q", got, wantArgs)
		}
	})

	t.Run("pane run preserves order in joined command", func(t *testing.T) {
		roleTOML := `name = "worker"
default_kind = "pig"
model = "claude-sonnet"
effort = "medium"
extra_args = ["--add-dir", "/role-a", "--add-dir=/role-b"]
`
		req := SpawnRequest{
			Role:        "worker",
			RoleSources: writeSpawnRole(t, roleTOML),
			Model:       "opus",
			Effort:      "low",
			ExtraArgs:   []string{"--foo", "cli-a", "--foo=cli-b"},
			DryRun:      true,
			CWD:         "/tmp/work",
		}
		res, err := Spawn(context.Background(), req)
		if err != nil {
			t.Fatalf("Spawn dry-run failed: %v", err)
		}
		if len(res.PlannedCommands) != 2 {
			t.Fatalf("got %d planned commands, want 2: %q", len(res.PlannedCommands), res.PlannedCommands)
		}
		run := res.PlannedCommands[1]
		wantHead := []string{"herdr", "pane", "run", "<pane_id>"}
		if !slices.Equal(run[:4], wantHead) || len(run) != 5 {
			t.Fatalf("pane run command = %q, want head %q plus joined command", run, wantHead)
		}
		wantCmd := `pig --model opus --thinking low --add-dir /role-a --add-dir=/role-b --foo cli-a --foo=cli-b`
		if run[4] != wantCmd {
			t.Fatalf("joined command = %q, want %q", run[4], wantCmd)
		}
	})
}

const spawnIdentityRoleTOML = `name = "coder"
default_kind = "claude"
`

// stubLiveSpawnPane stubs runCmd (pane split + agent start) and fetchSnapshot,
// recording call order so tests can assert the terminal_id anchor is captured
// before the agent launches.
func stubLiveSpawnPane(t *testing.T, paneID, terminalID string) *[]string {
	t.Helper()
	var order []string
	stubRunCmd(t, func(ctx context.Context, name string, args ...string) ([]byte, error) {
		order = append(order, name+" "+strings.Join(args, " "))
		if len(args) >= 2 && args[0] == "pane" && args[1] == "split" {
			return []byte(fmt.Sprintf(`{"result":{"pane":{"workspace_id":"w1","tab_id":"t1","pane_id":%q}}}`, paneID)), nil
		}
		return []byte(`{}`), nil
	})
	orig := fetchSnapshot
	fetchSnapshot = func(context.Context) (Snapshot, error) {
		order = append(order, "herdr api snapshot")
		return Snapshot{Panes: []Pane{{PaneID: paneID, TerminalID: terminalID, WorkspaceID: "w1", TabID: "t1"}}}, nil
	}
	t.Cleanup(func() { fetchSnapshot = orig })
	return &order
}

func spawnIdentityRequest(t *testing.T, paneState string) SpawnRequest {
	t.Helper()
	return SpawnRequest{
		Role:        "coder",
		RoleSources: writeSpawnRole(t, spawnIdentityRoleTOML),
		Purpose:     "identity test",
		CWD:         "/tmp/work",
		StateFile:   paneState,
	}
}

func TestSpawnIdentityDryRunPreview(t *testing.T) {
	stubFetchSnapshot(t, nil)
	stubRunCmd(t, func(context.Context, string, ...string) ([]byte, error) {
		t.Error("runCmd must not be called during --dry-run")
		return nil, errors.New("unexpected runCmd")
	})
	stateFile := filepath.Join(t.TempDir(), "state.json")
	req := spawnIdentityRequest(t, stateFile)
	req.DryRun = true
	req.RunID = "run-1"
	req.WorkItemID = "wi-1"
	req.Ref = "gh:org/repo#12"
	req.ParentRun = "run-0"
	req.Mode = "fleet"

	res, err := Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("Spawn dry-run failed: %v", err)
	}
	if !res.DryRun {
		t.Fatal("expected DryRun result")
	}
	if res.RunID != "run-1" || res.WorkItemID != "wi-1" || res.ParentRun != "run-0" ||
		res.Ref != "gh:org/repo#12" || res.Mode != "fleet" {
		t.Fatalf("unexpected identity fields: %+v", res)
	}
	if err := ValidateIdentifier(res.AttemptID); err != nil {
		t.Fatalf("preview attempt_id %q invalid: %v", res.AttemptID, err)
	}
	if _, err := os.Stat(stateFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run must not mutate state.json (stat err = %v)", err)
	}
}

func TestSpawnIdentityValidationBeforeSideEffects(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	var runCalls int
	stubRunCmd(t, func(context.Context, string, ...string) ([]byte, error) {
		runCalls++
		return nil, errors.New("unexpected runCmd")
	})
	stubFetchSnapshot(t, nil)
	stateFile := filepath.Join(t.TempDir(), "state.json")
	req := spawnIdentityRequest(t, stateFile)
	req.RunID = "../escape"
	req.WorkItemID = "wi-1"

	if _, err := Spawn(context.Background(), req); err == nil {
		t.Fatal("expected validation error, got nil")
	}
	if runCalls != 0 {
		t.Fatalf("runCmd called %d times despite invalid identity", runCalls)
	}
	if _, err := os.Stat(stateFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state.json must not be created on validation failure (stat err = %v)", err)
	}
}

func TestSpawnIdentityLiveCapturesTerminalID(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	paneID := "w1:p9"
	order := stubLiveSpawnPane(t, paneID, "term-42")
	stateFile := filepath.Join(t.TempDir(), "state.json")
	req := spawnIdentityRequest(t, stateFile)
	req.RunID = "run-1"
	req.WorkItemID = "wi-1"
	req.Ref = "gh:org/repo#12"
	req.ParentRun = "run-0"
	req.Mode = "swarm"
	req.Purpose = "live identity"

	res, err := Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	if res.PaneID != paneID || res.RunID != "run-1" || res.WorkItemID != "wi-1" ||
		res.ParentRun != "run-0" || res.Ref != "gh:org/repo#12" || res.Mode != "swarm" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if err := ValidateIdentifier(res.AttemptID); err != nil {
		t.Fatalf("attempt_id %q invalid: %v", res.AttemptID, err)
	}

	snapIdx, startIdx := -1, -1
	for i, c := range *order {
		if c == "herdr api snapshot" {
			snapIdx = i
		}
		if strings.HasPrefix(c, "herdr agent start ") {
			startIdx = i
		}
	}
	if snapIdx < 0 || startIdx < 0 || snapIdx > startIdx {
		t.Fatalf("terminal_id snapshot (idx %d) must precede agent start (idx %d): %q", snapIdx, startIdx, *order)
	}

	st, err := LoadState(stateFile)
	if err != nil {
		t.Fatalf("LoadState failed: %v", err)
	}
	meta := st.ByPaneID[paneID]
	want := RoleMeta{
		Role: "coder", Purpose: "live identity",
		RunID: "run-1", WorkItemID: "wi-1", AttemptID: res.AttemptID,
		ParentRun: "run-0", Ref: "gh:org/repo#12", Mode: "swarm",
		TerminalID: "term-42",
	}
	if meta != want {
		t.Fatalf("persisted meta = %+v, want %+v", meta, want)
	}
}

func TestSpawnIdentityLiveFailsClosed(t *testing.T) {
	paneID := "w1:p9"
	tests := []struct {
		name    string
		snap    *Snapshot
		snapErr error
		wantErr string
	}{
		{
			name:    "snapshot lookup error",
			snapErr: errors.New("herdr api snapshot: boom"),
			wantErr: "terminal_id",
		},
		{
			name:    "pane missing from snapshot",
			snap:    &Snapshot{Panes: []Pane{{PaneID: "w1:other", TerminalID: "term-x"}}},
			wantErr: "not found",
		},
		{
			name:    "empty terminal_id",
			snap:    &Snapshot{Panes: []Pane{{PaneID: paneID, TerminalID: ""}}},
			wantErr: "empty terminal_id",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HERDR_ENV", "1")
			var order []string
			stubRunCmd(t, func(ctx context.Context, name string, args ...string) ([]byte, error) {
				order = append(order, name+" "+strings.Join(args, " "))
				if len(args) >= 2 && args[0] == "pane" && args[1] == "split" {
					return []byte(fmt.Sprintf(`{"result":{"pane":{"workspace_id":"w1","tab_id":"t1","pane_id":%q}}}`, paneID)), nil
				}
				return []byte(`{}`), nil
			})
			orig := fetchSnapshot
			fetchSnapshot = func(context.Context) (Snapshot, error) {
				if tt.snapErr != nil {
					return Snapshot{}, tt.snapErr
				}
				return *tt.snap, nil
			}
			t.Cleanup(func() { fetchSnapshot = orig })

			stateFile := filepath.Join(t.TempDir(), "state.json")
			req := spawnIdentityRequest(t, stateFile)
			req.RunID = "run-1"
			if _, err := Spawn(context.Background(), req); err == nil {
				t.Fatal("expected fail-closed error, got nil")
			} else if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error %q does not contain %q", err, tt.wantErr)
			}
			for _, c := range order {
				if strings.HasPrefix(c, "herdr agent ") {
					t.Fatalf("agent must not launch on anchor failure, calls: %q", order)
				}
			}
			if _, err := os.Stat(stateFile); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("state.json must not be written on anchor failure (stat err = %v)", err)
			}
		})
	}
}

func TestSpawnIdentityNonRunSpawnClearsStale(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	paneID := "w1:p9"
	stubFetchSnapshot(t, nil) // non-run spawn must not fetch a snapshot
	stateFile := filepath.Join(t.TempDir(), "state.json")
	st := State{}
	SetRoleMeta(&st, paneID, RoleMeta{
		Role: "old", Purpose: "stale",
		RunID: "run-old", WorkItemID: "wi-old", AttemptID: "att-old",
		ParentRun: "run-older", Ref: "ref-old", Mode: "fleet",
		TerminalID: "term-old",
	})
	if err := SaveState(stateFile, st); err != nil {
		t.Fatal(err)
	}

	var order []string
	stubRunCmd(t, func(ctx context.Context, name string, args ...string) ([]byte, error) {
		order = append(order, name+" "+strings.Join(args, " "))
		if len(args) >= 2 && args[0] == "pane" && args[1] == "split" {
			return []byte(fmt.Sprintf(`{"result":{"pane":{"workspace_id":"w1","tab_id":"t1","pane_id":%q}}}`, paneID)), nil
		}
		return []byte(`{}`), nil
	})

	req := spawnIdentityRequest(t, stateFile)
	res, err := Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	if res.RunID != "" || res.WorkItemID != "" || res.AttemptID != "" ||
		res.ParentRun != "" || res.Ref != "" || res.Mode != "" {
		t.Fatalf("non-run spawn must not emit identity: %+v", res)
	}
	loaded, err := LoadState(stateFile)
	if err != nil {
		t.Fatalf("LoadState failed: %v", err)
	}
	meta := loaded.ByPaneID[paneID]
	if meta != (RoleMeta{Role: "coder", Purpose: "identity test"}) {
		t.Fatalf("stale identity must be cleared, got %+v", meta)
	}
}
