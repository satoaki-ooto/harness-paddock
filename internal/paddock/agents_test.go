package paddock

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestBuildAgentArgs(t *testing.T) {
	pi, err := LookupAgent("pi")
	if err != nil {
		t.Fatal(err)
	}
	got, err := BuildAgentArgs(pi, "anthropic/sonnet", "high", []string{"--plan"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"--model", "anthropic/sonnet", "--thinking", "high", "--plan"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	octet, _ := LookupAgent("octet")
	got, err = BuildAgentArgs(octet, "sonnet", "high", nil)
	if err != nil {
		t.Fatalf("unexpected error for octet: %v", err)
	}
	want = []string{"--model", "sonnet", "--reasoning", "high"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	devin, _ := LookupAgent("devin")
	if _, err := BuildAgentArgs(devin, "gpt-5", "high", nil); err == nil {
		t.Fatal("expected error when passing effort to devin")
	}
}

func TestLookupAndBuildCodexAgentArgs(t *testing.T) {
	p, err := LookupAgent("codex")
	if err != nil {
		t.Fatal(err)
	}
	want := AgentProfile{Kind: "codex", Binary: "codex", HerdrNative: true, ModelFlag: "--model"}
	if p != want {
		t.Fatalf("profile = %+v, want %+v", p, want)
	}
	if _, err := LookupAgent("no-such-kind"); err == nil {
		t.Fatal("expected error for unsupported kind")
	} else if want := `unsupported agent kind "no-such-kind" (supported: claude, agy, codex, devin, droid, pi, pig, octet)`; err.Error() != want {
		t.Fatalf("error = %q, want %q", err.Error(), want)
	}

	got, err := BuildAgentArgs(p, "gpt-5.1-codex", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wantArgs := []string{"--model", "gpt-5.1-codex"}; !reflect.DeepEqual(got, wantArgs) {
		t.Fatalf("got %v, want %v", got, wantArgs)
	}
	if _, err := BuildAgentArgs(p, "gpt-5.1-codex", "high", nil); err == nil {
		t.Fatal("expected error when passing effort to codex")
	} else if want := `agent "codex" does not support --effort via CLI flag`; err.Error() != want {
		t.Fatalf("error = %q, want %q", err.Error(), want)
	}
}

func TestMakeAgentNameAndShellJoin(t *testing.T) {
	if got := MakeAgentName("reviewer", "w1Q:p2"); got != "reviewer-w1qp2" {
		t.Fatalf("got %q, want reviewer-w1qp2", got)
	}
	cmd := ShellJoin([]string{"pig", "--model", "claude/sonnet", "--thinking", "high", "hello 'world'"})
	want := `pig --model claude/sonnet --thinking high 'hello '\''world'\'''`
	if cmd != want {
		t.Fatalf("got %q, want %q", cmd, want)
	}
}

func TestComposeWorkflowPrompt(t *testing.T) {
	tests := []struct {
		name  string
		instr string
		wfCtx string
		task  string
		want  string
	}{
		{"all sections in role-workflow-task order", "ROLE", "WF", "TASK", "ROLE\n\n---\n\nWF\n\n---\n\nTASK"},
		{"no task delivers role and workflow", "ROLE", "WF", "", "ROLE\n\n---\n\nWF"},
		{"no instructions keeps workflow and task", "", "WF", "TASK", "WF\n\n---\n\nTASK"},
		{"workflow only", "", "WF", "", "WF"},
		{"empty context with task matches ComposePrompt", "ROLE", "", "TASK", ComposePrompt("ROLE", "TASK")},
		{"empty context instructions only", "ROLE", "", "", "ROLE"},
		{"empty context task only", "", "", "TASK", "TASK"},
		{"empty context both empty", "", "", "", ""},
		{"whitespace context is skipped", "ROLE", "  \n\t ", "TASK", "ROLE\n\n---\n\nTASK"},
		{"sections are trimmed", "  ROLE  ", " WF ", " TASK ", "ROLE\n\n---\n\nWF\n\n---\n\nTASK"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ComposeWorkflowPrompt(tt.instr, tt.wfCtx, tt.task); got != tt.want {
				t.Fatalf("ComposeWorkflowPrompt(%q, %q, %q) = %q, want %q", tt.instr, tt.wfCtx, tt.task, got, tt.want)
			}
		})
	}

	// Byte-identical guarantee: empty workflow context must reproduce
	// ComposePrompt for every instructions/task combination.
	for _, instr := range []string{"", "ROLE", "  ROLE  "} {
		for _, task := range []string{"", "TASK", "  TASK  "} {
			got := ComposeWorkflowPrompt(instr, "", task)
			want := ComposePrompt(instr, task)
			if got != want {
				t.Fatalf("ComposeWorkflowPrompt(%q, \"\", %q) = %q, want ComposePrompt = %q", instr, task, got, want)
			}
		}
	}
}

func TestValidateExtraArgsReservedFlags(t *testing.T) {
	for kind, p := range agentProfiles {
		t.Run(kind, func(t *testing.T) {
			var reserved []string
			if p.ModelFlag != "" {
				reserved = append(reserved, p.ModelFlag)
			}
			if p.EffortFlag != "" {
				reserved = append(reserved, p.EffortFlag)
			}
			if len(reserved) == 0 {
				if err := ValidateExtraArgs(p, []string{"--model", "x"}, []string{"--effort", "high"}); err != nil {
					t.Fatalf("agent %q has no reserved flags, got %v", kind, err)
				}
				if err := ValidateExtraArgs(p, []string{"--model", "x"}, []string{"--model", "y"}); !errors.Is(err, ErrDuplicateFlag) {
					t.Fatalf("got %v, want ErrDuplicateFlag", err)
				}
				return
			}
			for _, flag := range reserved {
				for _, tc := range []struct {
					name     string
					roleArgs []string
					cliArgs  []string
				}{
					{"role space form", []string{flag, "v"}, nil},
					{"role equals form", []string{flag + "=v"}, nil},
					{"cli space form", nil, []string{flag, "v"}},
					{"cli equals form", nil, []string{flag + "=v"}},
				} {
					t.Run(flag+"/"+tc.name, func(t *testing.T) {
						err := ValidateExtraArgs(p, tc.roleArgs, tc.cliArgs)
						if !errors.Is(err, ErrReservedFlag) {
							t.Fatalf("got %v, want ErrReservedFlag", err)
						}
					})
				}
			}
		})
	}
}

func TestValidateExtraArgsDuplicateFlags(t *testing.T) {
	p := agentProfiles["claude"]
	tests := []struct {
		name     string
		roleArgs []string
		cliArgs  []string
		wantName string
	}{
		{"exact flag", []string{"--add-dir", "/a"}, []string{"--add-dir", "/b"}, "--add-dir"},
		{"equals normalized on role side", []string{"--mode=auto"}, []string{"--mode", "plan"}, "--mode"},
		{"equals normalized on cli side", []string{"--mode", "auto"}, []string{"--mode=plan"}, "--mode"},
		{"short flags", []string{"-v"}, []string{"-v"}, "-v"},
		{"cli args order decides reported flag", []string{"--alpha", "--beta"}, []string{"--beta", "--alpha"}, "--beta"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateExtraArgs(p, tt.roleArgs, tt.cliArgs)
			if !errors.Is(err, ErrDuplicateFlag) {
				t.Fatalf("got %v, want ErrDuplicateFlag", err)
			}
			if !strings.Contains(err.Error(), `"`+tt.wantName+`"`) {
				t.Fatalf("got %q, want flag %q in message", err.Error(), tt.wantName)
			}
		})
	}
}

func TestValidateExtraArgsAllowed(t *testing.T) {
	tests := []struct {
		name     string
		kind     string
		roleArgs []string
		cliArgs  []string
	}{
		{"same-side repetition in role args", "", []string{"--add-dir", "/a", "--add-dir", "/b"}, nil},
		{"same-side repetition in cli args", "", nil, []string{"--add-dir", "/a", "--add-dir", "/b"}},
		{"identical non-flag tokens", "", []string{"foo", "bar"}, []string{"foo", "bar"}},
		{"bare dash ignored", "", []string{"-"}, []string{"-"}},
		{"double dash ends flags in role args", "", []string{"--", "--add-dir"}, []string{"--add-dir"}},
		{"double dash ends flags in cli args", "", []string{"--add-dir"}, []string{"--", "--add-dir"}},
		{"reserved flags after double dash ignored", "", []string{"--", "--model"}, []string{"--", "--effort"}},
		{"disjoint flags", "", []string{"--mode", "auto"}, []string{"--permission-mode", "plan"}},
		{"devin does not reserve unset effort flag in role args", "devin", []string{"--effort", "high"}, nil},
		{"devin does not reserve unset effort flag in cli args", "devin", nil, []string{"--effort=high"}},
		{"droid does not reserve unset model or effort flags", "droid", []string{"--effort=high"}, []string{"--model=x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kind := tt.kind
			if kind == "" {
				kind = "claude"
			}
			p, ok := agentProfiles[kind]
			if !ok {
				t.Fatalf("unknown agent kind %q", kind)
			}
			if err := ValidateExtraArgs(p, tt.roleArgs, tt.cliArgs); err != nil {
				t.Fatalf("got %v, want nil", err)
			}
		})
	}
}
