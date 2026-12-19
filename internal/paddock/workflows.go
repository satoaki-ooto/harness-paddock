package paddock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type WorkflowSpec struct {
	Name        string              `json:"name"`
	Scope       string              `json:"scope,omitempty"`
	Description string              `json:"description"`
	DefaultMode string              `json:"default_mode"`
	Version     string              `json:"version,omitempty"`
	Slots       map[string]string   `json:"slots,omitempty"`
	Gates       map[string][]string `json:"gates,omitempty"`
	Body        string              `json:"body"`
	Path        string              `json:"path"`
}

type WorkflowSource struct {
	Dir   string
	Scope string
	// Explicit marks user-specified dirs (--workflows-dir /
	// PADDOCK_WORKFLOWS_DIR): a missing dir is an error, while discovered
	// project/global dirs may legitimately not exist.
	Explicit bool
}

type WorkflowIssue struct {
	Workflow string `json:"workflow"`
	Path     string `json:"path"`
	Message  string `json:"message"`
}

func DefaultWorkflowSources(cwd string) []WorkflowSource {
	if d := os.Getenv("PADDOCK_WORKFLOWS_DIR"); d != "" {
		return []WorkflowSource{{Dir: d, Scope: "custom", Explicit: true}}
	}
	var sources []WorkflowSource
	if proj := findProjectWorkflowsDir(cwd); proj != "" {
		sources = append(sources, WorkflowSource{Dir: proj, Scope: "project"})
	}
	if global := globalWorkflowsDir(); global != "" {
		sources = append(sources, WorkflowSource{Dir: global, Scope: "global"})
	}
	return sources
}

func LoadWorkflowSpecsFromSources(sources []WorkflowSource) ([]WorkflowSpec, error) {
	seen := make(map[string]bool)
	var merged []WorkflowSpec
	for _, src := range sources {
		specs, err := loadWorkflowDir(src)
		if err != nil {
			return nil, err
		}
		for _, s := range specs {
			if s.Name != "" {
				if seen[s.Name] {
					continue
				}
				seen[s.Name] = true
			}
			merged = append(merged, s)
		}
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].Name < merged[j].Name })
	return merged, nil
}

func GetWorkflowSpecFromSources(sources []WorkflowSource, name string) (WorkflowSpec, error) {
	specs, err := LoadWorkflowSpecsFromSources(sources)
	if err != nil {
		return WorkflowSpec{}, err
	}
	for _, s := range specs {
		if s.Name == name {
			return s, nil
		}
	}
	return WorkflowSpec{}, fmt.Errorf("workflow %q not found", name)
}

func findProjectWorkflowsDir(start string) string {
	if start == "" {
		return ""
	}
	dir, err := filepath.Abs(start)
	if err != nil {
		return ""
	}
	for {
		candidate := filepath.Join(dir, ".paddock", "workflows")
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

func globalWorkflowsDir() string {
	if cfg := os.Getenv("XDG_CONFIG_HOME"); cfg != "" {
		return filepath.Join(cfg, "paddock", "workflows")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "paddock", "workflows")
}

func loadWorkflowDir(src WorkflowSource) ([]WorkflowSpec, error) {
	if src.Dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(src.Dir)
	if errors.Is(err, os.ErrNotExist) {
		if src.Explicit {
			return nil, fmt.Errorf("workflows dir %s does not exist", src.Dir)
		}
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read workflows dir %s: %w", src.Dir, err)
	}
	var specs []WorkflowSpec
	seen := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".md" {
			continue
		}
		spec, err := loadWorkflowFile(filepath.Join(src.Dir, entry.Name()), src.Scope)
		if err != nil {
			return nil, err
		}
		// Within one scope there is no precedence story, so a repeated
		// frontmatter name is an authoring error rather than a silent
		// first-wins like the cross-scope merge below.
		if spec.Name != "" {
			if prev, dup := seen[spec.Name]; dup {
				return nil, fmt.Errorf("duplicate workflow name %q in %s: %s and %s", spec.Name, src.Dir, prev, spec.Path)
			}
			seen[spec.Name] = spec.Path
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func loadWorkflowFile(path, scope string) (WorkflowSpec, error) {
	absPath, err := filepath.Abs(path)
	if err == nil {
		path = absPath
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return WorkflowSpec{}, fmt.Errorf("read workflow file %s: %w", path, err)
	}
	return parseWorkflowMarkdown(string(data), path, scope)
}

func parseWorkflowMarkdown(src, path, scope string) (WorkflowSpec, error) {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "+++" {
		return WorkflowSpec{}, fmt.Errorf("parse workflow file %s: missing +++ frontmatter delimiter on first line", path)
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "+++" {
			end = i
			break
		}
	}
	if end < 0 {
		return WorkflowSpec{}, fmt.Errorf("parse workflow file %s: unterminated +++ frontmatter", path)
	}
	kv, err := parseWorkflowTOML(strings.Join(lines[1:end], "\n"))
	if err != nil {
		return WorkflowSpec{}, fmt.Errorf("parse workflow file %s: %w", path, err)
	}
	if err := validateWorkflowFrontmatter(kv); err != nil {
		return WorkflowSpec{}, fmt.Errorf("parse workflow file %s: %w", path, err)
	}
	str := func(key string) string {
		if v, ok := kv[key]; ok && v.kind == tomlString {
			return v.str
		}
		return ""
	}
	mode := "fleet"
	if v, ok := kv["default_mode"]; ok && v.kind == tomlString {
		mode = v.str
	}
	var slots map[string]string
	for key, v := range kv {
		if !strings.HasPrefix(key, "slot_") || v.kind != tomlString {
			continue
		}
		if slots == nil {
			slots = make(map[string]string)
		}
		slots[strings.TrimPrefix(key, "slot_")] = v.str
	}
	var gates map[string][]string
	for key, v := range kv {
		if !strings.HasPrefix(key, "gate_") || v.kind != tomlStringArray {
			continue
		}
		if gates == nil {
			gates = make(map[string][]string)
		}
		// append into a fresh slice so a declared empty array [] stays a
		// non-nil []string{} (JSON "[]", not "null") for ValidateWorkflow.
		gates[strings.TrimPrefix(key, "gate_")] = append([]string{}, v.list...)
	}
	body := strings.Join(lines[end+1:], "\n")
	if _, _, indented := scanWorkflowBody(body); len(indented) > 0 {
		return WorkflowSpec{}, fmt.Errorf("parse workflow file %s: body line %d: indented ## for: heading is not allowed; start it at column 0", path, indented[0])
	}
	return WorkflowSpec{
		Name:        str("name"),
		Scope:       scope,
		Description: str("description"),
		DefaultMode: mode,
		Version:     str("version"),
		Slots:       slots,
		Gates:       gates,
		Body:        body,
		Path:        path,
	}, nil
}

// parseWorkflowTOML mirrors parseRoleTOML but validates keys with
// isWorkflowKey: slot identifiers allow '.' (see paddockIdentPattern),
// which roles.go's isBareKey rejects, so dotted slot keys like
// slot_review.api need this parallel parser. Values, arrays, comments, and
// error shapes are shared with the role parser via parseTOMLValue.
func parseWorkflowTOML(src string) (map[string]tomlValue, error) {
	kv := make(map[string]tomlValue)
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, val, nextIdx, err := parseWorkflowTOMLEntry(lines, i)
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

func parseWorkflowTOMLEntry(lines []string, idx int) (string, tomlValue, int, error) {
	key, rawVal, ok := strings.Cut(lines[idx], "=")
	if !ok {
		return "", tomlValue{}, idx, fmt.Errorf("line %d: expected key = value", idx+1)
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return "", tomlValue{}, idx, fmt.Errorf("line %d: empty key", idx+1)
	}
	if !isWorkflowKey(key) {
		return "", tomlValue{}, idx, fmt.Errorf("line %d: invalid key %q (only [A-Za-z0-9._-] are supported)", idx+1, key)
	}
	val, nextIdx, err := parseTOMLValue(lines, idx, strings.TrimSpace(rawVal))
	if err != nil {
		return "", tomlValue{}, idx, err
	}
	return key, val, nextIdx, nil
}

// isWorkflowKey is isBareKey plus '.', the only extra character workflow
// slot identifiers allow.
func isWorkflowKey(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '_' && c != '-' && c != '.' &&
			(c < '0' || c > '9') &&
			(c < 'A' || c > 'Z') &&
			(c < 'a' || c > 'z') {
			return false
		}
	}
	return true
}

func validateWorkflowFrontmatter(kv map[string]tomlValue) error {
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := kv[k]
		// gate_<name> must be checked before the tomlString continue below:
		// a plain-string gate value is a type error, not a skipped string.
		if strings.HasPrefix(k, "gate_") && v.kind != tomlStringArray {
			return fmt.Errorf("line %d: frontmatter key %q expects string array", v.line, k)
		}
		if v.kind == tomlString {
			continue
		}
		if k == "name" || k == "description" || k == "default_mode" || k == "version" || strings.HasPrefix(k, "slot_") {
			return fmt.Errorf("line %d: frontmatter key %q expects string", v.line, k)
		}
	}
	return nil
}

type workflowSection struct {
	slot string
	body string
}

// splitWorkflowBody splits a workflow Markdown body into the shared text before
// the first top-level `## for: <slot>` heading and one section per such
// heading (each running until the next `## for:` heading or EOF). Headings
// inside fenced code blocks (``` or ~~~) and standalone HTML comment blocks
// are treated as ordinary text. Use scanWorkflowBody when the 1-3-space
// indented-heading structural errors are needed.
func splitWorkflowBody(body string) (string, []workflowSection) {
	shared, sections, _ := scanWorkflowBody(body)
	return shared, sections
}

// scanWorkflowBody splits a workflow Markdown body like splitWorkflowBody and
// additionally reports the 1-based line numbers of otherwise-valid `## for:`
// headings indented by 1-3 spaces outside fenced code blocks and HTML comment
// blocks. Those lines stay ordinary body text when splitting: they are
// ambiguous between a legal CommonMark top-level heading and list-nested
// content, so callers fail closed on them instead of inferring container
// scope.
func scanWorkflowBody(body string) (string, []workflowSection, []int) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var shared string
	var cur []string
	var sections []workflowSection
	var indentedForLines []int
	curSlot := ""
	seenFor := false
	var fence string
	inComment := false

	flush := func() {
		text := strings.Join(cur, "\n")
		if !seenFor {
			shared = text
		} else {
			sections = append(sections, workflowSection{slot: curSlot, body: text})
		}
		cur = nil
	}
	for i, line := range lines {
		if fence != "" {
			cur = append(cur, line)
			if fenceClosedBy(line, fence) {
				fence = ""
			}
			continue
		}
		if inComment {
			cur = append(cur, line)
			if strings.Contains(line, "-->") {
				inComment = false
			}
			continue
		}
		if htmlCommentOpens(line) {
			cur = append(cur, line)
			if !strings.Contains(line, "-->") {
				inComment = true
			}
			continue
		}
		if p := fencePrefix(line); p != "" {
			fence = p
			cur = append(cur, line)
			continue
		}
		if slot, ok := forSlotHeading(line); ok {
			flush()
			seenFor = true
			curSlot = slot
			cur = []string{line}
			continue
		}
		if indentedForCandidate(line) {
			indentedForLines = append(indentedForLines, i+1)
		}
		cur = append(cur, line)
	}
	flush()
	return shared, sections, indentedForLines
}

// htmlCommentOpens reports whether line opens a standalone HTML comment
// block: `<!--` as the first non-space text after up to 3 leading spaces.
func htmlCommentOpens(line string) bool {
	i := skipIndent(line)
	if i > 3 {
		return false
	}
	return strings.HasPrefix(line[i:], "<!--")
}

// indentedForCandidate reports whether line looks like a `## for:` slot
// heading indented by 1-3 leading spaces. Such a line is ambiguous between a
// legal CommonMark top-level heading and list-nested content, so it is
// recorded for fail-closed rejection rather than treated as a section
// boundary.
func indentedForCandidate(line string) bool {
	i := skipIndent(line)
	if i < 1 || i > 3 {
		return false
	}
	_, ok := forSlotHeading(line[i:])
	return ok
}

// WorkflowSlotContent returns the role bound to slot plus the workflow body
// scoped to that slot: the shared section followed by every `## for: <slot>`
// section, excluding other slots' sections. It fails when the workflow does
// not declare the slot.
func WorkflowSlotContent(wf WorkflowSpec, slot string) (role, content string, err error) {
	role, ok := wf.Slots[slot]
	if !ok {
		return "", "", fmt.Errorf("workflow %q does not declare slot %q", wf.Name, slot)
	}
	shared, sections := splitWorkflowBody(wf.Body)
	parts := make([]string, 0, len(sections)+1)
	if strings.TrimSpace(shared) != "" {
		parts = append(parts, strings.TrimRight(shared, "\n"))
	}
	for _, sec := range sections {
		if sec.slot == slot {
			parts = append(parts, strings.TrimRight(sec.body, "\n"))
		}
	}
	return role, strings.Join(parts, "\n\n"), nil
}

// WorkflowSharedContent returns the shared section of the workflow body
// (the text before the first `## for: <slot>` heading), trimmed the same way
// WorkflowSlotContent trims it. It returns "" when the shared section is
// empty or absent.
func WorkflowSharedContent(wf WorkflowSpec) string {
	shared, _ := splitWorkflowBody(wf.Body)
	if strings.TrimSpace(shared) == "" {
		return ""
	}
	return strings.TrimRight(shared, "\n")
}

// WorkflowDisplayName returns the frontmatter name, falling back to the file
// stem so messages about invalid (unnamed) definitions stay actionable.
func WorkflowDisplayName(wf WorkflowSpec) string {
	if wf.Name != "" {
		return wf.Name
	}
	return strings.TrimSuffix(filepath.Base(wf.Path), ".md")
}

func ValidateWorkflow(wf WorkflowSpec, roles []RoleSpec) []WorkflowIssue {
	return validateWorkflow(wf, roleNameSet(roles))
}

func ValidateWorkflows(specs []WorkflowSpec, roles []RoleSpec) []WorkflowIssue {
	roleNames := roleNameSet(roles)
	var issues []WorkflowIssue
	for _, wf := range specs {
		issues = append(issues, validateWorkflow(wf, roleNames)...)
	}
	return issues
}

func roleNameSet(roles []RoleSpec) map[string]bool {
	set := make(map[string]bool, len(roles))
	for _, r := range roles {
		set[r.Name] = true
	}
	return set
}

func validateWorkflow(wf WorkflowSpec, roleNames map[string]bool) []WorkflowIssue {
	var issues []WorkflowIssue
	add := func(format string, args ...any) {
		issues = append(issues, WorkflowIssue{
			Workflow: WorkflowDisplayName(wf),
			Path:     wf.Path,
			Message:  fmt.Sprintf(format, args...),
		})
	}
	if _, _, indented := scanWorkflowBody(wf.Body); len(indented) > 0 {
		for _, line := range indented {
			add("body line %d: indented ## for: heading is not allowed; start it at column 0", line)
		}
	}
	if wf.Name == "" {
		add(`missing required field "name"`)
	} else if ValidateIdentifier(wf.Name) != nil {
		add("invalid workflow name %q: must match %s", wf.Name, paddockIdentPattern)
	}
	if strings.TrimSpace(wf.Description) == "" {
		add(`missing required field "description"`)
	}
	if wf.DefaultMode != "fleet" && wf.DefaultMode != "swarm" {
		add("invalid default_mode %q: must be \"fleet\" or \"swarm\"", wf.DefaultMode)
	}
	validateSlotBindings(wf, roleNames, add)
	workflowGateValidateDeclarations(wf, roleNames, add)
	for _, slot := range undeclaredForSlots(wf) {
		add("## for: heading references undeclared slot %q", slot)
	}
	return issues
}

func validateSlotBindings(wf WorkflowSpec, roleNames map[string]bool, add func(string, ...any)) {
	slots := make([]string, 0, len(wf.Slots))
	for slot := range wf.Slots {
		slots = append(slots, slot)
	}
	sort.Strings(slots)
	for _, slot := range slots {
		if ValidateIdentifier(slot) != nil {
			add("invalid slot identifier %q: must match %s", slot, paddockIdentPattern)
		}
		switch role := wf.Slots[slot]; {
		case role == "":
			add("slot %q has empty role binding", slot)
		case !roleNames[role]:
			add("slot %q references unknown role %q", slot, role)
		}
	}
}

// workflowGateValidateDeclarations checks every gate_<name> declaration:
// the gate name must be a valid identifier, the requirement list must be
// non-empty and free of duplicates, and each "<role>:<result>" entry must
// name a known role with result "pass".
func workflowGateValidateDeclarations(wf WorkflowSpec, roleNames map[string]bool, add func(string, ...any)) {
	names := make([]string, 0, len(wf.Gates))
	for name := range wf.Gates {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entries := wf.Gates[name]
		if ValidateIdentifier(name) != nil {
			add("invalid gate name %q: must match %s", name, paddockIdentPattern)
		}
		if len(entries) == 0 {
			add("gate %q must declare at least one requirement", name)
			continue
		}
		seen := make(map[string]bool, len(entries))
		for _, entry := range entries {
			if seen[entry] {
				add("gate %q has duplicate requirement %q", name, entry)
				continue
			}
			seen[entry] = true
			workflowGateValidateEntry(name, entry, roleNames, add)
		}
	}
}

// workflowGateValidateEntry validates one "<role>:<result>" gate requirement,
// splitting on the last ':' so role names may themselves contain ':'.
func workflowGateValidateEntry(gate, entry string, roleNames map[string]bool, add func(string, ...any)) {
	idx := strings.LastIndex(entry, ":")
	if idx <= 0 || idx == len(entry)-1 {
		add("gate %q has malformed requirement %q: expected \"<role>:<result>\"", gate, entry)
		return
	}
	role, result := entry[:idx], entry[idx+1:]
	switch {
	case !roleNames[role]:
		add("gate %q requirement %q references unknown role %q", gate, entry, role)
	case result != "pass":
		add("gate %q requirement %q has unsupported result %q: must be \"pass\"", gate, entry, result)
	}
}

func undeclaredForSlots(wf WorkflowSpec) []string {
	_, sections := splitWorkflowBody(wf.Body)
	seen := make(map[string]bool)
	var out []string
	for _, sec := range sections {
		if seen[sec.slot] {
			continue
		}
		seen[sec.slot] = true
		if _, ok := wf.Slots[sec.slot]; !ok {
			out = append(out, sec.slot)
		}
	}
	sort.Strings(out)
	return out
}

// skipIndent returns the count of leading spaces (tabs do not indent markup
// here, matching the CommonMark treatment of tab-indented lines as code).
func skipIndent(line string) int {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
	}
	return i
}

// fencePrefix returns the opening fence marker (e.g. "```" or "~~~") when the
// line opens a fenced code block, or "" otherwise. Up to 3 leading spaces are
// allowed, per CommonMark.
func fencePrefix(line string) string {
	i := skipIndent(line)
	if i > 3 {
		return ""
	}
	rest := line[i:]
	if len(rest) < 3 || (rest[0] != '`' && rest[0] != '~') {
		return ""
	}
	n := 0
	for n < len(rest) && rest[n] == rest[0] {
		n++
	}
	if n < 3 {
		return ""
	}
	// CommonMark: a backtick fence's info string may not contain backticks,
	// so lines like ```js``` are plain text, not fence openers. Tilde fence
	// info strings have no such restriction.
	if rest[0] == '`' && strings.Contains(rest[n:], "`") {
		return ""
	}
	return rest[:n]
}

// fenceClosedBy reports whether line closes a fence opened with marker fence:
// the same fence character repeated at least as many times, followed only by
// whitespace (an info string means the line is content, not a close).
func fenceClosedBy(line, fence string) bool {
	i := skipIndent(line)
	if i > 3 {
		return false
	}
	rest := strings.TrimRight(line[i:], " \t")
	c := fence[0]
	n := 0
	for n < len(rest) && rest[n] == c {
		n++
	}
	return n >= len(fence) && n == len(rest)
}

// forSlotHeading extracts the slot name from a top-level `## for: <slot>`
// heading line starting at column 0, reporting false for any other line.
func forSlotHeading(line string) (string, bool) {
	if !strings.HasPrefix(line, "##") {
		return "", false
	}
	rest := line[2:]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return "", false
	}
	rest = strings.TrimSpace(rest)
	rest = stripATXClosing(rest)
	if !strings.HasPrefix(rest, "for:") {
		return "", false
	}
	return strings.TrimSpace(rest[len("for:"):]), true
}

// stripATXClosing removes a CommonMark ATX closing sequence from heading
// text: a trailing run of '#' preceded by a space or tab, or the whole text
// when it consists only of '#'. '#' not preceded by whitespace (e.g.
// "reviewer#") is heading content, not a closing sequence.
func stripATXClosing(s string) string {
	i := len(s)
	for i > 0 && s[i-1] == '#' {
		i--
	}
	if i == len(s) {
		return s
	}
	if i == 0 {
		return ""
	}
	if s[i-1] != ' ' && s[i-1] != '\t' {
		return s
	}
	return strings.TrimRight(s[:i], " \t")
}
