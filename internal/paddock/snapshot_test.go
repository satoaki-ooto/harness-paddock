package paddock

import "testing"

func TestBuildAndFilterEntries(t *testing.T) {
	raw := []byte(`{
		"result": {
			"snapshot": {
				"workspaces": [
					{
						"workspace_id": "w1Q",
						"label": "fix/stage-2",
						"worktree": {
							"checkout_path": "/repo/wt/stage-2",
							"is_linked_worktree": true,
							"repo_name": "pigpen"
						}
					}
				],
				"tabs": [
					{"tab_id": "w1Q:t1", "workspace_id": "w1Q", "label": "1"}
				],
				"panes": [
					{"pane_id": "w1Q:p1", "tab_id": "w1Q:t1", "workspace_id": "w1Q", "cwd": "/repo/wt/stage-2", "agent": "claude", "agent_status": "done"},
					{"pane_id": "w1Q:p2", "tab_id": "w1Q:t1", "workspace_id": "w1Q", "cwd": "/repo/wt/stage-2", "agent": "devin", "agent_status": "idle"},
					{"pane_id": "w1Q:p3", "tab_id": "w1Q:t1", "workspace_id": "w1Q", "cwd": "/repo/wt/stage-2", "agent_status": "unknown"}
				],
				"agents": [
					{"pane_id": "w1Q:p1", "agent": "claude", "name": "claude-researcher", "agent_status": "done", "agent_session": {"value": "sess-1"}},
					{"pane_id": "w1Q:p2", "agent": "devin", "name": "devin-reviewer", "agent_status": "idle"}
				]
			}
		}
	}`)

	snap, err := ParseSnapshot(raw)
	if err != nil {
		t.Fatalf("ParseSnapshot failed: %v", err)
	}

	st := State{
		ByPaneID: map[string]RoleMeta{
			"w1Q:p1": {Role: "researcher", Purpose: "investigate trust policy"},
		},
		ByAgentName: map[string]RoleMeta{
			"devin-reviewer": {Role: "reviewer", Purpose: "check diff"},
		},
	}

	entries := BuildEntries(snap, st)
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(entries))
	}
	if entries[0].Role != "researcher" || entries[0].SessionID != "sess-1" || entries[0].RepoName != "pigpen" {
		t.Fatalf("unexpected entry[0]: %+v", entries[0])
	}
	if entries[1].Role != "reviewer" || entries[1].AgentName != "devin-reviewer" {
		t.Fatalf("unexpected entry[1]: %+v", entries[1])
	}

	onlyReviewers := FilterEntries(entries, Filter{Role: "reviewer", AgentsOnly: true})
	if len(onlyReviewers) != 1 || onlyReviewers[0].PaneID != "w1Q:p2" {
		t.Fatalf("unexpected filtered result: %+v", onlyReviewers)
	}
}

func runFilterFixture(t *testing.T) (Snapshot, State) {
	t.Helper()
	raw := []byte(`{
		"result": {
			"snapshot": {
				"workspaces": [
					{"workspace_id": "w1", "label": "run workspace"}
				],
				"tabs": [
					{"tab_id": "w1:t1", "workspace_id": "w1", "label": "1"}
				],
				"panes": [
					{"pane_id": "w1:p1", "tab_id": "w1:t1", "workspace_id": "w1", "terminal_id": "term-live-1", "cwd": "/repo", "agent": "claude", "agent_status": "working"},
					{"pane_id": "w1:p2", "tab_id": "w1:t1", "workspace_id": "w1", "terminal_id": "term-live-2", "cwd": "/repo", "agent": "devin", "agent_status": "idle"},
					{"pane_id": "w1:p3", "tab_id": "w1:t1", "workspace_id": "w1", "terminal_id": "term-live-3", "cwd": "/repo", "agent_status": "unknown"}
				],
				"agents": [
					{"pane_id": "w1:p1", "agent": "claude", "name": "coder-1", "agent_status": "working"},
					{"pane_id": "w1:p2", "agent": "devin", "name": "devin-1", "agent_status": "idle"}
				]
			}
		}
	}`)
	snap, err := ParseSnapshot(raw)
	if err != nil {
		t.Fatalf("ParseSnapshot failed: %v", err)
	}
	st := State{
		ByPaneID: map[string]RoleMeta{
			// verified: recorded terminal_id matches the live pane
			"w1:p1": {Role: "coder", RunID: "run-1", WorkItemID: "wi-1", AttemptID: "att-1", TerminalID: "term-live-1"},
			// stale: pane ID was reused, terminal_id differs
			"w1:p2": {Role: "reviewer", RunID: "run-1", AttemptID: "att-2", TerminalID: "term-old-2"},
			// missing anchor: run identity without terminal_id
			"w1:p3": {Role: "runner", RunID: "run-1", AttemptID: "att-3"},
		},
		ByAgentName: map[string]RoleMeta{
			// different run entirely
			"devin-1": {Role: "reviewer", RunID: "run-2", AttemptID: "att-4", TerminalID: "term-live-2"},
		},
	}
	return snap, st
}

func TestFilterRunIDVerifiedMatch(t *testing.T) {
	snap, st := runFilterFixture(t)
	entries := BuildEntries(snap, st)

	got := FilterEntries(entries, Filter{RunID: "run-1"})
	if len(got) != 1 || got[0].PaneID != "w1:p1" {
		t.Fatalf("Filter{RunID: run-1} = %+v, want only w1:p1", got)
	}

	got = FilterEntries(entries, Filter{RunID: "run-1", AgentsOnly: true})
	if len(got) != 1 || got[0].PaneID != "w1:p1" || got[0].AgentKind != "claude" {
		t.Fatalf("Filter{RunID: run-1, AgentsOnly} = %+v, want only w1:p1", got)
	}

	got = FilterEntries(entries, Filter{RunID: "run-2"})
	if len(got) != 0 {
		t.Fatalf("Filter{RunID: run-2} = %+v, want empty (w1:p2's pane meta shadows the agent-name run-2 entry and its anchor is stale)", got)
	}
}

func TestFilterRunIDExcludesStaleMissingAndAbsent(t *testing.T) {
	snap, st := runFilterFixture(t)
	entries := BuildEntries(snap, st)

	// w1:p2 recorded terminal_id differs from live (pane reuse) -> excluded.
	// w1:p3 recorded terminal_id is empty -> excluded.
	// A state entry whose pane is absent from the snapshot never builds an
	// Entry at all -> excluded.
	st.ByPaneID["w9:p9"] = RoleMeta{Role: "ghost", RunID: "run-1", AttemptID: "att-5", TerminalID: "term-live-1"}
	entries = BuildEntries(snap, st)

	got := FilterEntries(entries, Filter{RunID: "run-1"})
	if len(got) != 1 || got[0].PaneID != "w1:p1" {
		t.Fatalf("stale/missing/absent entries must be excluded, got %+v", got)
	}
	for _, e := range got {
		if e.PaneID == "w1:p2" || e.PaneID == "w1:p3" || e.PaneID == "w9:p9" {
			t.Fatalf("excluded pane %s leaked into results: %+v", e.PaneID, got)
		}
	}
}

func TestFilterRunIDNoFilterKeepsAll(t *testing.T) {
	snap, st := runFilterFixture(t)
	entries := BuildEntries(snap, st)
	got := FilterEntries(entries, Filter{})
	if len(got) != len(entries) {
		t.Fatalf("empty RunID filter changed results: %d -> %d", len(entries), len(got))
	}
}

func runWorkflowFilterFixture(t *testing.T) (Snapshot, State) {
	t.Helper()
	raw := []byte(`{
		"result": {
			"snapshot": {
				"workspaces": [
					{"workspace_id": "w1", "label": "run workspace"}
				],
				"tabs": [
					{"tab_id": "w1:t1", "workspace_id": "w1", "label": "1"}
				],
				"panes": [
					{"pane_id": "w1:p1", "tab_id": "w1:t1", "workspace_id": "w1", "terminal_id": "term-live-1", "cwd": "/repo", "agent": "claude", "agent_status": "working"},
					{"pane_id": "w1:p2", "tab_id": "w1:t1", "workspace_id": "w1", "terminal_id": "term-live-2", "cwd": "/repo", "agent": "devin", "agent_status": "idle"},
					{"pane_id": "w1:p3", "tab_id": "w1:t1", "workspace_id": "w1", "terminal_id": "term-live-3", "cwd": "/repo", "agent_status": "unknown"}
				],
				"agents": [
					{"pane_id": "w1:p1", "agent": "claude", "name": "coder-1", "agent_status": "working"},
					{"pane_id": "w1:p2", "agent": "devin", "name": "devin-1", "agent_status": "idle"}
				]
			}
		}
	}`)
	snap, err := ParseSnapshot(raw)
	if err != nil {
		t.Fatalf("ParseSnapshot failed: %v", err)
	}
	st := State{
		ByPaneID: map[string]RoleMeta{
			// verified: workflow + run under matching terminal_id anchor
			"w1:p1": {Role: "coder", Workflow: "flow", Slot: "coder", RunID: "run-1", AttemptID: "att-1", TerminalID: "term-live-1"},
			// stale: pane ID was reused, terminal_id differs
			"w1:p2": {Role: "reviewer", Workflow: "flow", Slot: "reviewer", RunID: "run-1", AttemptID: "att-2", TerminalID: "term-old-2"},
			// different workflow entirely
			"w1:p3": {Role: "runner", Workflow: "other", RunID: "run-9", AttemptID: "att-3", TerminalID: "term-live-3"},
		},
	}
	return snap, st
}

func TestFilterWorkflowVerifiedMatch(t *testing.T) {
	snap, st := runWorkflowFilterFixture(t)
	entries := BuildEntries(snap, st)

	got := FilterEntries(entries, Filter{Workflow: "flow"})
	if len(got) != 1 || got[0].PaneID != "w1:p1" {
		t.Fatalf("Filter{Workflow: flow} = %+v, want only w1:p1", got)
	}

	// --workflow combines with --run: both must verify against the anchor.
	got = FilterEntries(entries, Filter{Workflow: "flow", RunID: "run-1"})
	if len(got) != 1 || got[0].PaneID != "w1:p1" {
		t.Fatalf("Filter{Workflow: flow, RunID: run-1} = %+v, want only w1:p1", got)
	}

	got = FilterEntries(entries, Filter{Workflow: "flow", RunID: "run-9"})
	if len(got) != 0 {
		t.Fatalf("Filter{Workflow: flow, RunID: run-9} = %+v, want empty", got)
	}

	got = FilterEntries(entries, Filter{Workflow: "flow", AgentsOnly: true})
	if len(got) != 1 || got[0].PaneID != "w1:p1" {
		t.Fatalf("Filter{Workflow: flow, AgentsOnly} = %+v, want only w1:p1", got)
	}
}

func TestFilterWorkflowExcludesStaleMissingAndUnknown(t *testing.T) {
	snap, st := runWorkflowFilterFixture(t)

	// A workflow entry with no terminal_id anchor must be excluded.
	meta := st.ByPaneID["w1:p3"]
	meta.TerminalID = ""
	st.ByPaneID["w1:p3"] = meta
	// A workflow entry whose pane is absent from the snapshot never builds
	// an Entry at all.
	st.ByPaneID["w9:p9"] = RoleMeta{Role: "ghost", Workflow: "flow", RunID: "run-1", TerminalID: "term-live-1"}
	entries := BuildEntries(snap, st)

	got := FilterEntries(entries, Filter{Workflow: "flow"})
	if len(got) != 1 || got[0].PaneID != "w1:p1" {
		t.Fatalf("stale/missing-anchor/absent entries must be excluded, got %+v", got)
	}

	// Unknown workflow names simply return zero matches.
	got = FilterEntries(entries, Filter{Workflow: "ghost"})
	if len(got) != 0 {
		t.Fatalf("Filter{Workflow: ghost} = %+v, want empty", got)
	}
}

func TestFilterWorkflowNoFilterKeepsAll(t *testing.T) {
	snap, st := runWorkflowFilterFixture(t)
	entries := BuildEntries(snap, st)
	got := FilterEntries(entries, Filter{})
	if len(got) != len(entries) {
		t.Fatalf("empty Workflow filter changed results: %d -> %d", len(entries), len(got))
	}
}
