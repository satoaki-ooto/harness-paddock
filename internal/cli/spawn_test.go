package cli

import (
	"bytes"
	"encoding/json"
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
	t.Setenv("HERDR_ENV", "")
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
	if strings.Contains(stderr, "agent kind override") {
		t.Fatalf("help output still claims unconditional --kind override:\n%s", stderr)
	}
}
