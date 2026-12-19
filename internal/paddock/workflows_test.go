package paddock

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeWorkflowFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func workflowDoc(frontmatter, body string) string {
	return "+++\n" + frontmatter + "\n+++\n" + body
}

const validFrontmatter = `name = "sample"
description = "Sample workflow"
default_mode = "fleet"
version = "1"
slot_reviewer = "reviewer-role"
slot_coder = "coder-role"`

func TestLoadWorkflowParsesFrontmatterAndBody(t *testing.T) {
	dir := t.TempDir()
	body := "# Sample\n\nShared guidance.\n\n## for: reviewer\nReviewer guidance.\n"
	path := writeWorkflowFile(t, dir, "sample.md", workflowDoc(validFrontmatter, body))

	specs, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "project"}})
	if err != nil {
		t.Fatalf("LoadWorkflowSpecsFromSources failed: %v", err)
	}
	if len(specs) != 1 {
		t.Fatalf("got %d specs, want 1", len(specs))
	}
	spec := specs[0]
	if spec.Name != "sample" || spec.Scope != "project" || spec.Description != "Sample workflow" ||
		spec.DefaultMode != "fleet" || spec.Version != "1" || spec.Path != path {
		t.Fatalf("unexpected spec fields: %+v", spec)
	}
	wantSlots := map[string]string{"reviewer": "reviewer-role", "coder": "coder-role"}
	if len(spec.Slots) != len(wantSlots) {
		t.Fatalf("Slots = %v, want %v", spec.Slots, wantSlots)
	}
	for slot, role := range wantSlots {
		if spec.Slots[slot] != role {
			t.Fatalf("Slots[%q] = %q, want %q", slot, spec.Slots[slot], role)
		}
	}
	if spec.Body != body {
		t.Fatalf("Body = %q, want %q", spec.Body, body)
	}
}

func TestLoadWorkflowDottedSlotKeys(t *testing.T) {
	dir := t.TempDir()
	body := "# Dotted\n\n" +
		"Shared guidance.\n\n" +
		"## for: review.api\n" +
		"API review guidance.\n\n" +
		"## for: coder\n" +
		"Coder guidance.\n"
	writeWorkflowFile(t, dir, "dotted.md", workflowDoc(`name = "dotted"
description = "Dotted slot names"
custom.key = "ignored unknown key"
slot_review.api = "reviewer-role"
slot_coder = "coder-role"`, body))

	specs, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "project"}})
	if err != nil {
		t.Fatalf("LoadWorkflowSpecsFromSources failed: %v", err)
	}
	if len(specs) != 1 {
		t.Fatalf("got %d specs, want 1", len(specs))
	}
	spec := specs[0]
	wantSlots := map[string]string{"review.api": "reviewer-role", "coder": "coder-role"}
	if len(spec.Slots) != len(wantSlots) {
		t.Fatalf("Slots = %v, want %v", spec.Slots, wantSlots)
	}
	for slot, role := range wantSlots {
		if spec.Slots[slot] != role {
			t.Fatalf("Slots[%q] = %q, want %q", slot, spec.Slots[slot], role)
		}
	}

	// The get --slot path: WorkflowSlotContent resolves the dotted slot and
	// scopes the body to shared + matching sections only.
	role, content, err := WorkflowSlotContent(spec, "review.api")
	if err != nil {
		t.Fatalf("WorkflowSlotContent failed: %v", err)
	}
	if role != "reviewer-role" {
		t.Fatalf("role = %q, want reviewer-role", role)
	}
	for _, want := range []string{"# Dotted", "Shared guidance.", "## for: review.api", "API review guidance."} {
		if !strings.Contains(content, want) {
			t.Fatalf("content missing %q:\n%s", want, content)
		}
	}
	for _, notWant := range []string{"## for: coder", "Coder guidance."} {
		if strings.Contains(content, notWant) {
			t.Fatalf("content should not contain %q:\n%s", notWant, content)
		}
	}
}

func TestLoadWorkflowDefaults(t *testing.T) {
	dir := t.TempDir()
	writeWorkflowFile(t, dir, "minimal.md", workflowDoc(`name = "minimal"
description = "no optional fields"`, "# Minimal\n"))

	specs, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "global"}})
	if err != nil {
		t.Fatalf("LoadWorkflowSpecsFromSources failed: %v", err)
	}
	if len(specs) != 1 {
		t.Fatalf("got %d specs, want 1", len(specs))
	}
	spec := specs[0]
	if spec.DefaultMode != "fleet" {
		t.Fatalf("DefaultMode = %q, want fleet", spec.DefaultMode)
	}
	if spec.Version != "" {
		t.Fatalf("Version = %q, want empty", spec.Version)
	}
	if len(spec.Slots) != 0 {
		t.Fatalf("Slots = %v, want none", spec.Slots)
	}
}

func TestLoadWorkflowProjectOverridesGlobalByName(t *testing.T) {
	projectDir := t.TempDir()
	globalDir := t.TempDir()
	writeWorkflowFile(t, projectDir, "sample.md", workflowDoc(`name = "sample"
description = "project version"
slot_a = "role-a"`, "project body\n"))
	writeWorkflowFile(t, globalDir, "sample.md", workflowDoc(`name = "sample"
description = "global version"
slot_b = "role-b"`, "global body\n"))
	writeWorkflowFile(t, globalDir, "extra.md", workflowDoc(`name = "extra"
description = "global only"`, "extra body\n"))

	specs, err := LoadWorkflowSpecsFromSources([]WorkflowSource{
		{Dir: projectDir, Scope: "project"},
		{Dir: globalDir, Scope: "global"},
	})
	if err != nil {
		t.Fatalf("LoadWorkflowSpecsFromSources failed: %v", err)
	}
	if len(specs) != 2 {
		t.Fatalf("got %d specs, want 2 (project sample + global extra)", len(specs))
	}
	// Sorted by name: extra < sample.
	if specs[0].Name != "extra" || specs[0].Scope != "global" {
		t.Fatalf("unexpected first spec: %+v", specs[0])
	}
	if specs[1].Name != "sample" || specs[1].Scope != "project" || specs[1].Description != "project version" {
		t.Fatalf("expected project override for sample, got: %+v", specs[1])
	}
	if specs[1].Slots["a"] != "role-a" || specs[1].Slots["b"] != "" {
		t.Fatalf("expected project slots only, got: %v", specs[1].Slots)
	}
	if specs[1].Body != "project body\n" {
		t.Fatalf("Body = %q, want project body", specs[1].Body)
	}
}

func TestLoadWorkflowDuplicateNameSameScope(t *testing.T) {
	dir := t.TempDir()
	writeWorkflowFile(t, dir, "a.md", workflowDoc(`name = "dup"
description = "first"`, "body a\n"))
	writeWorkflowFile(t, dir, "b.md", workflowDoc(`name = "dup"
description = "second"`, "body b\n"))

	_, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "project"}})
	if err == nil {
		t.Fatal("expected duplicate name error, got nil")
	}
	msg := err.Error()
	for _, want := range []string{"dup", dir, "a.md", "b.md"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q does not contain %q", msg, want)
		}
	}
}

func TestLoadWorkflowDuplicateNameAcrossScopesIsPrecedence(t *testing.T) {
	projectDir := t.TempDir()
	globalDir := t.TempDir()
	writeWorkflowFile(t, projectDir, "x.md", workflowDoc(`name = "dup"
description = "project"`, "p\n"))
	writeWorkflowFile(t, globalDir, "y.md", workflowDoc(`name = "dup"
description = "global"`, "g\n"))

	specs, err := LoadWorkflowSpecsFromSources([]WorkflowSource{
		{Dir: projectDir, Scope: "project"},
		{Dir: globalDir, Scope: "global"},
	})
	if err != nil {
		t.Fatalf("cross-scope duplicate should not error: %v", err)
	}
	if len(specs) != 1 || specs[0].Scope != "project" {
		t.Fatalf("expected single project spec, got: %+v", specs)
	}
}

func TestLoadWorkflowParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []string
	}{
		{
			name:    "missing frontmatter",
			content: "# Just markdown\nno frontmatter\n",
			want:    []string{"missing +++ frontmatter"},
		},
		{
			name:    "frontmatter not on first line",
			content: "\n+++\nname = \"x\"\n+++\nbody\n",
			want:    []string{"missing +++ frontmatter"},
		},
		{
			name:    "unterminated frontmatter",
			content: "+++\nname = \"x\"\ndescription = \"y\"\nbody without close\n",
			want:    []string{"unterminated +++ frontmatter"},
		},
		{
			name:    "invalid TOML",
			content: workflowDoc("name = \"x\"\nname = \"y\"", "body\n"),
			want:    []string{"duplicate key"},
		},
		{
			name:    "non-string slot binding",
			content: workflowDoc("name = \"x\"\ndescription = \"d\"\nslot_a = [\"role\"]", "body\n"),
			want:    []string{`key "slot_a" expects string`},
		},
		{
			name:    "non-string name",
			content: workflowDoc("name = [\"x\"]\ndescription = \"d\"", "body\n"),
			want:    []string{`key "name" expects string`},
		},
		{
			name:    "unknown array key ignored",
			content: workflowDoc("name = \"x\"\ndescription = \"d\"\ncustom = [\"a\", \"b\"]", "body\n"),
			want:    nil,
		},
		{
			name:    "invalid key character",
			content: workflowDoc("name = \"x\"\ndescription = \"d\"\nbad key = \"y\"", "body\n"),
			want:    []string{"invalid key"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeWorkflowFile(t, dir, "wf.md", tt.content)
			_, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "project"}})
			if tt.want == nil {
				if err != nil {
					t.Fatalf("expected success, got: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %v, got nil", tt.want)
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Fatalf("error %q does not contain %q", err.Error(), w)
				}
			}
			if !strings.Contains(err.Error(), path) {
				t.Fatalf("error %q does not mention file path %q", err.Error(), path)
			}
		})
	}
}

func TestLoadWorkflowSkipsNonMarkdown(t *testing.T) {
	dir := t.TempDir()
	writeWorkflowFile(t, dir, "notes.txt", "not a workflow\n")
	writeWorkflowFile(t, dir, "sample.md", workflowDoc(`name = "sample"
description = "d"`, "body\n"))
	sub := filepath.Join(dir, "nested.md")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	specs, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "project"}})
	if err != nil {
		t.Fatalf("LoadWorkflowSpecsFromSources failed: %v", err)
	}
	if len(specs) != 1 || specs[0].Name != "sample" {
		t.Fatalf("got %+v, want only sample", specs)
	}
}

func TestDefaultWorkflowSourcesEnvOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PADDOCK_WORKFLOWS_DIR", dir)
	sources := DefaultWorkflowSources(t.TempDir())
	if len(sources) != 1 || sources[0].Dir != dir || sources[0].Scope != "custom" || !sources[0].Explicit {
		t.Fatalf("unexpected sources: %+v", sources)
	}
}

func TestDefaultWorkflowSourcesProjectAndGlobal(t *testing.T) {
	project := t.TempDir()
	projWorkflows := filepath.Join(project, ".paddock", "workflows")
	if err := os.MkdirAll(projWorkflows, 0o755); err != nil {
		t.Fatal(err)
	}
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("PADDOCK_WORKFLOWS_DIR", "")

	sources := DefaultWorkflowSources(project)
	if len(sources) != 2 {
		t.Fatalf("got %d sources, want 2: %+v", len(sources), sources)
	}
	if sources[0].Dir != projWorkflows || sources[0].Scope != "project" {
		t.Fatalf("unexpected project source: %+v", sources[0])
	}
	wantGlobal := filepath.Join(xdg, "paddock", "workflows")
	if sources[1].Dir != wantGlobal || sources[1].Scope != "global" {
		t.Fatalf("unexpected global source: %+v", sources[1])
	}
}

func TestLoadWorkflowSpecsMissingDir(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")

	// Explicitly requested dirs (--workflows-dir / PADDOCK_WORKFLOWS_DIR)
	// must exist; a missing one is an error rather than an empty listing.
	_, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: missing, Scope: "custom", Explicit: true}})
	if err == nil {
		t.Fatal("expected error for missing explicit workflows dir")
	}
	if !strings.Contains(err.Error(), missing) {
		t.Fatalf("error %q does not mention dir %q", err.Error(), missing)
	}

	// Discovered project/global dirs may legitimately not exist.
	for _, scope := range []string{"project", "global"} {
		specs, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: missing, Scope: scope}})
		if err != nil {
			t.Fatalf("scope %s: unexpected error: %v", scope, err)
		}
		if len(specs) != 0 {
			t.Fatalf("scope %s: got %d specs, want 0", scope, len(specs))
		}
	}
}

func TestDefaultWorkflowSourcesFindsProjectFromNestedCwd(t *testing.T) {
	project := t.TempDir()
	projWorkflows := filepath.Join(project, ".paddock", "workflows")
	if err := os.MkdirAll(filepath.Join(project, "sub", "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(projWorkflows, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PADDOCK_WORKFLOWS_DIR", "")

	sources := DefaultWorkflowSources(filepath.Join(project, "sub", "dir"))
	if len(sources) == 0 || sources[0].Dir != projWorkflows {
		t.Fatalf("expected project workflows dir from nested cwd, got: %+v", sources)
	}
}

func TestDefaultWorkflowSourcesStopsAtGitBoundary(t *testing.T) {
	outside := t.TempDir()
	repo := filepath.Join(outside, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git"), []byte("gitdir: x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PADDOCK_WORKFLOWS_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	sources := DefaultWorkflowSources(filepath.Join(repo, "sub"))
	for _, s := range sources {
		if s.Scope == "project" {
			t.Fatalf("expected no project source across .git boundary, got: %+v", sources)
		}
	}
}

func TestWorkflowSlotContent(t *testing.T) {
	body := "# Sample\n\n" +
		"Shared guidance for all slots.\n\n" +
		"## for: reviewer\n" +
		"Reviewer guidance.\n\n" +
		"```markdown\n" +
		"## for: reviewer\n" +
		"this heading is inside a fence, not a section\n" +
		"```\n\n" +
		"## for: coder\n" +
		"Coder guidance.\n\n" +
		"~~~\n" +
		"## for: ghost\n" +
		"tilde fence content\n" +
		"~~~\n"
	spec := WorkflowSpec{
		Name:  "sample",
		Slots: map[string]string{"reviewer": "reviewer-role", "coder": "coder-role"},
		Body:  body,
		Path:  "/tmp/sample.md",
	}

	role, content, err := WorkflowSlotContent(spec, "reviewer")
	if err != nil {
		t.Fatalf("WorkflowSlotContent failed: %v", err)
	}
	if role != "reviewer-role" {
		t.Fatalf("role = %q, want reviewer-role", role)
	}
	for _, want := range []string{
		"# Sample",
		"Shared guidance for all slots.",
		"## for: reviewer",
		"Reviewer guidance.",
		"```markdown",
		"this heading is inside a fence, not a section",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("content missing %q:\n%s", want, content)
		}
	}
	for _, notWant := range []string{"## for: coder", "Coder guidance.", "## for: ghost", "tilde fence content"} {
		if strings.Contains(content, notWant) {
			t.Fatalf("content should not contain %q:\n%s", notWant, content)
		}
	}

	// The fenced example must survive verbatim, including its fake heading.
	if !strings.Contains(content, "```markdown\n## for: reviewer\nthis heading is inside a fence, not a section\n```") {
		t.Fatalf("fenced block not preserved intact:\n%s", content)
	}
}

func TestWorkflowSlotContentSharedOnly(t *testing.T) {
	spec := WorkflowSpec{
		Name:  "solo",
		Slots: map[string]string{"only": "only-role"},
		Body:  "# Solo\n\nShared only, no sections.\n",
		Path:  "/tmp/solo.md",
	}
	role, content, err := WorkflowSlotContent(spec, "only")
	if err != nil {
		t.Fatalf("WorkflowSlotContent failed: %v", err)
	}
	if role != "only-role" {
		t.Fatalf("role = %q, want only-role", role)
	}
	if content != "# Solo\n\nShared only, no sections." {
		t.Fatalf("content = %q", content)
	}
}

func TestWorkflowSlotContentUndeclaredSlot(t *testing.T) {
	spec := WorkflowSpec{
		Name:  "sample",
		Slots: map[string]string{"reviewer": "reviewer-role"},
		Body:  "shared\n",
		Path:  "/tmp/sample.md",
	}
	_, _, err := WorkflowSlotContent(spec, "undeclared")
	if err == nil {
		t.Fatal("expected error for undeclared slot")
	}
	if !strings.Contains(err.Error(), "undeclared") {
		t.Fatalf("error %q does not mention undeclared slot", err.Error())
	}
}

func TestSplitWorkflowBodyHeadings(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		wantShared  string
		wantSection []workflowSection
	}{
		{
			name:       "no for headings",
			body:       "intro\n\n## Notes\nstill shared\n",
			wantShared: "intro\n\n## Notes\nstill shared\n",
		},
		{
			name:       "h3 for heading is not a section",
			body:       "intro\n\n### for: reviewer\nnot a slot section\n",
			wantShared: "intro\n\n### for: reviewer\nnot a slot section\n",
		},
		{
			name:       "for heading without space after hashes is not a section",
			body:       "intro\n\n##for: reviewer\nnot a slot section\n",
			wantShared: "intro\n\n##for: reviewer\nnot a slot section\n",
		},
		{
			name:       "case sensitive for prefix",
			body:       "intro\n\n## For: reviewer\nnot a slot section\n",
			wantShared: "intro\n\n## For: reviewer\nnot a slot section\n",
		},
		{
			name:       "indented code block heading is not a section",
			body:       "intro\n\n    ## for: reviewer\ncode block\n",
			wantShared: "intro\n\n    ## for: reviewer\ncode block\n",
		},
		{
			name:       "unclosed fence swallows rest of body",
			body:       "intro\n\n```\n## for: reviewer\nnever a section\n",
			wantShared: "intro\n\n```\n## for: reviewer\nnever a section\n",
		},
		{
			name:       "backtick fence info containing backtick is not a fence",
			body:       "intro\n\n```js```\n## for: reviewer\nreal section\n",
			wantShared: "intro\n\n```js```",
			wantSection: []workflowSection{
				{slot: "reviewer", body: "## for: reviewer\nreal section\n"},
			},
		},
		{
			name:       "tilde fence info may contain backticks",
			body:       "intro\n\n~~~`js`~~~\n## for: reviewer\ninside fence\n~~~\nafter\n",
			wantShared: "intro\n\n~~~`js`~~~\n## for: reviewer\ninside fence\n~~~\nafter\n",
		},
		{
			name:       "tilde fence with longer close",
			body:       "~~~info\n## for: x\n~~~~\nafter\n## for: y\nY\n",
			wantShared: "~~~info\n## for: x\n~~~~\nafter",
			wantSection: []workflowSection{
				{slot: "y", body: "## for: y\nY\n"},
			},
		},
		{
			name:       "empty slot heading",
			body:       "intro\n\n## for:\ncontent\n",
			wantShared: "intro\n",
			wantSection: []workflowSection{
				{slot: "", body: "## for:\ncontent\n"},
			},
		},
		{
			name:       "closing hashes stripped from for heading",
			body:       "intro\n\n## for: reviewer ##\ncontent\n",
			wantShared: "intro\n",
			wantSection: []workflowSection{
				{slot: "reviewer", body: "## for: reviewer ##\ncontent\n"},
			},
		},
		{
			name:       "closing hashes with trailing spaces stripped",
			body:       "intro\n\n## for: reviewer ###   \ncontent\n",
			wantShared: "intro\n",
			wantSection: []workflowSection{
				{slot: "reviewer", body: "## for: reviewer ###   \ncontent\n"},
			},
		},
		{
			name:       "hash not preceded by space stays in slot",
			body:       "intro\n\n## for: reviewer#\ncontent\n",
			wantShared: "intro\n",
			wantSection: []workflowSection{
				{slot: "reviewer#", body: "## for: reviewer#\ncontent\n"},
			},
		},
		{
			name:       "for heading with only closing hashes",
			body:       "intro\n\n## for: ##\ncontent\n",
			wantShared: "intro\n",
			wantSection: []workflowSection{
				{slot: "", body: "## for: ##\ncontent\n"},
			},
		},
		{
			name:       "list-nested indented heading stays shared",
			body:       "- Example\n\n  ## for: ghost\n  Example text.\n\n## for: reviewer\nReviewer guidance.\n",
			wantShared: "- Example\n\n  ## for: ghost\n  Example text.\n",
			wantSection: []workflowSection{
				{slot: "reviewer", body: "## for: reviewer\nReviewer guidance.\n"},
			},
		},
		{
			name:       "1-3 space indented headings are not sections",
			body:       "intro\n\n ## for: one\n  ## for: two\n   ## for: three\n",
			wantShared: "intro\n\n ## for: one\n  ## for: two\n   ## for: three\n",
		},
		{
			name:       "multiline HTML comment headings are not sections",
			body:       "intro\n\n<!--\n## for: ghost\n  ## for: coder\n-->\n\n## for: reviewer\nReviewer guidance.\n",
			wantShared: "intro\n\n<!--\n## for: ghost\n  ## for: coder\n-->\n",
			wantSection: []workflowSection{
				{slot: "reviewer", body: "## for: reviewer\nReviewer guidance.\n"},
			},
		},
		{
			name:       "same-line HTML comment does not swallow next heading",
			body:       "intro\n\n<!-- see docs -->\n## for: reviewer\nReviewer guidance.\n",
			wantShared: "intro\n\n<!-- see docs -->",
			wantSection: []workflowSection{
				{slot: "reviewer", body: "## for: reviewer\nReviewer guidance.\n"},
			},
		},
		{
			name:       "unclosed HTML comment swallows rest of body",
			body:       "intro\n\n<!--\n## for: reviewer\nnever a section\n",
			wantShared: "intro\n\n<!--\n## for: reviewer\nnever a section\n",
		},
		{
			name:       "fence markers inside HTML comment stay comment text",
			body:       "intro\n\n<!--\n```\n## for: ghost\n```\n-->\n\n## for: reviewer\nReviewer guidance.\n",
			wantShared: "intro\n\n<!--\n```\n## for: ghost\n```\n-->\n",
			wantSection: []workflowSection{
				{slot: "reviewer", body: "## for: reviewer\nReviewer guidance.\n"},
			},
		},
		{
			name:       "HTML comment markers inside fence stay fence content",
			body:       "intro\n\n```\n<!--\n## for: ghost\n-->\n```\n\n## for: reviewer\nReviewer guidance.\n",
			wantShared: "intro\n\n```\n<!--\n## for: ghost\n-->\n```\n",
			wantSection: []workflowSection{
				{slot: "reviewer", body: "## for: reviewer\nReviewer guidance.\n"},
			},
		},
		{
			name:       "four leading spaces before HTML comment does not open a block",
			body:       "intro\n\n    <!--\n## for: ghost\n-->\n\n## for: reviewer\nReviewer guidance.\n",
			wantShared: "intro\n\n    <!--",
			wantSection: []workflowSection{
				{slot: "ghost", body: "## for: ghost\n-->\n"},
				{slot: "reviewer", body: "## for: reviewer\nReviewer guidance.\n"},
			},
		},
		{
			name:       "leading tab before HTML comment does not open a block",
			body:       "intro\n\n\t<!--\n## for: ghost\n-->\n\n## for: reviewer\nReviewer guidance.\n",
			wantShared: "intro\n\n\t<!--",
			wantSection: []workflowSection{
				{slot: "ghost", body: "## for: ghost\n-->\n"},
				{slot: "reviewer", body: "## for: reviewer\nReviewer guidance.\n"},
			},
		},
		{
			name:       "inline text before HTML comment opener does not open a block",
			body:       "intro\n\ntext <!--\n## for: ghost\n-->\n\n## for: reviewer\nReviewer guidance.\n",
			wantShared: "intro\n\ntext <!--",
			wantSection: []workflowSection{
				{slot: "ghost", body: "## for: ghost\n-->\n"},
				{slot: "reviewer", body: "## for: reviewer\nReviewer guidance.\n"},
			},
		},
		{
			name:       "single-line HTML comment closes on the same line",
			body:       "intro\n\n<!-->\n## for: reviewer\nReviewer guidance.\n",
			wantShared: "intro\n\n<!-->",
			wantSection: []workflowSection{
				{slot: "reviewer", body: "## for: reviewer\nReviewer guidance.\n"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shared, sections := splitWorkflowBody(tt.body)
			if shared != tt.wantShared {
				t.Fatalf("shared = %q, want %q", shared, tt.wantShared)
			}
			if len(sections) != len(tt.wantSection) {
				t.Fatalf("got %d sections %+v, want %d", len(sections), sections, len(tt.wantSection))
			}
			for i, want := range tt.wantSection {
				if sections[i].slot != want.slot || sections[i].body != want.body {
					t.Fatalf("section %d = %+v, want %+v", i, sections[i], want)
				}
			}
		})
	}
}

func TestLoadWorkflowRejectsIndentedForSlotHeading(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		wantLine int
	}{
		{
			name:     "one leading space",
			body:     "shared\n\n ## for: ghost\nghost bits\n",
			wantLine: 3,
		},
		{
			name:     "two leading spaces in list item",
			body:     "- Example\n\n  ## for: ghost\n  Example text.\n",
			wantLine: 3,
		},
		{
			name:     "three leading spaces",
			body:     "shared\n\n   ## for: ghost\nghost bits\n",
			wantLine: 3,
		},
		{
			name:     "first of multiple offenders",
			body:     "shared\n\n  ## for: ghost\nmore\n\n ## for: other\n",
			wantLine: 3,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeWorkflowFile(t, dir, "wf.md", workflowDoc("name = \"wf\"\ndescription = \"d\"", tt.body))
			_, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "project"}})
			if err == nil {
				t.Fatal("expected load error for indented ## for: heading, got nil")
			}
			want := fmt.Sprintf("parse workflow file %s: body line %d: indented ## for: heading is not allowed; start it at column 0", path, tt.wantLine)
			if err.Error() != want {
				t.Fatalf("error = %q, want %q", err.Error(), want)
			}
		})
	}
}

func TestValidateWorkflowRejectsIndentedForSlotHeading(t *testing.T) {
	roles := []RoleSpec{{Name: "reviewer-role"}}
	spec := WorkflowSpec{
		Name:        "sample",
		Description: "d",
		DefaultMode: "fleet",
		Slots:       map[string]string{"reviewer": "reviewer-role"},
		Body:        "shared\n\n  ## for: ghost\nghost bits\n\n ## for: other\nmore\n",
		Path:        "/tmp/sample.md",
	}
	issues := ValidateWorkflow(spec, roles)
	want := []string{
		"body line 3: indented ## for: heading is not allowed; start it at column 0",
		"body line 6: indented ## for: heading is not allowed; start it at column 0",
	}
	if len(issues) != len(want) {
		t.Fatalf("got %d issues %+v, want %d", len(issues), issues, len(want))
	}
	for i, w := range want {
		if issues[i].Message != w {
			t.Fatalf("issue %d message = %q, want %q", i, issues[i].Message, w)
		}
		if issues[i].Workflow != "sample" || issues[i].Path != "/tmp/sample.md" {
			t.Fatalf("issue %d missing workflow/path context: %+v", i, issues[i])
		}
	}
	for _, is := range issues {
		if strings.Contains(is.Message, "undeclared slot") {
			t.Fatalf("unexpected undeclared-slot diagnosis: %+v", is)
		}
	}
}

func TestValidateWorkflowAcceptsHeadingBoundaries(t *testing.T) {
	roles := []RoleSpec{{Name: "reviewer-role"}}
	tests := []struct {
		name string
		body string
	}{
		{
			name: "column 0 heading is a real section",
			body: "shared\n\n## for: reviewer\nreviewer bits\n",
		},
		{
			name: "four-space indented code block stays body text",
			body: "intro\n\n    ## for: reviewer\ncode block\n",
		},
		{
			name: "tab indented line stays body text",
			body: "intro\n\n\t## for: ghost\ncode block\n",
		},
		{
			name: "indented heading inside backtick fence",
			body: "intro\n\n```\n  ## for: ghost\n```\n",
		},
		{
			name: "indented heading inside tilde fence",
			body: "intro\n\n~~~\n   ## for: ghost\n~~~\n",
		},
		{
			name: "headings inside HTML comment",
			body: "intro\n\n<!--\n## for: ghost\n  ## for: ghost\n-->\n",
		},
		{
			name: "one leading space before HTML comment opens an opaque block",
			body: "intro\n\n <!--\n## for: ghost\n-->\n",
		},
		{
			name: "two leading spaces before HTML comment opens an opaque block",
			body: "intro\n\n  <!--\n## for: ghost\n-->\n",
		},
		{
			name: "three leading spaces before HTML comment opens an opaque block",
			body: "intro\n\n   <!--\n## for: ghost\n-->\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := WorkflowSpec{
				Name:        "sample",
				Description: "d",
				DefaultMode: "fleet",
				Slots:       map[string]string{"reviewer": "reviewer-role"},
				Body:        tt.body,
				Path:        "/tmp/sample.md",
			}
			if issues := ValidateWorkflow(spec, roles); len(issues) != 0 {
				t.Fatalf("expected no issues, got: %+v", issues)
			}
		})
	}
}

func TestWorkflowSlotContentHTMLComment(t *testing.T) {
	body := "# Sample\n\n" +
		"Shared guidance.\n\n" +
		"## for: reviewer\n" +
		"Reviewer guidance.\n\n" +
		"<!--\n" +
		"## for: coder\n" +
		"-->\n" +
		"Review the diff.\n\n" +
		"## for: coder\n" +
		"Coder guidance.\n"
	spec := WorkflowSpec{
		Name:  "sample",
		Slots: map[string]string{"reviewer": "reviewer-role", "coder": "coder-role"},
		Body:  body,
		Path:  "/tmp/sample.md",
	}

	role, reviewerContent, err := WorkflowSlotContent(spec, "reviewer")
	if err != nil {
		t.Fatalf("WorkflowSlotContent(reviewer) failed: %v", err)
	}
	if role != "reviewer-role" {
		t.Fatalf("role = %q, want reviewer-role", role)
	}
	for _, want := range []string{"<!--", "## for: coder", "Review the diff."} {
		if !strings.Contains(reviewerContent, want) {
			t.Fatalf("reviewer content missing %q:\n%s", want, reviewerContent)
		}
	}

	_, coderContent, err := WorkflowSlotContent(spec, "coder")
	if err != nil {
		t.Fatalf("WorkflowSlotContent(coder) failed: %v", err)
	}
	if !strings.Contains(coderContent, "Coder guidance.") {
		t.Fatalf("coder content missing real section:\n%s", coderContent)
	}
	for _, notWant := range []string{"<!--", "Review the diff."} {
		if strings.Contains(coderContent, notWant) {
			t.Fatalf("coder content should not contain %q:\n%s", notWant, coderContent)
		}
	}
}

func TestValidateWorkflowValid(t *testing.T) {
	roles := []RoleSpec{{Name: "reviewer-role"}, {Name: "coder-role"}}
	spec := WorkflowSpec{
		Name:        "sample",
		Description: "Sample workflow",
		DefaultMode: "fleet",
		Slots:       map[string]string{"reviewer": "reviewer-role", "coder": "coder-role"},
		Body:        "shared\n\n## for: reviewer\nreviewer bits\n\n## for: coder\ncoder bits\n",
		Path:        "/tmp/sample.md",
	}
	issues := ValidateWorkflow(spec, roles)
	if len(issues) != 0 {
		t.Fatalf("expected no issues, got: %+v", issues)
	}
}

func TestValidateWorkflowDottedSlotKeys(t *testing.T) {
	dir := t.TempDir()
	writeWorkflowFile(t, dir, "dotted.md", workflowDoc(`name = "dotted"
description = "Dotted slot names"
slot_review.api = "reviewer-role"`, "shared\n\n## for: review.api\napi bits\n"))

	specs, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "project"}})
	if err != nil {
		t.Fatalf("LoadWorkflowSpecsFromSources failed: %v", err)
	}
	roles := []RoleSpec{{Name: "reviewer-role"}}
	if issues := ValidateWorkflows(specs, roles); len(issues) != 0 {
		t.Fatalf("expected no issues for dotted slot, got: %+v", issues)
	}

	// A ## for: heading with a dotted name is still undeclared when no
	// matching slot_<dotted> binding exists.
	specs[0].Slots = nil
	issues := ValidateWorkflows(specs, roles)
	if len(issues) != 1 || !strings.Contains(issues[0].Message, `undeclared slot "review.api"`) {
		t.Fatalf("expected undeclared slot issue, got: %+v", issues)
	}
}

func TestValidateWorkflowSwarmModeValid(t *testing.T) {
	spec := WorkflowSpec{
		Name:        "swarm-wf",
		Description: "d",
		DefaultMode: "swarm",
		Path:        "/tmp/swarm.md",
	}
	if issues := ValidateWorkflow(spec, nil); len(issues) != 0 {
		t.Fatalf("expected no issues, got: %+v", issues)
	}
}

func TestValidateWorkflowFailures(t *testing.T) {
	roles := []RoleSpec{{Name: "known-role"}}
	base := WorkflowSpec{
		Name:        "sample",
		Description: "d",
		DefaultMode: "fleet",
		Path:        "/tmp/sample.md",
	}
	tests := []struct {
		name    string
		mutate  func(*WorkflowSpec)
		wantSub []string
	}{
		{
			name:    "missing name",
			mutate:  func(s *WorkflowSpec) { s.Name = "" },
			wantSub: []string{`missing required field "name"`},
		},
		{
			name:    "missing description",
			mutate:  func(s *WorkflowSpec) { s.Description = "  " },
			wantSub: []string{`missing required field "description"`},
		},
		{
			name:    "invalid name uppercase",
			mutate:  func(s *WorkflowSpec) { s.Name = "BadName" },
			wantSub: []string{"invalid workflow name", "BadName"},
		},
		{
			name:    "invalid name leading dot",
			mutate:  func(s *WorkflowSpec) { s.Name = ".hidden" },
			wantSub: []string{"invalid workflow name"},
		},
		{
			name:    "invalid name slash",
			mutate:  func(s *WorkflowSpec) { s.Name = "a/b" },
			wantSub: []string{"invalid workflow name"},
		},
		{
			name:    "invalid name whitespace",
			mutate:  func(s *WorkflowSpec) { s.Name = "a b" },
			wantSub: []string{"invalid workflow name"},
		},
		{
			name:    "invalid name too long",
			mutate:  func(s *WorkflowSpec) { s.Name = strings.Repeat("a", 65) },
			wantSub: []string{"invalid workflow name"},
		},
		{
			name:    "invalid default_mode",
			mutate:  func(s *WorkflowSpec) { s.DefaultMode = "fast" },
			wantSub: []string{`invalid default_mode "fast"`},
		},
		{
			name:    "empty default_mode",
			mutate:  func(s *WorkflowSpec) { s.DefaultMode = "" },
			wantSub: []string{"invalid default_mode"},
		},
		{
			name:    "invalid slot identifier",
			mutate:  func(s *WorkflowSpec) { s.Slots = map[string]string{"Bad Slot": "known-role"} },
			wantSub: []string{`invalid slot identifier "Bad Slot"`},
		},
		{
			name:    "empty slot identifier",
			mutate:  func(s *WorkflowSpec) { s.Slots = map[string]string{"": "known-role"} },
			wantSub: []string{"invalid slot identifier"},
		},
		{
			name:    "unknown bound role",
			mutate:  func(s *WorkflowSpec) { s.Slots = map[string]string{"reviewer": "ghost-role"} },
			wantSub: []string{`slot "reviewer" references unknown role "ghost-role"`},
		},
		{
			name:    "empty role binding",
			mutate:  func(s *WorkflowSpec) { s.Slots = map[string]string{"reviewer": ""} },
			wantSub: []string{`slot "reviewer" has empty role binding`},
		},
		{
			name:    "undeclared for heading",
			mutate:  func(s *WorkflowSpec) { s.Body = "shared\n\n## for: ghost\nghost bits\n" },
			wantSub: []string{`undeclared slot "ghost"`},
		},
		{
			name: "for heading inside fence is ignored",
			mutate: func(s *WorkflowSpec) {
				s.Body = "shared\n\n```\n## for: ghost\ninside fence\n```\n"
			},
			wantSub: nil,
		},
		{
			name: "declared slot heading is fine",
			mutate: func(s *WorkflowSpec) {
				s.Slots = map[string]string{"ghost": "known-role"}
				s.Body = "shared\n\n## for: ghost\nghost bits\n"
			},
			wantSub: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := base
			tt.mutate(&spec)
			issues := ValidateWorkflow(spec, roles)
			if tt.wantSub == nil {
				if len(issues) != 0 {
					t.Fatalf("expected no issues, got: %+v", issues)
				}
				return
			}
			if len(issues) == 0 {
				t.Fatalf("expected issues containing %v, got none", tt.wantSub)
			}
			for _, want := range tt.wantSub {
				found := false
				for _, is := range issues {
					if strings.Contains(is.Message, want) {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("no issue contains %q in %+v", want, issues)
				}
			}
			for _, is := range issues {
				if is.Workflow != WorkflowDisplayName(spec) || is.Path != spec.Path {
					t.Fatalf("issue missing workflow/path context: %+v", is)
				}
			}
		})
	}
}

func TestValidateWorkflowMultipleIssues(t *testing.T) {
	spec := WorkflowSpec{
		Name:        "Bad Name",
		Description: "",
		DefaultMode: "yolo",
		Path:        "/tmp/bad.md",
	}
	issues := ValidateWorkflow(spec, nil)
	if len(issues) != 3 {
		t.Fatalf("got %d issues, want 3: %+v", len(issues), issues)
	}
}

func TestValidateWorkflowsAggregatesAndDisplayName(t *testing.T) {
	valid := WorkflowSpec{
		Name:        "good",
		Description: "d",
		DefaultMode: "fleet",
		Path:        "/tmp/good.md",
	}
	unnamed := WorkflowSpec{
		Description: "d",
		DefaultMode: "fleet",
		Path:        "/tmp/dir/unnamed.md",
	}
	issues := ValidateWorkflows([]WorkflowSpec{valid, unnamed}, nil)
	if len(issues) != 1 {
		t.Fatalf("got %d issues, want 1: %+v", len(issues), issues)
	}
	if issues[0].Workflow != "unnamed" {
		t.Fatalf("Workflow = %q, want filename fallback %q", issues[0].Workflow, "unnamed")
	}
}

func TestWorkflowIdentifierSyntax(t *testing.T) {
	valid := []string{"a", "abc", "a.b", "a_b", "a-b", "0", "0abc", "a" + strings.Repeat("b", 63)}
	invalid := []string{"", "A", "aB", ".a", "-a", "_a", "a b", "a/b", "a:b", strings.Repeat("a", 65)}
	for _, s := range valid {
		if err := ValidateIdentifier(s); err != nil {
			t.Fatalf("ValidateIdentifier(%q) = %v, want nil", s, err)
		}
	}
	for _, s := range invalid {
		if err := ValidateIdentifier(s); err == nil {
			t.Fatalf("ValidateIdentifier(%q) = nil, want error", s)
		}
	}
}

func TestGetWorkflowSpecFromSources(t *testing.T) {
	dir := t.TempDir()
	writeWorkflowFile(t, dir, "alpha.md", workflowDoc(`name = "alpha"
description = "a"`, "alpha body\n"))
	writeWorkflowFile(t, dir, "beta.md", workflowDoc(`name = "beta"
description = "b"`, "beta body\n"))
	sources := []WorkflowSource{{Dir: dir, Scope: "custom"}}

	spec, err := GetWorkflowSpecFromSources(sources, "beta")
	if err != nil {
		t.Fatalf("GetWorkflowSpecFromSources failed: %v", err)
	}
	if spec.Name != "beta" || spec.Scope != "custom" {
		t.Fatalf("unexpected spec: %+v", spec)
	}
	if _, err := GetWorkflowSpecFromSources(sources, "ghost"); err == nil {
		t.Fatal("expected error for unknown workflow")
	}
}

func TestWorkflowGateParseDeclarations(t *testing.T) {
	dir := t.TempDir()
	writeWorkflowFile(t, dir, "gated.md", workflowDoc(`name = "gated"
description = "Gated workflow"
slot_reviewer = "reviewer-role"
gate_integrate = ["reviewer-role:pass"]
gate_push = ["reviewer-role:pass", "tech-lead:pass"]
gate_empty = []`, "# Gated\n"))
	writeWorkflowFile(t, dir, "ungated.md", workflowDoc(`name = "ungated"
description = "No gates"`, "# Ungated\n"))

	specs, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "project"}})
	if err != nil {
		t.Fatalf("LoadWorkflowSpecsFromSources failed: %v", err)
	}
	if len(specs) != 2 {
		t.Fatalf("got %d specs, want 2", len(specs))
	}
	// Sorted by name: gated < ungated.
	gated := specs[0]
	wantGates := map[string][]string{
		"integrate": {"reviewer-role:pass"},
		"push":      {"reviewer-role:pass", "tech-lead:pass"},
		"empty":     {},
	}
	for name, want := range wantGates {
		got, ok := gated.Gates[name]
		if !ok {
			t.Fatalf("Gates missing %q: %v", name, gated.Gates)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("Gates[%q] = %v, want %v", name, got, want)
		}
	}
	// A declared empty array must stay non-nil so it JSON-encodes as [] and
	// ValidateWorkflow can still reject it via len(entries) == 0.
	if gated.Gates["empty"] == nil {
		t.Fatal("Gates[\"empty\"] is nil, want non-nil empty slice")
	}
	if len(gated.Gates) != len(wantGates) {
		t.Fatalf("Gates = %v, want %v", gated.Gates, wantGates)
	}

	ungated := specs[1]
	if ungated.Gates != nil {
		t.Fatalf("Gates = %v, want nil for workflow without gate_ keys", ungated.Gates)
	}
}

func TestWorkflowGateFrontmatterTypeError(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []string
	}{
		{
			name: "gate value as plain string",
			content: workflowDoc(`name = "x"
description = "d"
gate_review = "reviewer:pass"`, "body\n"),
			want: []string{`key "gate_review" expects string array`},
		},
		{
			name: "gate value as multiline string",
			content: workflowDoc(`name = "x"
description = "d"
gate_review = """reviewer:pass"""`, "body\n"),
			want: []string{`key "gate_review" expects string array`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeWorkflowFile(t, dir, "wf.md", tt.content)
			_, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "project"}})
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Fatalf("error %q does not contain %q", err.Error(), w)
				}
			}
			if !strings.Contains(err.Error(), path) {
				t.Fatalf("error %q does not mention file path %q", err.Error(), path)
			}
		})
	}
}

func TestWorkflowGateValidateFailures(t *testing.T) {
	roles := []RoleSpec{{Name: "reviewer"}, {Name: "tech-lead"}, {Name: "a:b"}}
	base := WorkflowSpec{
		Name:        "gated",
		Description: "d",
		DefaultMode: "fleet",
		Path:        "/tmp/gated.md",
	}
	tests := []struct {
		name    string
		gates   map[string][]string
		wantSub []string
	}{
		{
			name:  "valid gates",
			gates: map[string][]string{"integrate": {"reviewer:pass"}, "push": {"reviewer:pass", "tech-lead:pass"}},
		},
		{
			name:  "role name containing colon splits on last colon",
			gates: map[string][]string{"g": {"a:b:pass"}},
		},
		{
			name:    "empty gate array",
			gates:   map[string][]string{"empty": {}},
			wantSub: []string{`gate "empty" must declare at least one requirement`},
		},
		{
			name:    "nil gate slice",
			gates:   map[string][]string{"empty": nil},
			wantSub: []string{`gate "empty" must declare at least one requirement`},
		},
		{
			name:    "duplicate requirement",
			gates:   map[string][]string{"g": {"reviewer:pass", "reviewer:pass"}},
			wantSub: []string{`gate "g" has duplicate requirement "reviewer:pass"`},
		},
		{
			name:    "invalid gate name uppercase",
			gates:   map[string][]string{"BadGate": {"reviewer:pass"}},
			wantSub: []string{`invalid gate name "BadGate"`},
		},
		{
			name:    "invalid gate name leading dot",
			gates:   map[string][]string{".hidden": {"reviewer:pass"}},
			wantSub: []string{`invalid gate name ".hidden"`},
		},
		{
			name:    "invalid gate name empty",
			gates:   map[string][]string{"": {"reviewer:pass"}},
			wantSub: []string{"invalid gate name"},
		},
		{
			name:    "invalid gate name too long",
			gates:   map[string][]string{strings.Repeat("a", 65): {"reviewer:pass"}},
			wantSub: []string{"invalid gate name"},
		},
		{
			name:    "unknown role",
			gates:   map[string][]string{"g": {"ghost:pass"}},
			wantSub: []string{`gate "g" requirement "ghost:pass" references unknown role "ghost"`},
		},
		{
			name:    "non-pass result",
			gates:   map[string][]string{"g": {"reviewer:fail"}},
			wantSub: []string{`gate "g" requirement "reviewer:fail" has unsupported result "fail"`},
		},
		{
			name:    "colon role with non-pass result",
			gates:   map[string][]string{"g": {"a:b:fail"}},
			wantSub: []string{`unsupported result "fail"`},
		},
		{
			name:    "malformed missing colon",
			gates:   map[string][]string{"g": {"reviewer"}},
			wantSub: []string{`gate "g" has malformed requirement "reviewer"`},
		},
		{
			name:    "malformed empty role",
			gates:   map[string][]string{"g": {":pass"}},
			wantSub: []string{`gate "g" has malformed requirement ":pass"`},
		},
		{
			name:    "malformed empty result",
			gates:   map[string][]string{"g": {"reviewer:"}},
			wantSub: []string{`gate "g" has malformed requirement "reviewer:"`},
		},
		{
			name:    "malformed empty entry",
			gates:   map[string][]string{"g": {""}},
			wantSub: []string{`gate "g" has malformed requirement ""`},
		},
		{
			name: "issues across multiple gates stay attributed",
			gates: map[string][]string{
				"aaa": {"ghost:pass"},
				"zzz": {"reviewer:fail", "reviewer:fail"},
			},
			wantSub: []string{
				`gate "aaa" requirement "ghost:pass" references unknown role`,
				`gate "zzz" has duplicate requirement "reviewer:fail"`,
				`gate "zzz" requirement "reviewer:fail" has unsupported result "fail"`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := base
			spec.Gates = tt.gates
			issues := ValidateWorkflow(spec, roles)
			if tt.wantSub == nil {
				if len(issues) != 0 {
					t.Fatalf("expected no issues, got: %+v", issues)
				}
				return
			}
			if len(issues) == 0 {
				t.Fatalf("expected issues containing %v, got none", tt.wantSub)
			}
			for _, want := range tt.wantSub {
				found := false
				for _, is := range issues {
					if strings.Contains(is.Message, want) {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("no issue contains %q in %+v", want, issues)
				}
			}
			for _, is := range issues {
				if is.Workflow != WorkflowDisplayName(spec) || is.Path != spec.Path {
					t.Fatalf("issue missing workflow/path context: %+v", is)
				}
			}
		})
	}
}

func TestWorkflowGateEndToEndFile(t *testing.T) {
	dir := t.TempDir()
	writeWorkflowFile(t, dir, "gated.md", workflowDoc(`name = "gated"
description = "Gated workflow"
gate_integrate = ["reviewer:pass", "tech-lead:pass"]`, "body\n"))

	specs, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "project"}})
	if err != nil {
		t.Fatalf("LoadWorkflowSpecsFromSources failed: %v", err)
	}
	roles := []RoleSpec{{Name: "reviewer"}, {Name: "tech-lead"}}
	if issues := ValidateWorkflows(specs, roles); len(issues) != 0 {
		t.Fatalf("expected no issues, got: %+v", issues)
	}

	// Same file with an unknown role fails validation end to end.
	writeWorkflowFile(t, dir, "gated.md", workflowDoc(`name = "gated"
description = "Gated workflow"
gate_integrate = ["ghost:pass"]`, "body\n"))
	specs, err = LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "project"}})
	if err != nil {
		t.Fatalf("LoadWorkflowSpecsFromSources failed: %v", err)
	}
	issues := ValidateWorkflows(specs, roles)
	if len(issues) != 1 || !strings.Contains(issues[0].Message, `unknown role "ghost"`) {
		t.Fatalf("expected unknown role issue, got: %+v", issues)
	}
}

func TestLoadWorkflowSpecsSortedByName(t *testing.T) {
	dir := t.TempDir()
	writeWorkflowFile(t, dir, "zeta.md", workflowDoc(`name = "zeta"
description = "z"`, "z\n"))
	writeWorkflowFile(t, dir, "alpha.md", workflowDoc(`name = "alpha"
description = "a"`, "a\n"))

	specs, err := LoadWorkflowSpecsFromSources([]WorkflowSource{{Dir: dir, Scope: "custom"}})
	if err != nil {
		t.Fatalf("LoadWorkflowSpecsFromSources failed: %v", err)
	}
	names := []string{specs[0].Name, specs[1].Name}
	if !slices.Equal(names, []string{"alpha", "zeta"}) {
		t.Fatalf("names = %v, want [alpha zeta]", names)
	}
}
