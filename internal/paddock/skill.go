package paddock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"paddock/skills"
)

var agentSkillRelDirs = map[string][]string{
	"agents": {".agents", "skills", "paddock"},
	"claude": {".claude", "skills", "paddock"},
	"agy":    {".gemini", "config", "skills", "paddock"},
	"devin":  {".config", "devin", "skills", "paddock"},
	"droid":  {".factory", "skills", "paddock"},
	"pi":     {".pi", "agent", "skills", "paddock"},
	"pig":    {".config", "pig", "agent", "skills", "paddock"},
	"octet":  {".config", "octet", "skills", "paddock"},
}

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
	return filepath.Join(append([]string{home}, agentSkillRelDirs["agents"]...)...)
}

func ResolveSkillDirs(home, agentSpec, explicitDir string) ([]string, error) {
	if explicitDir != "" && agentSpec != "" {
		return nil, errors.New("cannot combine --dir and --agent")
	}
	if explicitDir != "" {
		return []string{explicitDir}, nil
	}
	if agentSpec == "" {
		if d := os.Getenv("PADDOCK_SKILL_DIR"); d != "" {
			return []string{d}, nil
		}
		return []string{filepath.Join(append([]string{home}, agentSkillRelDirs["agents"]...)...)}, nil
	}
	return resolveAgentSkillDirs(home, agentSpec)
}

func resolveAgentSkillDirs(home, agentSpec string) ([]string, error) {
	if home == "" {
		return nil, errors.New("cannot resolve home directory for --agent")
	}
	seen := make(map[string]bool)
	var dirs []string
	for _, raw := range strings.Split(agentSpec, ",") {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		rel, ok := agentSkillRelDirs[name]
		if !ok {
			return nil, fmt.Errorf("unsupported --agent %q (supported: agents, claude, agy, devin, droid, pi, pig, octet)", name)
		}
		full := filepath.Join(append([]string{home}, rel...)...)
		if !seen[full] {
			seen[full] = true
			dirs = append(dirs, full)
		}
	}
	if len(dirs) == 0 {
		return nil, errors.New("--agent value is empty")
	}
	return dirs, nil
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
