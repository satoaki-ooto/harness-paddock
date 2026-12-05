package paddock

import (
	"os"
	"path/filepath"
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
