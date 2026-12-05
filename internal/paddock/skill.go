package paddock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"paddock/skills"
)

func EmbeddedSkill() []byte {
	return skills.PaddockSkill
}

func DefaultSkillDir() string {
	if d := os.Getenv("PADDOCK_SKILL_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".agents", "skills", "paddock")
}

func InstallSkill(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("skill directory is empty")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create skill dir %s: %w", dir, err)
	}
	target := filepath.Join(dir, "SKILL.md")
	if err := writeFileAtomic(dir, target, EmbeddedSkill()); err != nil {
		return "", err
	}
	return target, nil
}

func UninstallSkill(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("skill directory is empty")
	}
	target := filepath.Join(dir, "SKILL.md")
	if err := os.Remove(target); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("skill not installed at %s", target)
		}
		return "", fmt.Errorf("remove %s: %w", target, err)
	}
	_ = os.Remove(dir)
	return target, nil
}
