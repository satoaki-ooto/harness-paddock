package paddock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type RoleSpec struct {
	Name         string `json:"name"`
	Scope        string `json:"scope,omitempty"`
	Description  string `json:"description"`
	DefaultKind  string `json:"default_kind,omitempty"`
	Model        string `json:"model,omitempty"`
	Effort       string `json:"effort,omitempty"`
	Instructions string `json:"instructions,omitempty"`
	Path         string `json:"path"`
}

type RoleSource struct {
	Dir   string
	Scope string
}

func DefaultRoleSources(cwd string) []RoleSource {
	if d := os.Getenv("PADDOCK_ROLES_DIR"); d != "" {
		return []RoleSource{{Dir: d, Scope: "custom"}}
	}
	var sources []RoleSource
	if proj := findProjectRolesDir(cwd); proj != "" {
		sources = append(sources, RoleSource{Dir: proj, Scope: "project"})
	}
	if global := globalRolesDir(); global != "" {
		sources = append(sources, RoleSource{Dir: global, Scope: "global"})
	}
	return sources
}

func LoadRoleSpecsFromSources(sources []RoleSource) ([]RoleSpec, error) {
	seen := make(map[string]bool)
	var merged []RoleSpec
	for _, src := range sources {
		specs, err := loadRoleDir(src.Dir, src.Scope)
		if err != nil {
			return nil, err
		}
		for _, s := range specs {
			if seen[s.Name] {
				continue
			}
			seen[s.Name] = true
			merged = append(merged, s)
		}
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].Name < merged[j].Name })
	return merged, nil
}

func GetRoleSpecFromSources(sources []RoleSource, name string) (RoleSpec, error) {
	specs, err := LoadRoleSpecsFromSources(sources)
	if err != nil {
		return RoleSpec{}, err
	}
	for _, s := range specs {
		if s.Name == name {
			return s, nil
		}
	}
	return RoleSpec{}, fmt.Errorf("role %q not found", name)
}

func findProjectRolesDir(start string) string {
	if start == "" {
		return ""
	}
	dir, err := filepath.Abs(start)
	if err != nil {
		return ""
	}
	for {
		candidate := filepath.Join(dir, ".paddock", "roles")
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func globalRolesDir() string {
	if cfg := os.Getenv("XDG_CONFIG_HOME"); cfg != "" {
		return filepath.Join(cfg, "paddock", "roles")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "paddock", "roles")
}

func loadRoleDir(dir, scope string) ([]RoleSpec, error) {
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read roles dir %s: %w", dir, err)
	}
	var specs []RoleSpec
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".toml" {
			continue
		}
		spec, err := loadRoleFile(filepath.Join(dir, entry.Name()), scope)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func loadRoleFile(path, scope string) (RoleSpec, error) {
	absPath, err := filepath.Abs(path)
	if err == nil {
		path = absPath
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return RoleSpec{}, fmt.Errorf("read role file %s: %w", path, err)
	}
	kv, err := parseFlatTOML(string(data))
	if err != nil {
		return RoleSpec{}, fmt.Errorf("parse role file %s: %w", path, err)
	}
	name := kv["name"]
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(path), ".toml")
	}
	return RoleSpec{
		Name:         name,
		Scope:        scope,
		Description:  kv["description"],
		DefaultKind:  kv["default_kind"],
		Model:        kv["model"],
		Effort:       kv["effort"],
		Instructions: kv["instructions"],
		Path:         path,
	}, nil
}

// deliberate: supports flat TOML string and multiline basic string keys without external deps.
// Switch to a full TOML parser if nested tables or arrays are added later.
func parseFlatTOML(src string) (map[string]string, error) {
	kv := make(map[string]string)
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, val, nextIdx, err := parseTOMLEntry(lines, i)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		kv[key] = val
		i = nextIdx
	}
	return kv, nil
}

func parseTOMLEntry(lines []string, idx int) (string, string, int, error) {
	key, rawVal, ok := strings.Cut(lines[idx], "=")
	if !ok {
		return "", "", idx, fmt.Errorf("expected key = value")
	}
	key = strings.TrimSpace(key)
	rawVal = strings.TrimSpace(rawVal)
	if strings.HasPrefix(rawVal, `"""`) {
		val, endIdx, err := parseMultilineString(lines, idx, rawVal[3:])
		return key, val, endIdx, err
	}
	val, err := parseInlineString(rawVal)
	return key, val, idx, err
}

func parseInlineString(raw string) (string, error) {
	if strings.HasPrefix(raw, `"`) {
		end := findClosingQuote(raw)
		if end < 0 {
			return "", fmt.Errorf("unterminated string")
		}
		return strconv.Unquote(raw[:end+1])
	}
	return "", fmt.Errorf("expected quoted string value, got %q", raw)
}

func findClosingQuote(s string) int {
	escaped := false
	for i := 1; i < len(s); i++ {
		if escaped {
			escaped = false
			continue
		}
		if s[i] == '\\' {
			escaped = true
			continue
		}
		if s[i] == '"' {
			return i
		}
	}
	return -1
}

func parseMultilineString(lines []string, startIdx int, firstRest string) (string, int, error) {
	if before, _, ok := strings.Cut(firstRest, `"""`); ok {
		return before, startIdx, nil
	}
	var buf []string
	if firstRest != "" {
		buf = append(buf, firstRest)
	}
	for i := startIdx + 1; i < len(lines); i++ {
		if before, _, ok := strings.Cut(lines[i], `"""`); ok {
			if before != "" {
				buf = append(buf, before)
			}
			return strings.Join(buf, "\n"), i, nil
		}
		buf = append(buf, lines[i])
	}
	return "", startIdx, fmt.Errorf("unterminated multiline string")
}
