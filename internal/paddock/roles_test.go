package paddock

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadAndMergeRoleSources(t *testing.T) {
	projectDir := t.TempDir()
	globalDir := t.TempDir()

	globalResearcher := `name = "researcher"
description = "global researcher"
default_kind = "claude"
instructions = """
global instructions
"""
`
	globalReviewer := `description = "global reviewer"
default_kind = "devin"
`
	projectResearcher := `name = "researcher"
description = "project researcher"
default_kind = "agy"
instructions = """
project instructions
line 2
"""
`
	if err := os.WriteFile(filepath.Join(globalDir, "researcher.toml"), []byte(globalResearcher), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, "reviewer.toml"), []byte(globalReviewer), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "researcher.toml"), []byte(projectResearcher), 0o644); err != nil {
		t.Fatal(err)
	}

	sources := []RoleSource{
		{Dir: projectDir, Scope: "project"},
		{Dir: globalDir, Scope: "global"},
	}

	specs, err := LoadRoleSpecsFromSources(sources)
	if err != nil {
		t.Fatalf("LoadRoleSpecsFromSources failed: %v", err)
	}
	if len(specs) != 2 {
		t.Fatalf("got %d specs, want 2", len(specs))
	}
	if specs[0].Name != "researcher" || specs[0].Scope != "project" || specs[0].DefaultKind != "agy" {
		t.Fatalf("expected project override for researcher, got: %+v", specs[0])
	}
	if specs[0].Instructions != "project instructions\nline 2" {
		t.Fatalf("unexpected instructions: %q", specs[0].Instructions)
	}
	if !filepath.IsAbs(specs[0].Path) {
		t.Fatalf("expected absolute path, got %q", specs[0].Path)
	}
	if specs[1].Name != "reviewer" || specs[1].Scope != "global" || specs[1].DefaultKind != "devin" {
		t.Fatalf("expected global reviewer, got: %+v", specs[1])
	}

	got, err := GetRoleSpecFromSources(sources, "reviewer")
	if err != nil || got.Scope != "global" {
		t.Fatalf("GetRoleSpecFromSources failed: %+v, %v", got, err)
	}
	if _, err := GetRoleSpecFromSources(sources, "nonexistent"); err == nil {
		t.Fatal("expected error for nonexistent role")
	}
}

func writeRoleFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func loadRoleTestFile(t *testing.T, content string) (RoleSpec, string, error) {
	t.Helper()
	path := writeRoleFile(t, t.TempDir(), "role.toml", content)
	spec, err := loadRoleFile(path, "test")
	return spec, path, err
}

func requireRoleError(t *testing.T, path string, err error, wantLine int, wantSubs ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	msg := err.Error()
	if !strings.Contains(msg, path) {
		t.Fatalf("error %q does not mention file path %q", msg, path)
	}
	lineWant := fmt.Sprintf("line %d:", wantLine)
	if !strings.Contains(msg, lineWant) {
		t.Fatalf("error %q does not contain %q", msg, lineWant)
	}
	for _, sub := range wantSubs {
		if !strings.Contains(msg, sub) {
			t.Fatalf("error %q does not contain %q", msg, sub)
		}
	}
}

func TestLoadRoleFileExtraArgs(t *testing.T) {
	tests := []struct {
		name      string
		filename  string
		toml      string
		wantArgs  []string
		wantName  string
		wantModel string
	}{
		{
			name: "empty array with default_kind",
			toml: `name = "r"
default_kind = "claude"
extra_args = []
`,
		},
		{
			name: "empty array without default_kind",
			toml: `name = "r"
extra_args = []
`,
		},
		{
			name: "empty array without default_kind multiline",
			toml: `name = "r"
extra_args = [
]
`,
		},
		{
			name: "empty array with trailing comment",
			toml: `name = "r"
default_kind = "claude"
extra_args = [] # nothing to pass
`,
		},
		{
			name: "single line array with trailing comment",
			toml: `name = "r"
default_kind = "claude"
extra_args = ["--mode", "auto"] # trailing comment
`,
			wantArgs: []string{"--mode", "auto"},
		},
		{
			name: "multiline array with comments and trailing comma",
			toml: `name = "r"
default_kind = "claude"
extra_args = [
    # comment right after [
    "--mode", # inline comment after element

    # standalone comment between elements
    # a comment mentioning a bracket: # ]
    "auto",
    "last", # inline comment before ]
]
`,
			wantArgs: []string{"--mode", "auto", "last"},
		},
		{
			name: "multiline array without trailing comma",
			toml: `name = "r"
default_kind = "claude"
extra_args = [
    # leading comment
    "--mode", # inline comment

    "auto" # no trailing comma
]
`,
			wantArgs: []string{"--mode", "auto"},
		},
		{
			name: "escapes",
			toml: `name = "r"
default_kind = "claude"
extra_args = ["a\"b", "a\\b", "a\nb", "a\tb"]
`,
			wantArgs: []string{"a\"b", "a\\b", "a\nb", "a\tb"},
		},
		{
			name: "spaces and special characters in elements",
			toml: `name = "r"
default_kind = "claude"
extra_args = ["Bash(git *)", "a#b", "a,b", "a]b", "a'b"]
`,
			wantArgs: []string{"Bash(git *)", "a#b", "a,b", "a]b", "a'b"},
		},
		{
			name: "empty string element with default_kind",
			toml: `name = "r"
default_kind = "claude"
extra_args = ["--prefix", ""]
`,
			wantArgs: []string{"--prefix", ""},
		},
		{
			name:     "crlf line endings",
			toml:     "name = \"r\"\r\ndefault_kind = \"claude\"\r\nextra_args = [\r\n\t\"--mode\",\r\n\t# comment\r\n\t\"auto\"\r\n]\r\n",
			wantArgs: []string{"--mode", "auto"},
		},
		{
			name: "parsing resumes after multiline array",
			toml: `name = "r"
default_kind = "claude"
extra_args = [
    "--a",
]
model = "opus"
`,
			wantArgs:  []string{"--a"},
			wantModel: "opus",
		},
		{
			name:     "name omitted falls back to filename",
			filename: "my-role.toml",
			toml: `description = "no name key"
default_kind = "claude"
`,
			wantName: "my-role",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filename := tt.filename
			if filename == "" {
				filename = "role.toml"
			}
			path := writeRoleFile(t, t.TempDir(), filename, tt.toml)
			spec, err := loadRoleFile(path, "test")
			if err != nil {
				t.Fatalf("loadRoleFile(%s) failed: %v", path, err)
			}
			if !slices.Equal(spec.ExtraArgs, tt.wantArgs) {
				t.Fatalf("ExtraArgs = %q, want %q", spec.ExtraArgs, tt.wantArgs)
			}
			if tt.wantName != "" && spec.Name != tt.wantName {
				t.Fatalf("Name = %q, want %q", spec.Name, tt.wantName)
			}
			if tt.wantModel != "" && spec.Model != tt.wantModel {
				t.Fatalf("Model = %q, want %q", spec.Model, tt.wantModel)
			}
		})
	}
}

func TestLoadRoleFileStringValuesBackwardCompatible(t *testing.T) {
	tests := []struct {
		name  string
		toml  string
		check func(t *testing.T, spec RoleSpec)
	}{
		{
			name: "all scalar fields with trailing comments",
			toml: `name = "full" # name comment
description = "desc" # description comment
default_kind = "claude" # kind comment
model = "opus"
effort = "high"
`,
			check: func(t *testing.T, spec RoleSpec) {
				if spec.Name != "full" || spec.Description != "desc" ||
					spec.DefaultKind != "claude" || spec.Model != "opus" || spec.Effort != "high" {
					t.Fatalf("unexpected spec fields: %+v", spec)
				}
			},
		},
		{
			name: "multiline string with trailing comment",
			toml: `instructions = """
line1
line2
""" # trailing comment
`,
			check: func(t *testing.T, spec RoleSpec) {
				if spec.Instructions != "line1\nline2" {
					t.Fatalf("Instructions = %q", spec.Instructions)
				}
			},
		},
		{
			name: "single line triple quote with trailing comment and no trailing newline",
			toml: `instructions = """done""" # note`,
			check: func(t *testing.T, spec RoleSpec) {
				if spec.Instructions != "done" {
					t.Fatalf("Instructions = %q", spec.Instructions)
				}
			},
		},
		{
			name: "multiline close same line with one literal quote",
			toml: `instructions = """a""""
`,
			check: func(t *testing.T, spec RoleSpec) {
				if spec.Instructions != `a"` {
					t.Fatalf("Instructions = %q", spec.Instructions)
				}
			},
		},
		{
			name: "multiline close same line with one literal quote and comment",
			toml: `instructions = """a"""" # note
`,
			check: func(t *testing.T, spec RoleSpec) {
				if spec.Instructions != `a"` {
					t.Fatalf("Instructions = %q", spec.Instructions)
				}
			},
		},
		{
			name: "multiline close same line with two literal quotes",
			toml: `instructions = """a"""""
`,
			check: func(t *testing.T, spec RoleSpec) {
				if spec.Instructions != `a""` {
					t.Fatalf("Instructions = %q", spec.Instructions)
				}
			},
		},
		{
			name: "multiline close same line with two literal quotes and comment",
			toml: `instructions = """a""""" # note
`,
			check: func(t *testing.T, spec RoleSpec) {
				if spec.Instructions != `a""` {
					t.Fatalf("Instructions = %q", spec.Instructions)
				}
			},
		},
		{
			name: "multiline close on later line with one literal quote",
			toml: `instructions = """
a""""
`,
			check: func(t *testing.T, spec RoleSpec) {
				if spec.Instructions != `a"` {
					t.Fatalf("Instructions = %q", spec.Instructions)
				}
			},
		},
		{
			name: "multiline close on later line with one literal quote and comment",
			toml: `instructions = """
a"""" # note
`,
			check: func(t *testing.T, spec RoleSpec) {
				if spec.Instructions != `a"` {
					t.Fatalf("Instructions = %q", spec.Instructions)
				}
			},
		},
		{
			name: "multiline close on later line with two literal quotes",
			toml: `instructions = """
a"""""
`,
			check: func(t *testing.T, spec RoleSpec) {
				if spec.Instructions != `a""` {
					t.Fatalf("Instructions = %q", spec.Instructions)
				}
			},
		},
		{
			name: "multiline close on later line with two literal quotes and comment",
			toml: `instructions = """
a""""" # note
`,
			check: func(t *testing.T, spec RoleSpec) {
				if spec.Instructions != `a""` {
					t.Fatalf("Instructions = %q", spec.Instructions)
				}
			},
		},
		{
			name: "unknown scalar and array keys are ignored",
			toml: `name = "r"
default_kind = "claude"
custom_scalar = "anything"
custom_key-2 = "underscore dash digits"
dash-key_9 = "more"
custom_flags = ["--x", "a b", "# not a comment inside string"]
extra_args = ["--a"]
`,
			check: func(t *testing.T, spec RoleSpec) {
				if !slices.Equal(spec.ExtraArgs, []string{"--a"}) {
					t.Fatalf("ExtraArgs = %q", spec.ExtraArgs)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeRoleFile(t, t.TempDir(), "role.toml", tt.toml)
			spec, err := loadRoleFile(path, "test")
			if err != nil {
				t.Fatalf("loadRoleFile(%s) failed: %v", path, err)
			}
			tt.check(t, spec)
		})
	}
}

func TestLoadRoleFileInvalidSyntax(t *testing.T) {
	tests := []struct {
		name     string
		toml     string
		wantLine int
		wantSubs []string
	}{
		{
			name: "single quoted scalar",
			toml: `name = 'foo'
`,
			wantLine: 1,
			wantSubs: []string{"expected string or array value"},
		},
		{
			name: "single quoted array element",
			toml: `default_kind = "claude"
extra_args = ['--a']
`,
			wantLine: 2,
			wantSubs: []string{"single-quoted strings are not supported"},
		},
		{
			name: "integer array element",
			toml: `default_kind = "claude"
extra_args = [1]
`,
			wantLine: 2,
			wantSubs: []string{"expected string element in array"},
		},
		{
			name: "boolean array element",
			toml: `default_kind = "claude"
extra_args = [true]
`,
			wantLine: 2,
			wantSubs: []string{"expected string element in array"},
		},
		{
			name: "nested array element",
			toml: `default_kind = "claude"
extra_args = [["a"]]
`,
			wantLine: 2,
			wantSubs: []string{"expected string element in array"},
		},
		{
			name: "bareword array element",
			toml: `default_kind = "claude"
extra_args = [auto]
`,
			wantLine: 2,
			wantSubs: []string{"expected string element in array"},
		},
		{
			name: "missing comma between elements",
			toml: `default_kind = "claude"
extra_args = ["a" "b"]
`,
			wantLine: 2,
			wantSubs: []string{"expected ',' or ']'"},
		},
		{
			name: "leading comma in array",
			toml: `default_kind = "claude"
extra_args = [,]
`,
			wantLine: 2,
			wantSubs: []string{"unexpected ','"},
		},
		{
			name: "double comma in array",
			toml: `default_kind = "claude"
extra_args = ["a",, "b"]
`,
			wantLine: 2,
			wantSubs: []string{"unexpected ','"},
		},
		{
			name: "multiline string inside array",
			toml: `default_kind = "claude"
extra_args = ["""a"""]
`,
			wantLine: 2,
			wantSubs: []string{"multiline strings are not allowed in arrays"},
		},
		{
			name: "value on line after equals",
			toml: `default_kind = "claude"
extra_args =
["--a"]
`,
			wantLine: 2,
			wantSubs: []string{"expected string or array value"},
		},
		{
			name: "trailing token after array close",
			toml: `default_kind = "claude"
extra_args = ["a"] junk
`,
			wantLine: 2,
			wantSubs: []string{`unexpected trailing token "junk"`},
		},
		{
			name: "trailing token after inline string",
			toml: `name = "a" junk
`,
			wantLine: 1,
			wantSubs: []string{`unexpected trailing token "junk"`},
		},
		{
			name: "trailing token after triple quote same line",
			toml: `instructions = """a""" junk
`,
			wantLine: 1,
			wantSubs: []string{`unexpected trailing token "junk"`},
		},
		{
			name: "trailing token after triple quote closing line",
			toml: `instructions = """
text
""" junk
`,
			wantLine: 3,
			wantSubs: []string{`unexpected trailing token "junk"`},
		},
		{
			name: "six consecutive quotes after multiline content",
			toml: `instructions = """a""""""
`,
			wantLine: 1,
			wantSubs: []string{"too many consecutive quotes"},
		},
		{
			name: "six consecutive quotes on multiline closing line",
			toml: `instructions = """
a
""""""
`,
			wantLine: 3,
			wantSubs: []string{"too many consecutive quotes"},
		},
		{
			name: "trailing token after four quote multiline close",
			toml: `instructions = """a"""" junk
`,
			wantLine: 1,
			wantSubs: []string{`unexpected trailing token "junk"`},
		},
		{
			name: "trailing token after four quote close on later line",
			toml: `instructions = """
a
"""" junk
`,
			wantLine: 3,
			wantSubs: []string{`unexpected trailing token "junk"`},
		},
		{
			name: "unterminated array reports opening bracket line",
			toml: `name = "r"
default_kind = "claude"
extra_args = [
    "--a",
    "--b"
`,
			wantLine: 3,
			wantSubs: []string{"unterminated array"},
		},
		{
			name: "unterminated string element reports element line",
			toml: `default_kind = "claude"
extra_args = [
    "--a",
    "oops
]
`,
			wantLine: 4,
			wantSubs: []string{"unterminated string"},
		},
		{
			name: "malformed escape in scalar",
			toml: `name = "\q"
`,
			wantLine: 1,
			wantSubs: []string{`invalid string "\"\\q\""`},
		},
		{
			name: "malformed escape in array element",
			toml: `default_kind = "claude"
extra_args = [
    "\q",
]
`,
			wantLine: 3,
			wantSubs: []string{`invalid string "\"\\q\""`},
		},
		{
			name: "extra_args given as string",
			toml: `default_kind = "claude"
extra_args = "--a"
`,
			wantLine: 2,
			wantSubs: []string{`key "extra_args" expects string array`},
		},
		{
			name: "model given as array",
			toml: `model = ["opus"]
`,
			wantLine: 1,
			wantSubs: []string{`key "model" expects string`},
		},
		{
			name: "duplicate extra_args",
			toml: `default_kind = "claude"
extra_args = ["--a"]
extra_args = ["--b"]
`,
			wantLine: 3,
			wantSubs: []string{`duplicate key "extra_args"`},
		},
		{
			name: "duplicate model",
			toml: `model = "a"
model = "b"
`,
			wantLine: 2,
			wantSubs: []string{`duplicate key "model"`},
		},
		{
			name: "missing equals sign",
			toml: `name "foo"
`,
			wantLine: 1,
			wantSubs: []string{"expected key = value"},
		},
		{
			name: "empty key",
			toml: `= "foo"
`,
			wantLine: 1,
			wantSubs: []string{"empty key"},
		},
		{
			name: "double-quoted key",
			toml: `"extra_args" = ["--a"]
`,
			wantLine: 1,
			wantSubs: []string{"invalid key"},
		},
		{
			name: "single-quoted key",
			toml: `'extra_args' = ["--a"]
`,
			wantLine: 1,
			wantSubs: []string{"invalid key"},
		},
		{
			name: "dotted key",
			toml: `extra_args.x = ["--a"]
`,
			wantLine: 1,
			wantSubs: []string{"invalid key"},
		},
		{
			name: "key containing space",
			toml: `extra args = "x"
`,
			wantLine: 1,
			wantSubs: []string{"invalid key"},
		},
		{
			name: "quoted key containing equals sign",
			toml: `"a=b" = "x"
`,
			wantLine: 1,
			wantSubs: []string{"invalid key"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, path, err := loadRoleTestFile(t, tt.toml)
			requireRoleError(t, path, err, tt.wantLine, tt.wantSubs...)
		})
	}
}

func TestLoadRoleFileErrorEscapesControlChars(t *testing.T) {
	toml := "name = \"r\"\ncustom = \"\x1b\\q\"\n"
	_, path, err := loadRoleTestFile(t, toml)
	requireRoleError(t, path, err, 2, "invalid string", `\x1b`)
	if strings.Contains(err.Error(), "\x1b") {
		t.Fatalf("error leaks raw control char: %q", err.Error())
	}
}

func TestLoadRoleFileExtraArgsRequiresDefaultKind(t *testing.T) {
	tests := []struct {
		name     string
		toml     string
		wantLine int
	}{
		{
			name: "default_kind omitted",
			toml: `name = "r"
extra_args = ["--a"]
`,
			wantLine: 2,
		},
		{
			name: "default_kind explicitly empty",
			toml: `name = "r"
default_kind = ""
extra_args = ["--a"]
`,
			wantLine: 3,
		},
		{
			name: "default_kind whitespace only",
			toml: `name = "r"
default_kind = "   "
extra_args = ["--a"]
`,
			wantLine: 3,
		},
		{
			name: "empty string element without default_kind",
			toml: `name = "r"
extra_args = [""]
`,
			wantLine: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, path, err := loadRoleTestFile(t, tt.toml)
			requireRoleError(t, path, err, tt.wantLine, "extra_args requires default_kind")
		})
	}
}

func TestProjectRoleShadowsGlobalRoleExtraArgs(t *testing.T) {
	tests := []struct {
		name        string
		projectTOML string
		globalTOML  string
		wantArgs    []string
		wantKind    string
	}{
		{
			name: "project without extra_args hides global extra_args",
			projectTOML: `name = "researcher"
description = "project researcher"
default_kind = "agy"
`,
			globalTOML: `name = "researcher"
description = "global researcher"
default_kind = "claude"
extra_args = ["--global-only"]
`,
			wantArgs: nil,
			wantKind: "agy",
		},
		{
			name: "project extra_args replaces global extra_args",
			projectTOML: `name = "researcher"
default_kind = "agy"
extra_args = ["--project"]
`,
			globalTOML: `name = "researcher"
default_kind = "claude"
extra_args = ["--global"]
`,
			wantArgs: []string{"--project"},
			wantKind: "agy",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			projectDir := t.TempDir()
			globalDir := t.TempDir()
			writeRoleFile(t, projectDir, "researcher.toml", tt.projectTOML)
			writeRoleFile(t, globalDir, "researcher.toml", tt.globalTOML)

			sources := []RoleSource{
				{Dir: projectDir, Scope: "project"},
				{Dir: globalDir, Scope: "global"},
			}
			specs, err := LoadRoleSpecsFromSources(sources)
			if err != nil {
				t.Fatalf("LoadRoleSpecsFromSources failed: %v", err)
			}
			if len(specs) != 1 {
				t.Fatalf("got %d specs, want 1", len(specs))
			}
			spec := specs[0]
			if spec.Scope != "project" {
				t.Fatalf("Scope = %q, want project", spec.Scope)
			}
			if spec.DefaultKind != tt.wantKind {
				t.Fatalf("DefaultKind = %q, want %q", spec.DefaultKind, tt.wantKind)
			}
			if !slices.Equal(spec.ExtraArgs, tt.wantArgs) {
				t.Fatalf("ExtraArgs = %q, want %q", spec.ExtraArgs, tt.wantArgs)
			}
		})
	}
}

func TestRoleSpecMarshalExtraArgs(t *testing.T) {
	tests := []struct {
		name     string
		extra    []string
		wantJSON string
	}{
		{name: "nil omitted", extra: nil, wantJSON: ""},
		{name: "empty omitted", extra: []string{}, wantJSON: ""},
		{name: "values emitted", extra: []string{"--mode", "auto"}, wantJSON: `"extra_args":["--mode","auto"]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := json.Marshal(RoleSpec{Name: "r", ExtraArgs: tt.extra, Path: "p"})
			if err != nil {
				t.Fatalf("json.Marshal failed: %v", err)
			}
			got := string(b)
			if tt.wantJSON == "" {
				if strings.Contains(got, "extra_args") {
					t.Fatalf("expected extra_args to be omitted, got %s", got)
				}
			} else if !strings.Contains(got, tt.wantJSON) {
				t.Fatalf("expected %s in %s", tt.wantJSON, got)
			}
		})
	}
}
