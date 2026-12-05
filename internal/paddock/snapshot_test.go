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

	roles := RoleRegistry{
		ByPaneID: map[string]RoleMeta{
			"w1Q:p1": {Role: "researcher", Purpose: "investigate trust policy"},
		},
		ByAgentName: map[string]RoleMeta{
			"devin-reviewer": {Role: "reviewer", Purpose: "check diff"},
		},
	}

	entries := BuildEntries(snap, roles)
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
