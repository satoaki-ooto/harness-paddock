package paddock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

type RoleSpec struct {
	Name         string   `json:"name"`
	Scope        string   `json:"scope,omitempty"`
	Description  string   `json:"description"`
	DefaultKind  string   `json:"default_kind,omitempty"`
	Model        string   `json:"model,omitempty"`
	Effort       string   `json:"effort,omitempty"`
	ExtraArgs    []string `json:"extra_args,omitempty"`
	Instructions string   `json:"instructions,omitempty"`
	Path         string   `json:"path"`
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
	kv, err := parseRoleTOML(string(data))
	if err != nil {
		return RoleSpec{}, fmt.Errorf("parse role file %s: %w", path, err)
	}
	if err := validateRoleValues(kv); err != nil {
		return RoleSpec{}, fmt.Errorf("parse role file %s: %w", path, err)
	}
	str := func(key string) string {
		if v, ok := kv[key]; ok && v.kind == tomlString {
			return v.str
		}
		return ""
	}
	list := func(key string) []string {
		if v, ok := kv[key]; ok && v.kind == tomlStringArray {
			return v.list
		}
		return nil
	}
	name := str("name")
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(path), ".toml")
	}
	return RoleSpec{
		Name:         name,
		Scope:        scope,
		Description:  str("description"),
		DefaultKind:  str("default_kind"),
		Model:        str("model"),
		Effort:       str("effort"),
		ExtraArgs:    list("extra_args"),
		Instructions: str("instructions"),
		Path:         path,
	}, nil
}

func validateRoleValues(kv map[string]tomlValue) error {
	for _, key := range []string{"name", "description", "default_kind", "model", "effort", "instructions"} {
		if v, ok := kv[key]; ok && v.kind != tomlString {
			return fmt.Errorf("line %d: key %q expects string", v.line, key)
		}
	}
	v, ok := kv["extra_args"]
	if !ok {
		return nil
	}
	if v.kind != tomlStringArray {
		return fmt.Errorf("line %d: key %q expects string array", v.line, "extra_args")
	}
	if len(v.list) > 0 && strings.TrimSpace(kv["default_kind"].str) == "" {
		return fmt.Errorf("line %d: extra_args requires default_kind to be set", v.line)
	}
	return nil
}

type tomlValueKind int

const (
	tomlString tomlValueKind = iota
	tomlStringArray
)

type tomlValue struct {
	kind tomlValueKind
	str  string
	list []string
	line int // 1-based line number of the key
}

// deliberate: flat TOML only, no external deps — string values ("..." and
// """...""") plus string arrays ([...] of "..." elements). The two string
// forms differ: "..." unescapes via strconv.Unquote while """...""" joins raw
// lines. Switch to a full TOML parser if nested tables, other TOML types, or
// spec-exact semantics are needed.
func parseRoleTOML(src string) (map[string]tomlValue, error) {
	kv := make(map[string]tomlValue)
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, val, nextIdx, err := parseTOMLEntry(lines, i)
		if err != nil {
			return nil, err
		}
		if _, dup := kv[key]; dup {
			return nil, fmt.Errorf("line %d: duplicate key %q", val.line, key)
		}
		kv[key] = val
		i = nextIdx
	}
	return kv, nil
}

func parseTOMLEntry(lines []string, idx int) (string, tomlValue, int, error) {
	key, rawVal, ok := strings.Cut(lines[idx], "=")
	if !ok {
		return "", tomlValue{}, idx, fmt.Errorf("line %d: expected key = value", idx+1)
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return "", tomlValue{}, idx, fmt.Errorf("line %d: empty key", idx+1)
	}
	if !isBareKey(key) {
		return "", tomlValue{}, idx, fmt.Errorf("line %d: invalid key %q (only bare keys [A-Za-z0-9_-] are supported)", idx+1, key)
	}
	val, nextIdx, err := parseTOMLValue(lines, idx, strings.TrimSpace(rawVal))
	if err != nil {
		return "", tomlValue{}, idx, err
	}
	return key, val, nextIdx, nil
}

// isBareKey reports whether s consists solely of [A-Za-z0-9_-], the only
// characters TOML allows in a bare key. Quoted or dotted keys would otherwise
// be stored under a different name and silently ignored as unknown keys.
func isBareKey(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '_' && c != '-' &&
			(c < '0' || c > '9') &&
			(c < 'A' || c > 'Z') &&
			(c < 'a' || c > 'z') {
			return false
		}
	}
	return true
}

func parseTOMLValue(lines []string, idx int, rawVal string) (tomlValue, int, error) {
	val := tomlValue{line: idx + 1}
	endIdx := idx
	var err error
	switch {
	case strings.HasPrefix(rawVal, `"""`):
		val.str, endIdx, err = parseMultilineString(lines, idx, rawVal[3:])
		val.kind = tomlString
	case strings.HasPrefix(rawVal, "["):
		val.list, endIdx, err = parseStringArray(lines, idx, rawVal[1:])
		val.kind = tomlStringArray
	case strings.HasPrefix(rawVal, `"`):
		val.str, err = parseInlineString(rawVal, idx+1)
		val.kind = tomlString
	default:
		err = fmt.Errorf("line %d: expected string or array value, got %q", idx+1, rawVal)
	}
	if err != nil {
		return tomlValue{}, idx, err
	}
	return val, endIdx, nil
}

func parseInlineString(raw string, lineNo int) (string, error) {
	s, n, err := parseBasicString(raw, lineNo)
	if err != nil {
		return "", err
	}
	if err := checkLineTrailing(raw[n:], lineNo); err != nil {
		return "", err
	}
	return s, nil
}

func parseBasicString(s string, lineNo int) (string, int, error) {
	end := findClosingQuote(s)
	if end < 0 {
		return "", 0, fmt.Errorf("line %d: unterminated string", lineNo)
	}
	v, err := strconv.Unquote(s[:end+1])
	if err != nil {
		return "", 0, fmt.Errorf("line %d: invalid string %s: %w", lineNo, s[:end+1], err)
	}
	return v, end + 1, nil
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

func checkLineTrailing(s string, lineNo int) error {
	rest := strings.TrimSpace(s)
	if rest == "" || strings.HasPrefix(rest, "#") {
		return nil
	}
	return fmt.Errorf("line %d: unexpected trailing token %q", lineNo, rest)
}

func parseMultilineString(lines []string, startIdx int, firstRest string) (string, int, error) {
	content, ok, err := findMultilineClose(firstRest, startIdx+1)
	if err != nil {
		return "", startIdx, err
	}
	if ok {
		return content, startIdx, nil
	}
	var buf []string
	if firstRest != "" {
		buf = append(buf, firstRest)
	}
	for i := startIdx + 1; i < len(lines); i++ {
		content, ok, err := findMultilineClose(lines[i], i+1)
		if err != nil {
			return "", i, err
		}
		if !ok {
			buf = append(buf, lines[i])
			continue
		}
		if content != "" {
			buf = append(buf, content)
		}
		return strings.Join(buf, "\n"), i, nil
	}
	return "", startIdx, fmt.Errorf("line %d: unterminated multiline string", startIdx+1)
}

// findMultilineClose reports whether s holds the closing """ delimiter and
// returns the content before it. TOML allows 1-2 literal quotes just inside
// the close, so the delimiter is the last 3 quotes of a run of 3-5; a longer
// run is invalid. Only whitespace or a comment may follow the delimiter.
func findMultilineClose(s string, lineNo int) (string, bool, error) {
	i := strings.Index(s, `"""`)
	if i < 0 {
		return "", false, nil
	}
	n := 3
	for i+n < len(s) && s[i+n] == '"' {
		n++
	}
	if n > 5 {
		return "", false, fmt.Errorf("line %d: too many consecutive quotes in multiline string", lineNo)
	}
	if err := checkLineTrailing(s[i+n:], lineNo); err != nil {
		return "", false, err
	}
	return s[:i+n-3], true, nil
}

// deliberate: line-oriented state machine; kept branchy so every error can
// report the exact 1-based line of the offending token without a token buffer.
func parseStringArray(lines []string, startIdx int, firstRest string) ([]string, int, error) {
	var elems []string
	expectElem := true
	rest := firstRest
	for i := startIdx; i < len(lines); i++ {
		lineNo := i + 1
		if i > startIdx {
			rest = lines[i]
		}
		for {
			rest = strings.TrimLeftFunc(rest, unicode.IsSpace)
			if rest == "" || rest[0] == '#' {
				break
			}
			if rest[0] == ']' {
				return elems, i, checkLineTrailing(rest[1:], lineNo)
			}
			if rest[0] == ',' {
				if expectElem {
					return nil, i, fmt.Errorf("line %d: unexpected ',' in array", lineNo)
				}
				expectElem = true
				rest = rest[1:]
				continue
			}
			if !expectElem {
				return nil, i, fmt.Errorf("line %d: expected ',' or ']' in array", lineNo)
			}
			elem, remaining, err := parseArrayElement(rest, lineNo)
			if err != nil {
				return nil, i, err
			}
			elems = append(elems, elem)
			rest = remaining
			expectElem = false
		}
	}
	return nil, startIdx, fmt.Errorf("line %d: unterminated array", startIdx+1)
}

func parseArrayElement(rest string, lineNo int) (string, string, error) {
	switch rest[0] {
	case '"':
		if strings.HasPrefix(rest, `"""`) {
			return "", "", fmt.Errorf("line %d: multiline strings are not allowed in arrays", lineNo)
		}
		s, n, err := parseBasicString(rest, lineNo)
		if err != nil {
			return "", "", err
		}
		return s, rest[n:], nil
	case '\'':
		return "", "", fmt.Errorf("line %d: single-quoted strings are not supported", lineNo)
	default:
		return "", "", fmt.Errorf("line %d: expected string element in array", lineNo)
	}
}
