package paddock

import (
	"errors"
	"fmt"
	"strings"
)

var (
	ErrReservedFlag  = errors.New("reserved flag")
	ErrDuplicateFlag = errors.New("duplicate flag across role extra_args and CLI args")
)

type AgentProfile struct {
	Kind        string
	Binary      string
	HerdrNative bool
	ModelFlag   string
	EffortFlag  string
}

var agentProfiles = map[string]AgentProfile{
	"claude": {Kind: "claude", Binary: "claude", HerdrNative: true, ModelFlag: "--model", EffortFlag: "--effort"},
	"agy":    {Kind: "agy", Binary: "agy", HerdrNative: true, ModelFlag: "--model", EffortFlag: "--effort"},
	"codex":  {Kind: "codex", Binary: "codex", HerdrNative: true, ModelFlag: "--model"},
	"devin":  {Kind: "devin", Binary: "devin", HerdrNative: true, ModelFlag: "--model"},
	"droid":  {Kind: "droid", Binary: "droid", HerdrNative: true},
	"pi":     {Kind: "pi", Binary: "pi", HerdrNative: true, ModelFlag: "--model", EffortFlag: "--thinking"},
	"pig":    {Kind: "pig", Binary: "pig", HerdrNative: false, ModelFlag: "--model", EffortFlag: "--thinking"},
	"octet":  {Kind: "octet", Binary: "octet", HerdrNative: false, ModelFlag: "--model", EffortFlag: "--reasoning"},
}

func LookupAgent(kind string) (AgentProfile, error) {
	p, ok := agentProfiles[kind]
	if !ok {
		return AgentProfile{}, fmt.Errorf("unsupported agent kind %q (supported: claude, agy, codex, devin, droid, pi, pig, octet)", kind)
	}
	return p, nil
}

func BuildAgentArgs(p AgentProfile, model, effort string, extra []string) ([]string, error) {
	var args []string
	if model != "" {
		if p.ModelFlag == "" {
			return nil, fmt.Errorf("agent %q does not support --model via CLI flag", p.Kind)
		}
		args = append(args, p.ModelFlag, model)
	}
	if effort != "" {
		if p.EffortFlag == "" {
			return nil, fmt.Errorf("agent %q does not support --effort via CLI flag", p.Kind)
		}
		args = append(args, p.EffortFlag, effort)
	}
	return append(args, extra...), nil
}

// ValidateExtraArgs checks reserved flags in roleArgs, reserved flags in cliArgs,
// then cross-boundary duplicate flags (scanned in cliArgs order), returning the first conflict or nil.
func ValidateExtraArgs(p AgentProfile, roleArgs, cliArgs []string) error {
	reserved := make(map[string]bool, 2)
	if p.ModelFlag != "" {
		reserved[p.ModelFlag] = true
	}
	if p.EffortFlag != "" {
		reserved[p.EffortFlag] = true
	}

	roleNames := flagNames(roleArgs)
	for _, name := range roleNames {
		if reserved[name] {
			return fmt.Errorf("%w %q in %s for agent %q: use pdk --model/--effort or role model/effort instead", ErrReservedFlag, name, "role extra_args", p.Kind)
		}
	}

	cliNames := flagNames(cliArgs)
	for _, name := range cliNames {
		if reserved[name] {
			return fmt.Errorf("%w %q in %s for agent %q: use pdk --model/--effort or role model/effort instead", ErrReservedFlag, name, "CLI args", p.Kind)
		}
	}

	roleSet := make(map[string]bool, len(roleNames))
	for _, name := range roleNames {
		roleSet[name] = true
	}
	for _, name := range cliNames {
		if roleSet[name] {
			return fmt.Errorf("%w: %q appears in both role extra_args and CLI args; pass it on one side only", ErrDuplicateFlag, name)
		}
	}
	return nil
}

func flagNames(args []string) []string {
	var names []string
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "-" || !strings.HasPrefix(a, "-") {
			continue
		}
		if i := strings.IndexByte(a, '='); i >= 0 {
			a = a[:i]
		}
		names = append(names, a)
	}
	return names
}

func MakeAgentName(role, paneID string) string {
	base := sanitizeIdent(role)
	if base == "" {
		base = "agent"
	}
	suffix := sanitizeIdent(strings.ReplaceAll(paneID, ":", ""))
	name := base
	if suffix != "" {
		name = base + "-" + suffix
	}
	if len(name) > 32 {
		name = name[:32]
	}
	if name[0] < 'a' || name[0] > 'z' {
		name = "a" + name
		if len(name) > 32 {
			name = name[:32]
		}
	}
	return name
}

func ComposePrompt(instructions, task string) string {
	instructions = strings.TrimSpace(instructions)
	task = strings.TrimSpace(task)
	if instructions == "" {
		return task
	}
	if task == "" {
		return instructions
	}
	return instructions + "\n\n---\n\n" + task
}

// ComposeWorkflowPrompt joins role instructions, workflow context, and the
// task with the same "---" separator as ComposePrompt, skipping empty
// sections. With an empty workflowContext the output is byte-identical to
// ComposePrompt(instructions, task).
func ComposeWorkflowPrompt(instructions, workflowContext, task string) string {
	var sections []string
	for _, s := range []string{instructions, workflowContext, task} {
		if s = strings.TrimSpace(s); s != "" {
			sections = append(sections, s)
		}
	}
	return strings.Join(sections, "\n\n---\n\n")
}

func ShellJoin(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = shellQuote(a)
	}
	return strings.Join(quoted, " ")
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	if isShellSafe(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func isShellSafe(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '/' || c == ':' || c == '='
		if !ok {
			return false
		}
	}
	return true
}

func sanitizeIdent(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
