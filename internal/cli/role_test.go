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

func writeRoleTOML(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name+".toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func execRoleGet(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := Run("pdk", append([]string{"role", "get"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestRoleGetTextWithExtraArgs(t *testing.T) {
	dir := t.TempDir()
	path := writeRoleTOML(t, dir, "coder", `name = "coder"
description = "test role"
default_kind = "claude"
model = "opus"
effort = "high"
extra_args = ["--allowed-tools", "Bash(git *)"]
instructions = "Do the task."
`)

	code, stdout, _ := execRoleGet("coder", "--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	want := "name: coder\n" +
		"scope: custom\n" +
		"default_kind: claude\n" +
		"model: opus\n" +
		"effort: high\n" +
		"extra_args: --allowed-tools 'Bash(git *)'\n" +
		"description: test role\n" +
		"path: " + path + "\n" +
		"\n" +
		"Do the task.\n"
	if stdout != want {
		t.Fatalf("unexpected output:\n got: %q\nwant: %q", stdout, want)
	}
}

func TestRoleGetTextEmptyOptionalFields(t *testing.T) {
	dir := t.TempDir()
	writeRoleTOML(t, dir, "bare", `name = "bare"
description = "bare role"
default_kind = "agy"
instructions = "Bare instructions."
`)

	code, stdout, _ := execRoleGet("bare", "--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	for _, line := range []string{"model: -\n", "effort: -\n", "extra_args: -\n"} {
		if !strings.Contains(stdout, line) {
			t.Fatalf("output missing %q:\n%s", line, stdout)
		}
	}
}

func TestRoleGetInstructionsOnly(t *testing.T) {
	dir := t.TempDir()
	writeRoleTOML(t, dir, "coder", `name = "coder"
description = "test role"
default_kind = "claude"
model = "opus"
extra_args = ["--verbose"]
instructions = """
Line one.
Line two.
"""
`)

	code, stdout, _ := execRoleGet("coder", "--instructions-only", "--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	want := "Line one.\nLine two.\n"
	if stdout != want {
		t.Fatalf("unexpected output:\n got: %q\nwant: %q", stdout, want)
	}
}

func TestRoleGetJSON(t *testing.T) {
	dir := t.TempDir()
	writeRoleTOML(t, dir, "full", `name = "full"
description = "full role"
default_kind = "claude"
model = "opus"
effort = "high"
extra_args = ["--allowed-tools", "Bash(git *)"]
instructions = "Do the task."
`)
	writeRoleTOML(t, dir, "bare", `name = "bare"
description = "bare role"
default_kind = "agy"
instructions = "Bare instructions."
`)

	code, stdout, _ := execRoleGet("full", "--json", "--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var spec paddock.RoleSpec
	if err := json.Unmarshal([]byte(stdout), &spec); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if spec.Model != "opus" || spec.Effort != "high" {
		t.Fatalf("unexpected model/effort: %+v", spec)
	}
	if !slices.Equal(spec.ExtraArgs, []string{"--allowed-tools", "Bash(git *)"}) {
		t.Fatalf("unexpected extra_args: %+v", spec.ExtraArgs)
	}
	if !strings.Contains(stdout, `"extra_args"`) {
		t.Fatalf("JSON output missing extra_args key:\n%s", stdout)
	}

	code, stdout, _ = execRoleGet("bare", "--json", "--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if strings.Contains(stdout, `"extra_args"`) {
		t.Fatalf("JSON output should omit empty extra_args:\n%s", stdout)
	}
}

func TestRoleGetErrors(t *testing.T) {
	dir := t.TempDir()
	writeRoleTOML(t, dir, "coder", `name = "coder"
description = "test role"
default_kind = "claude"
`)

	if code, _, _ := execRoleGet(); code != 2 {
		t.Fatalf("missing role name: exit code = %d, want 2", code)
	}
	if code, _, _ := execRoleGet("--bogus", "x"); code != 2 {
		t.Fatalf("unknown flag: exit code = %d, want 2", code)
	}
	code, _, stderr := execRoleGet("ghost", "--roles-dir", dir)
	if code != 1 {
		t.Fatalf("nonexistent role: exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "not found") {
		t.Fatalf("nonexistent role: stderr missing %q:\n%s", "not found", stderr)
	}
}
