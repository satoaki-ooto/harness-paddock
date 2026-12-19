package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"paddock/internal/paddock"
)

func writeSpawnRoleDir(t *testing.T, toml string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "role.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runSpawnCapture(t *testing.T, prog string, args []string) (int, string, string) {
	t.Helper()
	return runSpawnEnv(t, prog, args, map[string]string{"HERDR_ENV": ""})
}

func runSpawnEnv(t *testing.T, prog string, args []string, env map[string]string) (int, string, string) {
	t.Helper()
	for k, v := range env {
		t.Setenv(k, v)
	}
	var stdout, stderr bytes.Buffer
	code := runSpawn(prog, args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func plannedCommandLines(t *testing.T, stdout string) []string {
	t.Helper()
	var lines []string
	for _, line := range strings.Split(stdout, "\n") {
		if cmd, ok := strings.CutPrefix(line, "  $ "); ok {
			lines = append(lines, cmd)
		}
	}
	return lines
}

func TestSpawnDryRunTextHerdrNative(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "coder"
default_kind = "claude"
model = "opus"
effort = "low"
extra_args = ["--allowed-tools", "Bash(git *)", "path with 'quote'"]
`)
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--role", "coder", "--roles-dir", dir, "--dry-run",
		"--", "--cli-flag", "cli value",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	if !strings.HasPrefix(stdout, "dry-run: role=coder kind=claude launcher=herdr-agent\n") {
		t.Fatalf("unexpected dry-run header:\n%s", stdout)
	}
	lines := plannedCommandLines(t, stdout)
	if len(lines) != 2 {
		t.Fatalf("got %d planned command lines, want 2:\n%s", len(lines), stdout)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	wantSplit := paddock.ShellJoin([]string{"herdr", "pane", "split", "--current", "--direction", "right", "--cwd", cwd, "--no-focus"})
	if lines[0] != wantSplit {
		t.Fatalf("pane split line = %q, want %q", lines[0], wantSplit)
	}
	wantStart := `herdr agent start coder-pane --kind claude --pane '<pane_id>' -- --model opus --effort low --allowed-tools 'Bash(git *)' 'path with '\''quote'\''' --cli-flag 'cli value'`
	if lines[1] != wantStart {
		t.Fatalf("agent start line = %q, want %q", lines[1], wantStart)
	}
}

func TestSpawnDryRunTextCodex(t *testing.T) {
	tests := []struct {
		name     string
		roleTOML string
		args     []string
	}{
		{
			name:     "CLI kind and model",
			roleTOML: "name = \"coder\"\n",
			args:     []string{"--kind", "codex", "--model", "gpt-5.1-codex", "--dry-run"},
		},
		{
			name: "role default kind and model",
			roleTOML: `name = "coder"
default_kind = "codex"
model = "gpt-5.1-codex"
`,
			args: []string{"--dry-run"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeSpawnRoleDir(t, tt.roleTOML)
			args := append([]string{"--role", "coder", "--roles-dir", dir}, tt.args...)
			code, stdout, stderr := runSpawnCapture(t, "pdk", args)
			if code != 0 {
				t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
			}
			if !strings.HasPrefix(stdout, "dry-run: role=coder kind=codex launcher=herdr-agent\n") {
				t.Fatalf("unexpected dry-run header:\n%s", stdout)
			}
			lines := plannedCommandLines(t, stdout)
			if len(lines) != 2 {
				t.Fatalf("got %d planned command lines, want 2:\n%s", len(lines), stdout)
			}
			wantStart := `herdr agent start coder-pane --kind codex --pane '<pane_id>' -- --model gpt-5.1-codex`
			if lines[1] != wantStart {
				t.Fatalf("agent start line = %q, want %q", lines[1], wantStart)
			}
		})
	}
}

func TestSpawnDryRunTextWithBranchCreate(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "coder"
default_kind = "claude"
`)
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--role", "coder", "--roles-dir", dir,
		"--branch", "feat/x", "--create", "--dry-run",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	want := []string{
		"wt switch --create feat/x --no-cd --format=json",
		"herdr worktree open --path '<wt_path>' --label feat/x --no-focus --json",
		"herdr agent start coder-pane --kind claude --pane '<pane_id>'",
	}
	if lines := plannedCommandLines(t, stdout); !slices.Equal(lines, want) {
		t.Fatalf("planned commands = %q, want %q", lines, want)
	}
}

func TestSpawnDryRunTextPaneWrapped(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "worker"
default_kind = "pig"
model = "claude-sonnet"
effort = "medium"
extra_args = ["--add-dir", "/tmp/my dir", "--tools", "Bash(git *)"]
`)
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--role", "worker", "--roles-dir", dir, "--dry-run",
		"--", "--cli-opt", "two words",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	if !strings.HasPrefix(stdout, "dry-run: role=worker kind=pig launcher=herdr-pane-run\n") {
		t.Fatalf("unexpected dry-run header:\n%s", stdout)
	}
	lines := plannedCommandLines(t, stdout)
	if len(lines) != 2 {
		t.Fatalf("got %d planned command lines, want 2:\n%s", len(lines), stdout)
	}
	inner := `pig --model claude-sonnet --thinking medium --add-dir '/tmp/my dir' --tools 'Bash(git *)' --cli-opt 'two words'`
	wantRun := paddock.ShellJoin([]string{"herdr", "pane", "run", "<pane_id>", inner})
	if lines[1] != wantRun {
		t.Fatalf("pane run line = %q, want %q", lines[1], wantRun)
	}
}

func TestSpawnDryRunTextEscapesControlChars(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "coder"
default_kind = "claude"
extra_args = ["--x", "a\u001b]0;pwn\u0007"]
instructions = """
Line one.
Line two.
"""
`)
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--role", "coder", "--roles-dir", dir, "--dry-run", "--task", "do work",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	lines := plannedCommandLines(t, stdout)
	if len(lines) != 3 {
		t.Fatalf("got %d planned command lines, want 3:\n%s", len(lines), stdout)
	}
	if strings.Count(stdout, "\n") != 4 {
		t.Fatalf("expected 4 output lines (header + 3 commands), prompt newlines must be escaped:\n%q", stdout)
	}
	for _, raw := range []string{"\x1b", "\x07", "\r"} {
		if strings.Contains(stdout, raw) {
			t.Fatalf("stdout contains raw %q:\n%q", raw, stdout)
		}
	}
	wantStart := `herdr agent start coder-pane --kind claude --pane '<pane_id>' -- --x 'a\x1b]0;pwn\a'`
	if lines[1] != wantStart {
		t.Fatalf("agent start line = %q, want %q", lines[1], wantStart)
	}
	wantPrompt := `herdr agent prompt coder-pane 'Line one.\nLine two.\n\n---\n\ndo work'`
	if lines[2] != wantPrompt {
		t.Fatalf("agent prompt line = %q, want %q", lines[2], wantPrompt)
	}

	code, stdout, stderr = runSpawnCapture(t, "pdk", []string{
		"--role", "coder", "--roles-dir", dir, "--dry-run", "--json", "--task", "do work",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	var res paddock.SpawnResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("stdout is not a SpawnResult JSON: %v\n%s", err, stdout)
	}
	wantStartCmd := []string{"herdr", "agent", "start", "coder-pane", "--kind", "claude", "--pane", "<pane_id>", "--", "--x", "a\x1b]0;pwn\x07"}
	if len(res.PlannedCommands) != 3 || !slices.Equal(res.PlannedCommands[1], wantStartCmd) {
		t.Fatalf("planned_commands[1] = %q, want %q", res.PlannedCommands, wantStartCmd)
	}
	wantPromptArg := "Line one.\nLine two.\n\n---\n\ndo work"
	if got := res.PlannedCommands[2][4]; got != wantPromptArg {
		t.Fatalf("planned_commands[2][4] = %q, want %q", got, wantPromptArg)
	}
}

func TestSpawnDryRunJSON(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "coder"
default_kind = "claude"
model = "opus"
extra_args = ["--flag", "a b"]
`)
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--role", "coder", "--roles-dir", dir, "--dry-run", "--json",
		"--", "--cli", "x",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	var res paddock.SpawnResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("stdout is not a SpawnResult JSON: %v\n%s", err, stdout)
	}
	if !res.DryRun {
		t.Fatal("expected dry_run = true")
	}
	if res.Role != "coder" || res.Kind != "claude" || res.Model != "opus" || res.Launcher != "herdr-agent" {
		t.Fatalf("unexpected result fields: %+v", res)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	wantCmds := [][]string{
		{"herdr", "pane", "split", "--current", "--direction", "right", "--cwd", cwd, "--no-focus"},
		{"herdr", "agent", "start", "coder-pane", "--kind", "claude", "--pane", "<pane_id>", "--",
			"--model", "opus", "--flag", "a b", "--cli", "x"},
	}
	if len(res.PlannedCommands) != len(wantCmds) {
		t.Fatalf("got %d planned commands, want %d: %q", len(res.PlannedCommands), len(wantCmds), res.PlannedCommands)
	}
	for i := range wantCmds {
		if !slices.Equal(res.PlannedCommands[i], wantCmds[i]) {
			t.Fatalf("planned_commands[%d] = %q, want %q", i, res.PlannedCommands[i], wantCmds[i])
		}
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["extra_args"]; ok {
		t.Fatalf("SpawnResult JSON must not contain top-level extra_args:\n%s", stdout)
	}
}

func TestSpawnCLIErrors(t *testing.T) {
	pinnedRole := `name = "coder"
default_kind = "claude"
`
	tests := []struct {
		name       string
		roleTOML   string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{
			name:       "kind mismatch against pinned default_kind",
			roleTOML:   pinnedRole,
			args:       []string{"--kind", "agy", "--dry-run"},
			wantCode:   1,
			wantStderr: "kind override not allowed",
		},
		{
			name:       "matching kind against pinned default_kind",
			roleTOML:   pinnedRole,
			args:       []string{"--kind", "claude", "--dry-run"},
			wantCode:   0,
			wantStdout: "kind=claude",
		},
		{
			name:       "reserved flag in CLI args",
			roleTOML:   pinnedRole,
			args:       []string{"--dry-run", "--", "--model", "sonnet"},
			wantCode:   1,
			wantStderr: "reserved flag",
		},
		{
			name: "cross-boundary duplicate flag",
			roleTOML: `name = "coder"
default_kind = "claude"
extra_args = ["--add-dir", "/role"]
`,
			args:       []string{"--dry-run", "--", "--add-dir", "/cli"},
			wantCode:   1,
			wantStderr: "duplicate flag",
		},
		{
			name:       "codex rejects CLI effort",
			roleTOML:   "name = \"coder\"\n",
			args:       []string{"--kind", "codex", "--effort", "high", "--dry-run"},
			wantCode:   1,
			wantStderr: `agent "codex" does not support --effort via CLI flag`,
		},
		{
			name: "codex rejects effort from role",
			roleTOML: `name = "coder"
default_kind = "codex"
effort = "high"
`,
			args:       []string{"--dry-run"},
			wantCode:   1,
			wantStderr: `agent "codex" does not support --effort via CLI flag`,
		},
		{
			name: "codex rejects reserved model in CLI args",
			roleTOML: `name = "coder"
default_kind = "codex"
`,
			args:       []string{"--dry-run", "--", "--model", "gpt-5.1-codex"},
			wantCode:   1,
			wantStderr: "reserved flag",
		},
		{
			name: "codex rejects model in role extra_args",
			roleTOML: `name = "coder"
default_kind = "codex"
extra_args = ["--model", "gpt-5.1-codex"]
`,
			args:       []string{"--dry-run"},
			wantCode:   1,
			wantStderr: "reserved flag",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeSpawnRoleDir(t, tt.roleTOML)
			args := append([]string{"--role", "coder", "--roles-dir", dir}, tt.args...)
			code, stdout, stderr := runSpawnCapture(t, "pdk", args)
			if code != tt.wantCode {
				t.Fatalf("runSpawn exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, tt.wantCode, stdout, stderr)
			}
			if tt.wantStdout != "" && !strings.Contains(stdout, tt.wantStdout) {
				t.Fatalf("stdout %q does not contain %q", stdout, tt.wantStdout)
			}
			if tt.wantStderr != "" && !strings.Contains(stderr, tt.wantStderr) {
				t.Fatalf("stderr %q does not contain %q", stderr, tt.wantStderr)
			}
		})
	}
}

func TestSpawnHelpTextKindFlag(t *testing.T) {
	code, _, stderr := runSpawnCapture(t, "pdk", []string{"-h"})
	if code != 2 {
		t.Fatalf("runSpawn exit code = %d, want 2\nstderr:\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "-kind") {
		t.Fatalf("help output missing -kind flag:\n%s", stderr)
	}
	if !strings.Contains(stderr, "cannot override a pinned default_kind") {
		t.Fatalf("help output missing updated --kind description:\n%s", stderr)
	}
	if !strings.Contains(stderr, "supported: claude, agy, codex, devin, droid, pi, pig, octet") {
		t.Fatalf("help output does not list codex among supported kinds:\n%s", stderr)
	}
	if strings.Contains(stderr, "agent kind override") {
		t.Fatalf("help output still claims unconditional --kind override:\n%s", stderr)
	}
}

func TestSpawnDryRunPlacementModes(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "coder"
default_kind = "claude"
`)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	agentStart := []string{"herdr", "agent", "start", "coder-pane", "--kind", "claude", "--pane", "<pane_id>"}
	splitCurrent := func(direction string) []string {
		return []string{"herdr", "pane", "split", "--current", "--direction", direction, "--cwd", cwd, "--no-focus"}
	}
	splitTab := func(direction string) []string {
		return []string{"herdr", "pane", "split", "--pane", "<tab_pane_id>", "--direction", direction, "--cwd", cwd, "--no-focus"}
	}
	tabCreate := func(extra ...string) []string {
		cmd := []string{"herdr", "tab", "create", "--workspace", "<workspace_id>", "--cwd", cwd}
		cmd = append(cmd, extra...)
		return append(cmd, "--no-focus")
	}
	tests := []struct {
		name string
		args []string
		want [][]string
	}{
		{"current-pane defaults to right", nil, [][]string{splitCurrent("right"), agentStart}},
		{"current-pane explicit pane and right", []string{"--target", "pane", "--direction", "right"}, [][]string{splitCurrent("right"), agentStart}},
		{"current-pane down", []string{"--direction", "down"}, [][]string{splitCurrent("down"), agentStart}},
		{"explicit pane target down", []string{"--target", "pane", "--direction", "down"}, [][]string{splitCurrent("down"), agentStart}},
		{"new tab without label", []string{"--target", "tab"}, [][]string{tabCreate(), agentStart}},
		{"new tab with label", []string{"--target", "tab", "--tab-label", "reviewers"}, [][]string{tabCreate("--label", "reviewers"), agentStart}},
		{"new tab label with spaces", []string{"--target", "tab", "--tab-label", "my label"}, [][]string{tabCreate("--label", "my label"), agentStart}},
		{"existing tab right", []string{"--tab", "t-42"}, [][]string{splitTab("right"), agentStart}},
		{"existing tab down", []string{"--tab", "t-42", "--direction", "down"}, [][]string{splitTab("down"), agentStart}},
		{"existing tab with explicit pane target", []string{"--target", "pane", "--tab", "t-42"}, [][]string{splitTab("right"), agentStart}},
		{"branch worktree", []string{"--branch", "feat/x"}, [][]string{
			{"wt", "switch", "feat/x", "--no-cd", "--format=json"},
			{"herdr", "worktree", "open", "--path", "<wt_path>", "--label", "feat/x", "--no-focus", "--json"},
			agentStart,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			argsFor := func(extra ...string) []string {
				args := []string{"--role", "coder", "--roles-dir", dir, "--dry-run"}
				args = append(args, tt.args...)
				return append(args, extra...)
			}

			code, stdout, stderr := runSpawnCapture(t, "pdk", argsFor())
			if code != 0 {
				t.Fatalf("text runSpawn exit code = %d, stderr:\n%s", code, stderr)
			}
			var wantLines []string
			for _, cmd := range tt.want {
				wantLines = append(wantLines, paddock.ShellJoin(cmd))
			}
			if lines := plannedCommandLines(t, stdout); !slices.Equal(lines, wantLines) {
				t.Fatalf("text planned commands = %q, want %q\nstdout:\n%s", lines, wantLines, stdout)
			}

			code, stdout, stderr = runSpawnCapture(t, "pdk", argsFor("--json"))
			if code != 0 {
				t.Fatalf("json runSpawn exit code = %d, stderr:\n%s", code, stderr)
			}
			var res paddock.SpawnResult
			if err := json.Unmarshal([]byte(stdout), &res); err != nil {
				t.Fatalf("stdout is not a SpawnResult JSON: %v\n%s", err, stdout)
			}
			if !res.DryRun {
				t.Fatal("expected dry_run = true")
			}
			if len(res.PlannedCommands) != len(tt.want) {
				t.Fatalf("got %d planned commands, want %d: %q", len(res.PlannedCommands), len(tt.want), res.PlannedCommands)
			}
			for i, want := range tt.want {
				if !slices.Equal(res.PlannedCommands[i], want) {
					t.Fatalf("planned_commands[%d] = %q, want %q", i, res.PlannedCommands[i], want)
				}
			}
			if res.TabID != "" || res.TabLabel != "" {
				t.Fatalf("dry-run result must keep tab fields empty: %+v", res)
			}
			var raw map[string]any
			if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
				t.Fatal(err)
			}
			if _, ok := raw["tab_id"]; ok {
				t.Fatalf("dry-run JSON must omit empty tab_id:\n%s", stdout)
			}
			if _, ok := raw["tab_label"]; ok {
				t.Fatalf("dry-run JSON must omit empty tab_label:\n%s", stdout)
			}
		})
	}
}

func TestSpawnPlacementFlagErrors(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "coder"
default_kind = "claude"
`)
	tests := []struct {
		name       string
		args       []string
		wantStderr []string
	}{
		{"branch with explicit pane target", []string{"--branch", "feat/x", "--target", "pane"}, []string{"--branch cannot be combined with --target"}},
		{"branch with tab target", []string{"--branch", "feat/x", "--target", "tab"}, []string{"--branch cannot be combined with --target"}},
		{"branch with explicit right direction", []string{"--branch", "feat/x", "--direction", "right"}, []string{"--branch cannot be combined with --direction"}},
		{"branch with down direction", []string{"--branch", "feat/x", "--direction", "down"}, []string{"--branch cannot be combined with --direction"}},
		{"branch with tab", []string{"--branch", "feat/x", "--tab", "t-1"}, []string{"--branch cannot be combined with --tab"}},
		{"branch with tab label", []string{"--branch", "feat/x", "--target", "tab", "--tab-label", "l"}, []string{"--branch cannot be combined with"}},
		{"branch with tab label only", []string{"--branch", "feat/x", "--tab-label", "l"}, []string{"--branch cannot be combined with --tab-label"}},
		{"target tab with explicit right", []string{"--target", "tab", "--direction", "right"}, []string{"--target tab cannot be combined with --direction"}},
		{"target tab with down", []string{"--target", "tab", "--direction", "down"}, []string{"--target tab cannot be combined with --direction"}},
		{"target tab with tab", []string{"--target", "tab", "--tab", "t-1"}, []string{"--target tab cannot be combined with --tab"}},
		{"tab label without target", []string{"--tab-label", "l"}, []string{"--tab-label requires --target tab"}},
		{"tab label with explicit pane", []string{"--target", "pane", "--tab-label", "l"}, []string{"--tab-label requires --target tab"}},
		{"tab label with existing tab", []string{"--tab", "t-1", "--tab-label", "l"}, []string{"--tab-label requires --target tab"}},
		{"unknown target", []string{"--target", "bogus"}, []string{"--target must be"}},
		{"unknown direction", []string{"--direction", "sideways"}, []string{"--direction must be"}},
		{"empty target", []string{"--target", ""}, []string{"--target must be"}},
		{"empty direction", []string{"--direction", ""}, []string{"--direction must be"}},
		{"empty tab", []string{"--tab", ""}, []string{"--tab must not be empty"}},
		{"whitespace tab", []string{"--tab", "  \t "}, []string{"--tab must not be empty"}},
		{"empty tab label", []string{"--target", "tab", "--tab-label", ""}, []string{"--tab-label must not be empty"}},
		{"whitespace tab label", []string{"--target", "tab", "--tab-label", "   "}, []string{"--tab-label must not be empty"}},
		{"empty tab label without target", []string{"--tab-label", ""}, []string{"--tab-label must not be empty"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"--role", "coder", "--roles-dir", dir, "--dry-run"}, tt.args...)
			code, stdout, stderr := runSpawnCapture(t, "pdk", args)
			if code != 1 {
				t.Fatalf("runSpawn exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout, got:\n%s", stdout)
			}
			for _, want := range tt.wantStderr {
				if !strings.Contains(stderr, want) {
					t.Fatalf("stderr %q does not contain %q", stderr, want)
				}
			}
		})
	}
}

func TestWriteSpawnResultLiveText(t *testing.T) {
	base := paddock.SpawnResult{
		Role: "coder", Kind: "claude", Launcher: "herdr-agent",
		WorkspaceID: "w1", TabID: "t1", PaneID: "p1", AgentName: "coder-p1",
	}
	tests := []struct {
		name   string
		mutate func(*paddock.SpawnResult)
		want   string
	}{
		{
			name: "includes tab id without label",
			want: "spawned role=coder kind=claude launcher=herdr-agent workspace=w1 tab=t1 pane=p1 agent=coder-p1\n",
		},
		{
			name:   "appends tab label",
			mutate: func(r *paddock.SpawnResult) { r.TabLabel = "reviewers" },
			want:   "spawned role=coder kind=claude launcher=herdr-agent workspace=w1 tab=t1 pane=p1 agent=coder-p1 tab_label=reviewers\n",
		},
		{
			name: "empty ids render as dashes",
			mutate: func(r *paddock.SpawnResult) {
				*r = paddock.SpawnResult{Role: "coder", Kind: "claude", Launcher: "herdr-agent"}
			},
			want: "spawned role=coder kind=claude launcher=herdr-agent workspace=- tab=- pane=- agent=-\n",
		},
		{
			name:   "tab label with spaces stays inline",
			mutate: func(r *paddock.SpawnResult) { r.TabLabel = "my label" },
			want:   "spawned role=coder kind=claude launcher=herdr-agent workspace=w1 tab=t1 pane=p1 agent=coder-p1 tab_label=my label\n",
		},
		{
			name:   "tab label control chars are escaped",
			mutate: func(r *paddock.SpawnResult) { r.TabLabel = "a\x1b]0;pwn\x07" },
			want:   "spawned role=coder kind=claude launcher=herdr-agent workspace=w1 tab=t1 pane=p1 agent=coder-p1 tab_label=a\\x1b]0;pwn\\a\n",
		},
		{
			name:   "role and kind control chars are escaped",
			mutate: func(r *paddock.SpawnResult) { r.Role = "ev\x1bil"; r.Kind = "cl\u009bude" },
			want:   "spawned role=ev\\x1bil kind=cl\\u009bude launcher=herdr-agent workspace=w1 tab=t1 pane=p1 agent=coder-p1\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := base
			if tt.mutate != nil {
				tt.mutate(&res)
			}
			var buf bytes.Buffer
			if err := writeSpawnResult(&buf, res, false); err != nil {
				t.Fatalf("writeSpawnResult failed: %v", err)
			}
			if buf.String() != tt.want {
				t.Fatalf("output = %q, want %q", buf.String(), tt.want)
			}
		})
	}
}

func TestWriteSpawnResultJSONTabFields(t *testing.T) {
	res := paddock.SpawnResult{
		WorkspaceID: "w1", TabID: "t-1", TabLabel: "rev\tiew\x1b",
		PaneID: "p1", AgentName: "coder-p1", Kind: "cl\u009bude", Role: "ev\x1bil", Launcher: "herdr-agent",
	}
	var buf bytes.Buffer
	if err := writeSpawnResult(&buf, res, true); err != nil {
		t.Fatalf("writeSpawnResult JSON failed: %v", err)
	}
	var decoded paddock.SpawnResult
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("output is not a SpawnResult JSON: %v\n%s", err, buf.String())
	}
	if decoded.TabID != "t-1" || decoded.TabLabel != "rev\tiew\x1b" {
		t.Fatalf("JSON must carry raw tab_id/tab_label, got %+v", decoded)
	}
	if decoded.Role != "ev\x1bil" || decoded.Kind != "cl\u009bude" {
		t.Fatalf("JSON must carry raw role/kind, got %+v", decoded)
	}
	if !strings.Contains(buf.String(), `"tab_id": "t-1"`) || !strings.Contains(buf.String(), `"tab_label"`) {
		t.Fatalf("JSON output missing tab fields:\n%s", buf.String())
	}

	res.TabLabel = ""
	buf.Reset()
	if err := writeSpawnResult(&buf, res, true); err != nil {
		t.Fatalf("writeSpawnResult JSON failed: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(buf.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["tab_label"]; ok {
		t.Fatalf("tab_label must be omitted when empty:\n%s", buf.String())
	}
	if raw["tab_id"] != "t-1" {
		t.Fatalf("tab_id must be present when set:\n%s", buf.String())
	}
}

// writeFakeHerdr installs a stub `herdr` executable that only answers
// `api snapshot` with a fixed snapshot; every other invocation fails so live
// spawn tests can never touch a real Herdr session. Invocations are appended
// to <dir>/herdr.log so tests can prove the stub was (or was not) called.
func writeFakeHerdr(t *testing.T) string {
	t.Helper()
	return writeFakeHerdrSnapshot(t, `{"result":{"snapshot":{"workspaces":[{"workspace_id":"ws-test-caller","label":"test","active_tab_id":"ws-test-caller:t1"}],"tabs":[{"tab_id":"ws-test-caller:t1","workspace_id":"ws-test-caller","label":"main"}],"panes":[{"pane_id":"ws-test-caller:p1","tab_id":"ws-test-caller:t1","workspace_id":"ws-test-caller"}],"agents":[]}}}`)
}

// writeFakeHerdrSnapshot is writeFakeHerdr with a caller-supplied snapshot
// payload (embedded in a single-quoted shell string; must not contain ').
func writeFakeHerdrSnapshot(t *testing.T, snapshotJSON string) string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "herdr.log")
	script := fmt.Sprintf(`#!/bin/sh
echo "herdr $*" >> '%s'
if [ "$1" = "api" ] && [ "$2" = "snapshot" ]; then
	printf '%%s\n' '%s'
	exit 0
fi
echo "fake herdr: unexpected invocation: $*" >&2
exit 1
`, logPath, snapshotJSON)
	path := filepath.Join(dir, "herdr")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func fakeHerdrLog(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "herdr.log"))
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatal(err)
	}
	return string(data)
}

func TestSpawnCallerWorkspaceIDEnv(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "coder"
default_kind = "claude"
`)
	fakeBin := writeFakeHerdr(t)
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	stateFile := filepath.Join(t.TempDir(), "state.json")

	t.Run("missing workspace id fails fast", func(t *testing.T) {
		for _, placementArgs := range [][]string{
			{"--target", "tab"},
			{"--tab", "t-1"},
		} {
			args := append([]string{"--role", "coder", "--roles-dir", dir, "--state-file", stateFile}, placementArgs...)
			code, stdout, stderr := runSpawnEnv(t, "pdk", args, map[string]string{
				"HERDR_ENV":          "1",
				"HERDR_WORKSPACE_ID": "",
			})
			if code != 1 {
				t.Fatalf("args %v: exit code = %d, want 1\nstderr:\n%s", placementArgs, code, stderr)
			}
			if stdout != "" {
				t.Fatalf("args %v: expected empty stdout, got:\n%s", placementArgs, stdout)
			}
			if !strings.Contains(stderr, "HERDR_WORKSPACE_ID") {
				t.Fatalf("args %v: stderr %q must mention HERDR_WORKSPACE_ID", placementArgs, stderr)
			}
		}
		if log := fakeHerdrLog(t, fakeBin); log != "" {
			t.Fatalf("fail-fast must happen before any herdr call, got log:\n%s", log)
		}
	})

	t.Run("whitespace-only workspace id fails fast", func(t *testing.T) {
		for _, placementArgs := range [][]string{
			{"--target", "tab"},
			{"--tab", "t-1"},
		} {
			args := append([]string{"--role", "coder", "--roles-dir", dir, "--state-file", stateFile}, placementArgs...)
			code, stdout, stderr := runSpawnEnv(t, "pdk", args, map[string]string{
				"HERDR_ENV":          "1",
				"HERDR_WORKSPACE_ID": "   ",
			})
			if code != 1 {
				t.Fatalf("args %v: exit code = %d, want 1\nstderr:\n%s", placementArgs, code, stderr)
			}
			if stdout != "" {
				t.Fatalf("args %v: expected empty stdout, got:\n%s", placementArgs, stdout)
			}
			if !strings.Contains(stderr, "HERDR_WORKSPACE_ID") {
				t.Fatalf("args %v: stderr %q must mention HERDR_WORKSPACE_ID", placementArgs, stderr)
			}
		}
		if log := fakeHerdrLog(t, fakeBin); log != "" {
			t.Fatalf("fail-fast must happen before any herdr call, got log:\n%s", log)
		}
	})

	t.Run("workspace id reaches tab resolver", func(t *testing.T) {
		const wsSentinel = "ws-test-caller"
		const tabSentinel = "nonexistent-tab"
		args := []string{"--role", "coder", "--roles-dir", dir, "--state-file", stateFile, "--tab", tabSentinel}
		code, stdout, stderr := runSpawnEnv(t, "pdk", args, map[string]string{
			"HERDR_ENV":          "1",
			"HERDR_WORKSPACE_ID": wsSentinel,
		})
		if code != 1 {
			t.Fatalf("exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
		if stdout != "" {
			t.Fatalf("expected empty stdout, got:\n%s", stdout)
		}
		for _, want := range []string{wsSentinel, tabSentinel, "no tab matching"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr %q does not contain %q", stderr, want)
			}
		}
		if log := fakeHerdrLog(t, fakeBin); !strings.Contains(log, "herdr api snapshot") {
			t.Fatalf("expected stub herdr api snapshot call, got log:\n%s", log)
		}
	})
}

func TestSpawnNonNativeTaskFailsBeforeSideEffects(t *testing.T) {
	tests := []struct {
		name   string
		kind   string
		dryRun bool
	}{
		{name: "pig dry-run", kind: "pig", dryRun: true},
		{name: "pig live", kind: "pig", dryRun: false},
		{name: "octet dry-run", kind: "octet", dryRun: true},
		{name: "octet live", kind: "octet", dryRun: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeSpawnRoleDir(t, fmt.Sprintf("name = \"worker\"\ndefault_kind = %q\n", tt.kind))
			fakeBin := writeFakeHerdr(t)
			t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
			stateFile := filepath.Join(t.TempDir(), "state.json")
			if err := os.WriteFile(stateFile, []byte("{}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(stateFile)
			if err != nil {
				t.Fatal(err)
			}

			args := []string{
				"--role", "worker", "--roles-dir", dir,
				"--state-file", stateFile,
				"--target", "tab",
				"--task", "do work",
			}
			if tt.dryRun {
				args = append(args, "--dry-run")
			}
			code, stdout, stderr := runSpawnEnv(t, "pdk", args, map[string]string{
				"HERDR_ENV":          "1",
				"HERDR_WORKSPACE_ID": "ws-test-caller",
			})
			if code != 1 {
				t.Fatalf("exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout, got:\n%s", stdout)
			}
			wantStderr := fmt.Sprintf("pdk spawn: --task auto-prompt is only supported for Herdr-native agents (not %q); use pane directly or pass prompt via --\n", tt.kind)
			if stderr != wantStderr {
				t.Fatalf("stderr = %q, want %q", stderr, wantStderr)
			}
			if log := fakeHerdrLog(t, fakeBin); log != "" {
				t.Fatalf("fail-fast must happen before any herdr call, got log:\n%s", log)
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

func TestSpawnHelpTextPlacementFlags(t *testing.T) {
	code, _, stderr := runSpawnCapture(t, "pdk", []string{"-h"})
	if code != 2 {
		t.Fatalf("runSpawn exit code = %d, want 2\nstderr:\n%s", code, stderr)
	}
	for _, want := range []string{
		"-target", "placement target: pane (split current pane) or tab (create new tab)",
		"-tab string", "existing tab ID or exact label in current workspace to split",
		"-tab-label", "display label for new tab (requires --target tab)",
		"-direction", "split direction: right or down",
		`(default "pane")`, `(default "right")`,
		"cannot be combined with --target, --tab, --tab-label, or --direction",
	} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("help output missing %q:\n%s", want, stderr)
		}
	}
}

func TestSpawnIdentityCLIDryRunJSON(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "inspector"
default_kind = "claude"
`)
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--role", "inspector", "--roles-dir", dir, "--dry-run", "--json",
		"--run", "run-1", "--wi", "wi-1", "--ref", "gh:org/repo#12",
		"--parent-run", "run-0", "--mode", "fleet",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	var res paddock.SpawnResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("stdout is not a SpawnResult JSON: %v\n%s", err, stdout)
	}
	if !res.DryRun {
		t.Fatal("expected dry_run = true")
	}
	if res.RunID != "run-1" || res.WorkItemID != "wi-1" || res.ParentRun != "run-0" ||
		res.Ref != "gh:org/repo#12" || res.Mode != "fleet" {
		t.Fatalf("unexpected identity fields: %+v", res)
	}
	if res.AttemptID == "" {
		t.Fatal("expected preview attempt_id")
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"run_id", "wi_id", "attempt_id", "parent_run", "ref", "mode"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("JSON output missing %q:\n%s", key, stdout)
		}
	}
	if _, ok := raw["terminal_id"]; ok {
		t.Fatalf("dry-run JSON must not record terminal_id anchor:\n%s", stdout)
	}
}

func TestSpawnIdentityCLITextMarksDryRun(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "inspector"
default_kind = "claude"
`)
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--role", "inspector", "--roles-dir", dir, "--dry-run",
		"--run", "run-1", "--wi", "wi-1", "--mode", "swarm",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "[dry-run] run=run-1 wi=wi-1 attempt=att-") {
		t.Fatalf("text output missing [dry-run] identity preview:\n%s", stdout)
	}
	if !strings.Contains(stdout, " mode=swarm") {
		t.Fatalf("text output missing mode=swarm:\n%s", stdout)
	}
	if strings.Count(stdout, "\n") < 3 {
		t.Fatalf("expected header + identity + commands:\n%s", stdout)
	}
}

func TestSpawnIdentityCLIValidationErrors(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "inspector"
default_kind = "claude"
`)
	tests := []struct {
		name       string
		args       []string
		wantStderr string
	}{
		{"run path traversal", []string{"--run", "../escape", "--dry-run"}, "invalid identifier"},
		{"run uppercase", []string{"--run", "Run-1", "--dry-run"}, "invalid identifier"},
		{"wi without run", []string{"--wi", "wi-1", "--dry-run"}, "require an active run"},
		{"ref without run", []string{"--ref", "gh:x#1", "--dry-run"}, "require an active run"},
		{"parent-run without run", []string{"--parent-run", "run-0", "--dry-run"}, "require an active run"},
		{"mode without run", []string{"--mode", "fleet", "--dry-run"}, "require an active run"},
		{"invalid mode", []string{"--run", "run-1", "--mode", "bogus", "--dry-run"}, "--mode"},
		{"ref newline", []string{"--run", "run-1", "--ref", "a\nb", "--dry-run"}, "--ref"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"--role", "inspector", "--roles-dir", dir}, tt.args...)
			code, stdout, stderr := runSpawnCapture(t, "pdk", args)
			if code == 0 {
				t.Fatalf("runSpawn exit code = 0, want non-zero\nstdout:\n%s", stdout)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout on validation failure, got:\n%s", stdout)
			}
			if !strings.Contains(stderr, tt.wantStderr) {
				t.Fatalf("stderr %q does not contain %q", stderr, tt.wantStderr)
			}
		})
	}
}

func TestSpawnIdentityCLIEmptyFlagValues(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "inspector"
default_kind = "claude"
`)
	tests := []struct {
		name       string
		args       []string
		wantStderr string
	}{
		{"empty run", []string{"--run", "", "--dry-run"}, "--run"},
		{"empty wi", []string{"--wi", "", "--dry-run"}, "--wi"},
		{"empty parent-run", []string{"--parent-run", "", "--dry-run"}, "--parent-run"},
		{"empty ref", []string{"--ref", "", "--dry-run"}, "--ref"},
		{"empty mode", []string{"--mode", "", "--dry-run"}, "--mode"},
		{"empty run hides valid wi", []string{"--run", "", "--wi", "wi-1", "--dry-run"}, "--run"},
		{"empty ref under valid run", []string{"--run", "run-1", "--ref", "", "--dry-run"}, "--ref"},
		{"empty mode under valid run", []string{"--run", "run-1", "--mode", "", "--dry-run"}, "--mode"},
		{"empty wi under valid run", []string{"--run", "run-1", "--wi", "", "--dry-run"}, "--wi"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"--role", "inspector", "--roles-dir", dir}, tt.args...)
			code, stdout, stderr := runSpawnCapture(t, "pdk", args)
			if code == 0 {
				t.Fatalf("runSpawn exit code = 0, want non-zero\nstdout:\n%s", stdout)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout on validation failure, got:\n%s", stdout)
			}
			if !strings.Contains(stderr, tt.wantStderr) {
				t.Fatalf("stderr %q does not contain %q", stderr, tt.wantStderr)
			}
		})
	}
}

func TestSpawnDryRunTextEscapesRoleMetadata(t *testing.T) {
	dir := writeSpawnRoleDir(t, `name = "ev\u001bil"
default_kind = "claude"
`)
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--role", "ev\x1bil", "--roles-dir", dir, "--dry-run",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	if !strings.HasPrefix(stdout, "dry-run: role=ev\\x1bil kind=claude launcher=herdr-agent\n") {
		t.Fatalf("dry-run header must escape the role name:\n%q", stdout)
	}
	if strings.Contains(stdout, "\x1b") {
		t.Fatalf("stdout contains raw ESC:\n%q", stdout)
	}
}

func TestWriteSpawnResultDryRunTextEscapesRoleKind(t *testing.T) {
	res := paddock.SpawnResult{
		DryRun: true, Role: "ev\x1bil", Kind: "cl\u009bude", Launcher: "herdr-agent",
	}
	var buf bytes.Buffer
	if err := writeSpawnResult(&buf, res, false); err != nil {
		t.Fatalf("writeSpawnResult failed: %v", err)
	}
	want := "dry-run: role=ev\\x1bil kind=cl\\u009bude launcher=herdr-agent\n"
	if buf.String() != want {
		t.Fatalf("output = %q, want %q", buf.String(), want)
	}
}
