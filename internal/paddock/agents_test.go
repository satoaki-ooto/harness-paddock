package paddock

import (
	"reflect"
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
