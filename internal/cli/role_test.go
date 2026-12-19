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

func execRoleList(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := Run("pdk", append([]string{"role", "list"}, args...), &stdout, &stderr)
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

func TestEscapeForTerminal(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"flags", "--allowed-tools", "--allowed-tools"},
		{"japanese ideographic space", "日本語　テスト", "日本語　テスト"},
		{"escape", "a\x1b[31mb", `a\x1b[31mb`},
		{"carriage return", "c\rd", `c\rd`},
		{"newline", "e\nf", `e\nf`},
		{"tab", "\t", `\t`},
		{"del", "\x7f", `\x7f`},
		{"c1 control", "\u009b", `\u009b`},
		{"bidi override", "\u202e", `\u202e`},
		{"invalid utf8 9b", "\x9b", `\x9b`},
		{"invalid utf8 ff", "\xff", `\xff`},
		{"backslash", `a\b`, `a\b`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := escapeForTerminal(tt.in); got != tt.want {
				t.Fatalf("escapeForTerminal(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestEscapeMultilineForTerminal(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"preserves newlines and tabs", "a\nb\tc\nd", "a\nb\tc\nd"},
		{"escapes carriage return", "a\rb", `a\rb`},
		{"escapes escape", "a\x1b[31mb", `a\x1b[31mb`},
		{"escapes c1 control", "a\u009bb", `a\u009bb`},
		{"escapes bidi override", "a\u202eb", `a\u202eb`},
		{"escapes invalid utf8", "a\xffb", `a\xffb`},
		{"literal backslash sequences stay untouched", `a\nb\tc`, `a\nb\tc`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := escapeMultilineForTerminal(tt.in); got != tt.want {
				t.Fatalf("escapeMultilineForTerminal(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestRoleGetTextEscapesControlChars(t *testing.T) {
	dir := t.TempDir()
	path := writeRoleTOML(t, dir, "evil", `name = "evil"
description = "evil role"
default_kind = "claude"
extra_args = ["--x", "a\u001b[31mb", "c\rd", "e\nf", "\xff"]
instructions = "Do it."
`)

	code, stdout, _ := execRoleGet("evil", "--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	want := "name: evil\n" +
		"scope: custom\n" +
		"default_kind: claude\n" +
		"model: -\n" +
		"effort: -\n" +
		`extra_args: --x 'a\x1b[31mb' 'c\rd' 'e\nf' '\xff'` + "\n" +
		"description: evil role\n" +
		"path: " + path + "\n" +
		"\n" +
		"Do it.\n"
	if stdout != want {
		t.Fatalf("unexpected output:\n got: %q\nwant: %q", stdout, want)
	}
	if strings.Contains(stdout, "\x1b") || strings.Contains(stdout, "\r") {
		t.Fatalf("stdout contains raw control characters:\n%q", stdout)
	}

	code, stdout, _ = execRoleGet("evil", "--json", "--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var spec paddock.RoleSpec
	if err := json.Unmarshal([]byte(stdout), &spec); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	// JSON requires valid UTF-8, so the invalid 0xff byte round-trips as U+FFFD.
	wantArgs := []string{"--x", "a\x1b[31mb", "c\rd", "e\nf", "\ufffd"}
	if !slices.Equal(spec.ExtraArgs, wantArgs) {
		t.Fatalf("unexpected extra_args: got %q, want %q", spec.ExtraArgs, wantArgs)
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

func TestRoleGetTextEscapesMetadataFields(t *testing.T) {
	dir := t.TempDir()
	path := writeRoleTOML(t, dir, "evil", `name = "ev\u001bil"
description = "d\u009besc\u202e"
default_kind = "cl\u0007ude"
model = "m\rod"
effort = "e\u0085f"
instructions = "Do it."
`)

	code, stdout, _ := execRoleGet("ev\x1bil", "--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	want := "name: ev\\x1bil\n" +
		"scope: custom\n" +
		"default_kind: cl\\aude\n" +
		"model: m\\rod\n" +
		"effort: e\\u0085f\n" +
		"extra_args: -\n" +
		"description: d\\u009besc\\u202e\n" +
		"path: " + path + "\n" +
		"\n" +
		"Do it.\n"
	if stdout != want {
		t.Fatalf("unexpected output:\n got: %q\nwant: %q", stdout, want)
	}
	for _, raw := range []string{"\x1b", "\r", "\u009b", "\u202e"} {
		if strings.Contains(stdout, raw) {
			t.Fatalf("stdout contains raw control character %q:\n%q", raw, stdout)
		}
	}

	code, stdout, _ = execRoleGet("ev\x1bil", "--json", "--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var spec paddock.RoleSpec
	if err := json.Unmarshal([]byte(stdout), &spec); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if spec.Name != "ev\x1bil" || spec.Description != "d\u009besc\u202e" ||
		spec.DefaultKind != "cl\u0007ude" || spec.Model != "m\rod" || spec.Effort != "e\u0085f" {
		t.Fatalf("JSON must preserve raw metadata, got %+v", spec)
	}
}

func TestRoleGetTextEscapesHostileInstructions(t *testing.T) {
	dir := t.TempDir()
	rawInstructions := "Line one.\nTab\tkept.\nESC\x1b here.\nCR\r here.\nC1\u009b and bidi\u202e."
	toml := "name = \"evil\"\ninstructions = \"\"\"\n" + rawInstructions + "\n\"\"\"\n"
	writeRoleTOML(t, dir, "evil", toml)

	code, stdout, _ := execRoleGet("evil", "--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	wantBody := "Line one.\nTab\tkept.\nESC\\x1b here.\nCR\\r here.\nC1\\u009b and bidi\\u202e."
	if !strings.HasSuffix(stdout, "\n"+wantBody+"\n") {
		t.Fatalf("instructions body not escaped as expected:\n got: %q\nwant suffix: %q", stdout, wantBody)
	}
	for _, raw := range []string{"\x1b", "\r", "\u009b", "\u202e"} {
		if strings.Contains(stdout, raw) {
			t.Fatalf("stdout contains raw control character %q:\n%q", raw, stdout)
		}
	}

	// --instructions-only keeps raw piping semantics unchanged.
	code, stdout, _ = execRoleGet("evil", "--instructions-only", "--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if stdout != rawInstructions+"\n" {
		t.Fatalf("instructions-only output changed:\n got: %q\nwant: %q", stdout, rawInstructions+"\n")
	}

	code, stdout, _ = execRoleGet("evil", "--json", "--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var spec paddock.RoleSpec
	if err := json.Unmarshal([]byte(stdout), &spec); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if spec.Instructions != rawInstructions {
		t.Fatalf("JSON must preserve raw instructions, got %q", spec.Instructions)
	}
}

func TestWriteRoleSpecTextEscapesScopeAndPath(t *testing.T) {
	spec := paddock.RoleSpec{
		Name:         "coder",
		Scope:        "cust\x1bom",
		DefaultKind:  "claude",
		Path:         "/tmp/pa\th\x1b",
		Instructions: "Do it.",
	}
	var buf bytes.Buffer
	if err := writeRoleSpec(&buf, spec, roleGetOptions{}); err != nil {
		t.Fatalf("writeRoleSpec failed: %v", err)
	}
	want := "name: coder\n" +
		"scope: cust\\x1bom\n" +
		"default_kind: claude\n" +
		"model: -\n" +
		"effort: -\n" +
		"extra_args: -\n" +
		"description: -\n" +
		"path: /tmp/pa\\th\\x1b\n" +
		"\n" +
		"Do it.\n"
	if buf.String() != want {
		t.Fatalf("unexpected output:\n got: %q\nwant: %q", buf.String(), want)
	}
}

func TestRoleListTextEscapesMetadataFields(t *testing.T) {
	dir := t.TempDir()
	writeRoleTOML(t, dir, "evil", `name = "ev\u001bil"
description = "d\u009besc\u202e"
default_kind = "cl\u0007ude"
instructions = "Do it."
`)

	code, stdout, _ := execRoleList("--roles-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	for _, want := range []string{"ev\\x1bil", "d\\u009besc\\u202e", "cl\\aude"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("output missing escaped %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "\x1b") {
		t.Fatalf("stdout contains raw ESC:\n%q", stdout)
	}
}

func TestWriteRoleSpecsTextEscapesScopeAndPath(t *testing.T) {
	specs := []paddock.RoleSpec{{
		Name:        "ev\x1bil",
		Scope:       "cus\rom",
		DefaultKind: "claude",
		Description: "d\u202e",
		Path:        "/tmp/pa\th\x1b",
	}}
	var buf bytes.Buffer
	if err := writeRoleSpecs(&buf, specs, false); err != nil {
		t.Fatalf("writeRoleSpecs failed: %v", err)
	}
	for _, want := range []string{"ev\\x1bil", "cus\\rom", "d\\u202e", "/tmp/pa\\th\\x1b"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("output missing escaped %q:\n%q", want, buf.String())
		}
	}
	for _, raw := range []string{"\x1b", "\r", "\u202e"} {
		if strings.Contains(buf.String(), raw) {
			t.Fatalf("output contains raw control character %q:\n%q", raw, buf.String())
		}
	}
}

func TestIssue48RoleListGetStderrEscapesLoaderErrors(t *testing.T) {
	dir := t.TempDir()
	// Malformed TOML under a hostile filename: missing role directories are
	// silently ignored, so a parse failure is the reachable loader error path.
	writeRoleTOML(t, dir, "bad\x1b\u009b\u202e", "= nope\n")
	escaped := filepath.Join(dir, `bad\x1b\u009b\u202e.toml`)

	for _, tt := range []struct {
		name string
		run  func() (int, string, string)
	}{
		{name: "list", run: func() (int, string, string) { return execRoleList("--roles-dir", dir) }},
		{name: "get", run: func() (int, string, string) { return execRoleGet("reviewer", "--roles-dir", dir) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := tt.run()
			if code != 1 {
				t.Fatalf("%s: exit code = %d, want 1", tt.name, code)
			}
			want := "pdk role " + tt.name + ": parse role file " + escaped
			if !strings.Contains(stderr, want) {
				t.Fatalf("%s: stderr missing escaped hostile path:\n got: %q\nwant contains: %q", tt.name, stderr, want)
			}
			for _, raw := range []string{"\x1b", "\u009b", "\u202e"} {
				if strings.Contains(stderr, raw) {
					t.Fatalf("%s: stderr contains raw control character %q:\n%q", tt.name, raw, stderr)
				}
			}
		})
	}
}
