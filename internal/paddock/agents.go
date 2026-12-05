package paddock

import (
	"fmt"
	"strings"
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
	"devin":  {Kind: "devin", Binary: "devin", HerdrNative: true, ModelFlag: "--model"},
	"droid":  {Kind: "droid", Binary: "droid", HerdrNative: true},
	"pi":     {Kind: "pi", Binary: "pi", HerdrNative: true, ModelFlag: "--model", EffortFlag: "--thinking"},
	"pig":    {Kind: "pig", Binary: "pig", HerdrNative: false, ModelFlag: "--model", EffortFlag: "--thinking"},
	"octet":  {Kind: "octet", Binary: "octet", HerdrNative: false, ModelFlag: "--model", EffortFlag: "--reasoning"},
}

func LookupAgent(kind string) (AgentProfile, error) {
	p, ok := agentProfiles[kind]
	if !ok {
		return AgentProfile{}, fmt.Errorf("unsupported agent kind %q (supported: claude, agy, devin, droid, pi, pig, octet)", kind)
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
