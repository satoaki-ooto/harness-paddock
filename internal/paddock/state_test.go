package paddock

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStateSaveLoadSetUnset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "paddock", "state.json")

	st, err := LoadState(path)
	if err != nil {
		t.Fatalf("LoadState on missing file failed: %v", err)
	}

	SetRole(&st, "w1Q:p1", RoleMeta{Role: "researcher", Purpose: "investigate"})
	SetRole(&st, "devin-reviewer", RoleMeta{Role: "reviewer"})

	if err := SaveState(path, st); err != nil {
		t.Fatalf("SaveState failed: %v", err)
	}

	loaded, err := LoadState(path)
	if err != nil {
		t.Fatalf("LoadState failed: %v", err)
	}
	if loaded.ByPaneID["w1Q:p1"].Role != "researcher" || loaded.ByPaneID["w1Q:p1"].Purpose != "investigate" {
		t.Fatalf("unexpected pane role: %+v", loaded.ByPaneID["w1Q:p1"])
	}
	if loaded.ByAgentName["devin-reviewer"].Role != "reviewer" {
		t.Fatalf("unexpected agent role: %+v", loaded.ByAgentName["devin-reviewer"])
	}

	if !UnsetRole(&loaded, "w1Q:p1") {
		t.Fatal("expected UnsetRole to remove w1Q:p1")
	}
	if UnsetRole(&loaded, "w1Q:p1") {
		t.Fatal("expected second UnsetRole to return false")
	}
}

func TestStateIdentityLegacyLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	legacy := `{
  "by_pane_id": {
    "w1Q:p1": {"role": "researcher", "purpose": "investigate"}
  },
  "by_agent_name": {
    "devin-reviewer": {"role": "reviewer"}
  }
}`
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := LoadState(path)
	if err != nil {
		t.Fatalf("LoadState on legacy file failed: %v", err)
	}
	meta := st.ByPaneID["w1Q:p1"]
	if meta.Role != "researcher" || meta.Purpose != "investigate" {
		t.Fatalf("unexpected legacy meta: %+v", meta)
	}
	if meta.Workflow != "" || meta.Slot != "" || meta.RunID != "" || meta.WorkItemID != "" ||
		meta.AttemptID != "" || meta.ParentRun != "" || meta.Ref != "" || meta.Mode != "" ||
		meta.TerminalID != "" {
		t.Fatalf("legacy meta must have empty identity fields: %+v", meta)
	}
}

func TestStateIdentityWorkflowSlotRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st := State{}
	SetRoleMeta(&st, "w1Q:p2", RoleMeta{
		Role: "reviewer", Purpose: "check diff",
		Workflow: "issue-to-pr", Slot: "reviewer",
		RunID: "run-1", WorkItemID: "wi-1", AttemptID: "att-1a2b3c4d-0123abcd",
		ParentRun: "run-0", Ref: "gh:org/repo#12", Mode: "fleet",
		TerminalID: "term-9",
	})
	if err := SaveState(path, st); err != nil {
		t.Fatalf("SaveState failed: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"workflow"`, `"slot"`, `"run_id"`, `"wi_id"`, `"attempt_id"`, `"parent_run"`, `"ref"`, `"mode"`, `"terminal_id"`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("saved state missing %s:\n%s", key, raw)
		}
	}
	loaded, err := LoadState(path)
	if err != nil {
		t.Fatalf("LoadState failed: %v", err)
	}
	want := st.ByPaneID["w1Q:p2"]
	if got := loaded.ByPaneID["w1Q:p2"]; got != want {
		t.Fatalf("round-trip meta = %+v, want %+v", got, want)
	}
}

func TestStateIdentitySetRolePreserves(t *testing.T) {
	full := RoleMeta{
		Role: "coder", Purpose: "old purpose",
		Workflow: "wf", Slot: "slot-a",
		RunID: "run-1", WorkItemID: "wi-1", AttemptID: "att-1a2b3c4d-0123abcd",
		ParentRun: "run-0", Ref: "gh:org/repo#12", Mode: "swarm",
		TerminalID: "term-9",
	}
	for _, target := range []string{"w1Q:p1", "agent-name"} {
		t.Run(target, func(t *testing.T) {
			st := State{}
			SetRoleMeta(&st, target, full)
			SetRole(&st, target, RoleMeta{Role: "reviewer", Purpose: "new purpose"})
			var got RoleMeta
			if isPaneID(target) {
				got = st.ByPaneID[target]
			} else {
				got = st.ByAgentName[target]
			}
			if got.Role != "reviewer" || got.Purpose != "new purpose" {
				t.Fatalf("role/purpose not updated: %+v", got)
			}
			if got.TerminalID != "" {
				t.Fatalf("role change must clear terminal_id anchor, got %q", got.TerminalID)
			}
			want := full
			want.Role = "reviewer"
			want.Purpose = "new purpose"
			want.TerminalID = ""
			if got != want {
				t.Fatalf("SetRole did not preserve identity fields:\n got %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestStateIdentitySetRolePurposeOnlyPreservesAnchor(t *testing.T) {
	full := RoleMeta{
		Role: "coder", Purpose: "old purpose",
		Workflow: "wf", Slot: "slot-a",
		RunID: "run-1", WorkItemID: "wi-1", AttemptID: "att-1a2b3c4d-0123abcd",
		ParentRun: "run-0", Ref: "gh:org/repo#12", Mode: "swarm",
		TerminalID: "term-9",
	}
	for _, target := range []string{"w1Q:p1", "agent-name"} {
		t.Run(target, func(t *testing.T) {
			st := State{}
			SetRoleMeta(&st, target, full)
			SetRole(&st, target, RoleMeta{Role: "coder", Purpose: "new purpose"})
			var got RoleMeta
			if isPaneID(target) {
				got = st.ByPaneID[target]
			} else {
				got = st.ByAgentName[target]
			}
			want := full
			want.Purpose = "new purpose"
			if got != want {
				t.Fatalf("purpose-only SetRole must preserve every field including terminal_id:\n got %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestStateIdentityRoleChangeContextFailsClosed(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	path := filepath.Join(t.TempDir(), "state.json")
	st := State{}
	SetRoleMeta(&st, "w1:p1", RoleMeta{
		Role: "coder", RunID: "run-1", AttemptID: "att-1",
		Workflow: "flow", Slot: "coder", TerminalID: "term-live-1",
	})
	if err := SaveState(path, st); err != nil {
		t.Fatalf("SaveState failed: %v", err)
	}
	fetch := func(context.Context) (Snapshot, error) {
		return contextSnapshot("w1:p1", "term-live-1"), nil
	}
	if _, err := ResolvePaneContext(context.Background(), path, "w1:p1", fetch); err != nil {
		t.Fatalf("anchored entry must resolve before role change: %v", err)
	}

	// pdk role set assigning a different role clears the anchor.
	SetRole(&st, "w1:p1", RoleMeta{Role: "reviewer", Purpose: "review"})
	if err := SaveState(path, st); err != nil {
		t.Fatalf("SaveState failed: %v", err)
	}
	_, err := ResolvePaneContext(context.Background(), path, "w1:p1", fetch)
	if err == nil {
		t.Fatal("pdk context must fail closed after role change cleared terminal_id")
	}
	if !strings.Contains(err.Error(), "terminal_id") {
		t.Fatalf("error %q must mention the cleared terminal_id anchor", err)
	}
}

func TestStateIdentityRoleChangeRunFilterExcludes(t *testing.T) {
	snap := contextSnapshot("w1:p1", "term-live-1")
	st := State{}
	SetRoleMeta(&st, "w1:p1", RoleMeta{
		Role: "coder", RunID: "run-1", AttemptID: "att-1", TerminalID: "term-live-1",
	})

	entries := BuildEntries(snap, st)
	if got := FilterEntries(entries, Filter{RunID: "run-1"}); len(got) != 1 {
		t.Fatalf("anchored entry must match --run filter, got %+v", got)
	}

	// pdk role set assigning a different role clears the anchor, so the pane
	// drops out of pdk list --run filtering rather than erroring.
	SetRole(&st, "w1:p1", RoleMeta{Role: "reviewer", Purpose: "review"})
	entries = BuildEntries(snap, st)
	if got := FilterEntries(entries, Filter{RunID: "run-1"}); len(got) != 0 {
		t.Fatalf("role-changed entry must be excluded from --run filter, got %+v", got)
	}
}

func TestStateIdentitySetRoleMetaReplaces(t *testing.T) {
	st := State{}
	SetRoleMeta(&st, "w1Q:p1", RoleMeta{
		Role: "coder", RunID: "run-1", WorkItemID: "wi-1",
		AttemptID: "att-1a2b3c4d-0123abcd", ParentRun: "run-0",
		Ref: "gh:org/repo#12", Mode: "fleet", TerminalID: "term-9",
	})
	SetRoleMeta(&st, "w1Q:p1", RoleMeta{Role: "worker", Purpose: "plain"})
	got := st.ByPaneID["w1Q:p1"]
	if got != (RoleMeta{Role: "worker", Purpose: "plain"}) {
		t.Fatalf("SetRoleMeta must replace the whole entry, got %+v", got)
	}
}
