package paddock

import (
	"path/filepath"
	"testing"
)

func TestStateSaveLoadSetUnset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "paddock", "state.json")

	st, err := LoadState(path)
	if err != nil {
		t.Fatalf("LoadState on missing file failed: %v", err)
	}

	SetRole(&st, "w1Q:p1", RoleMeta{Role: "researcher", Purpose: "investigate"})
	SetRole(&st, "devin-reviewer", RoleMeta{Role: "reviewer"})

	if err := SaveState(path, st); err != nil {
		t.Fatalf("SaveState failed: %v", err)
	}

	loaded, err := LoadState(path)
	if err != nil {
		t.Fatalf("LoadState failed: %v", err)
	}
	if loaded.ByPaneID["w1Q:p1"].Role != "researcher" || loaded.ByPaneID["w1Q:p1"].Purpose != "investigate" {
		t.Fatalf("unexpected pane role: %+v", loaded.ByPaneID["w1Q:p1"])
	}
	if loaded.ByAgentName["devin-reviewer"].Role != "reviewer" {
		t.Fatalf("unexpected agent role: %+v", loaded.ByAgentName["devin-reviewer"])
	}

	if !UnsetRole(&loaded, "w1Q:p1") {
		t.Fatal("expected UnsetRole to remove w1Q:p1")
	}
	if UnsetRole(&loaded, "w1Q:p1") {
		t.Fatal("expected second UnsetRole to return false")
	}
}
