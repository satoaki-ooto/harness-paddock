package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// TestIssue45RoleSetEscapesRoleName verifies that a role name containing
// terminal control characters (ANSI ESC, carriage return) is escaped in the
// `pdk role set` success line so the single-line confirmation cannot inject
// escape sequences into the caller's terminal.
func TestIssue45RoleSetEscapesRoleName(t *testing.T) {
	dir := t.TempDir()
	writeRoleTOML(t, dir, "evil", `name = "bad\u001b[31mrole\r"
description = "evil role"
default_kind = "claude"
instructions = "Do it."
`)
	stateFile := filepath.Join(t.TempDir(), "state.json")

	var stdout, stderr bytes.Buffer
	code := Run("pdk", []string{
		"role", "set", "agent-1", "bad\x1b[31mrole\r",
		"--roles-dir", dir, "--state-file", stateFile,
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0, stderr: %s", code, stderr.String())
	}
	want := "assigned agent-1 -> bad\\x1b[31mrole\\r (" + stateFile + ")\n"
	if stdout.String() != want {
		t.Fatalf("unexpected output:\n got: %q\nwant: %q", stdout.String(), want)
	}
	for _, raw := range []string{"\x1b", "\r"} {
		if strings.Contains(stdout.String(), raw) {
			t.Fatalf("stdout contains raw control character %q:\n%q", raw, stdout.String())
		}
	}
}

// TestIssue45RoleSetNormalRoleName verifies ordinary role names still format
// cleanly in the `pdk role set` success line.
func TestIssue45RoleSetNormalRoleName(t *testing.T) {
	dir := t.TempDir()
	writeRoleTOML(t, dir, "coder", `name = "coder"
description = "test role"
default_kind = "claude"
instructions = "Do the task."
`)
	stateFile := filepath.Join(t.TempDir(), "state.json")

	var stdout, stderr bytes.Buffer
	code := Run("pdk", []string{
		"role", "set", "agent-1", "coder",
		"--roles-dir", dir, "--state-file", stateFile,
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0, stderr: %s", code, stderr.String())
	}
	want := "assigned agent-1 -> coder (" + stateFile + ")\n"
	if stdout.String() != want {
		t.Fatalf("unexpected output:\n got: %q\nwant: %q", stdout.String(), want)
	}
}
