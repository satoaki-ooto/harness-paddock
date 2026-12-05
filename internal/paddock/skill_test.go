package paddock

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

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
