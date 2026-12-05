package paddock

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestResolveSkillDirs(t *testing.T) {
	home := "/home/tester"

	got, err := ResolveSkillDirs(home, "claude", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"/home/tester/.claude/skills/paddock"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	got, err = ResolveSkillDirs(home, "claude,agy,devin", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want = []string{
		"/home/tester/.claude/skills/paddock",
		"/home/tester/.gemini/config/skills/paddock",
		"/home/tester/.config/devin/skills/paddock",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	if _, err := ResolveSkillDirs(home, "claude", "/tmp/custom"); err == nil {
		t.Fatal("expected error when combining --dir and --agent")
	}
	if _, err := ResolveSkillDirs(home, "unknown-agent", ""); err == nil {
		t.Fatal("expected error for unknown --agent")
	}
}

func TestSkillInstallAndUninstall(t *testing.T) {
	if len(EmbeddedSkill()) == 0 {
		t.Fatal("embedded SKILL.md is empty")
	}
	dir := filepath.Join(t.TempDir(), "paddock")

	path, err := InstallSkill(dir)
	if err != nil {
		t.Fatalf("InstallSkill failed: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read installed SKILL.md: %v", err)
	}
	if !bytes.Equal(got, EmbeddedSkill()) {
		t.Fatal("installed SKILL.md content mismatch")
	}

	if _, err := UninstallSkill(dir); err != nil {
		t.Fatalf("UninstallSkill failed: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be removed", path)
	}
	if _, err := UninstallSkill(dir); err == nil {
		t.Fatal("expected error when uninstalling missing skill")
	}
}
