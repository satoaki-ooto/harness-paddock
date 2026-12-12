package paddock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type snapshotEnvelope struct {
	Result struct {
		Snapshot Snapshot `json:"snapshot"`
	} `json:"result"`
}

type Snapshot struct {
	FocusedWorkspaceID string      `json:"focused_workspace_id"`
	FocusedTabID       string      `json:"focused_tab_id"`
	FocusedPaneID      string      `json:"focused_pane_id"`
	Workspaces         []Workspace `json:"workspaces"`
	Tabs               []Tab       `json:"tabs"`
	Panes              []Pane      `json:"panes"`
	Agents             []Agent     `json:"agents"`
}

type Workspace struct {
	WorkspaceID string    `json:"workspace_id"`
	Label       string    `json:"label"`
	Number      int       `json:"number"`
	ActiveTabID string    `json:"active_tab_id"`
	AgentStatus string    `json:"agent_status"`
	Focused     bool      `json:"focused"`
	Worktree    *Worktree `json:"worktree,omitempty"`
}

type Worktree struct {
	CheckoutPath     string `json:"checkout_path"`
	IsLinkedWorktree bool   `json:"is_linked_worktree"`
	RepoName         string `json:"repo_name"`
	RepoRoot         string `json:"repo_root"`
}

type Tab struct {
	TabID       string `json:"tab_id"`
	WorkspaceID string `json:"workspace_id"`
	Label       string `json:"label"`
	Number      int    `json:"number"`
	Focused     bool   `json:"focused"`
}

type Pane struct {
	PaneID                string        `json:"pane_id"`
	TabID                 string        `json:"tab_id"`
	WorkspaceID           string        `json:"workspace_id"`
	TerminalID            string        `json:"terminal_id"`
	CWD                   string        `json:"cwd"`
	Focused               bool          `json:"focused"`
	Agent                 string        `json:"agent,omitempty"`
	AgentStatus           string        `json:"agent_status"`
	AgentSession          *AgentSession `json:"agent_session,omitempty"`
	TerminalTitleStripped string        `json:"terminal_title_stripped"`
}

type Agent struct {
	PaneID       string        `json:"pane_id"`
	TabID        string        `json:"tab_id"`
	WorkspaceID  string        `json:"workspace_id"`
	Kind         string        `json:"agent"`
	Name         string        `json:"name,omitempty"`
	Status       string        `json:"agent_status"`
	Focused      bool          `json:"focused"`
	AgentSession *AgentSession `json:"agent_session,omitempty"`
}

type AgentSession struct {
	Value string `json:"value"`
}

type Entry struct {
	WorkspaceID      string `json:"workspace_id"`
	WorkspaceLabel   string `json:"workspace_label"`
	RepoName         string `json:"repo_name,omitempty"`
	WorktreePath     string `json:"worktree_path,omitempty"`
	IsLinkedWorktree bool   `json:"is_linked_worktree,omitempty"`
	TabID            string `json:"tab_id"`
	TabLabel         string `json:"tab_label"`
	PaneID           string `json:"pane_id"`
	CWD              string `json:"cwd"`
	Focused          bool   `json:"focused"`
	AgentKind        string `json:"agent_kind,omitempty"`
	AgentName        string `json:"agent_name,omitempty"`
	AgentStatus      string `json:"agent_status"`
	SessionID        string `json:"session_id,omitempty"`
	Role             string `json:"role,omitempty"`
	Purpose          string `json:"purpose,omitempty"`
	// runID and workflow are the recorded identity fields, exposed only when
	// the entry's terminal_id anchor verifies against the live pane. Internal
	// to BuildEntries/FilterEntries; never serialized.
	runID    string
	workflow string
}

type Filter struct {
	Workspace  string
	Worktree   string
	Role       string
	Kind       string
	RunID      string
	Workflow   string
	AgentsOnly bool
}

func FetchSnapshot(ctx context.Context) (Snapshot, error) {
	if os.Getenv("HERDR_ENV") != "1" {
		return Snapshot{}, errors.New("not running inside Herdr (HERDR_ENV != 1)")
	}
	cmd := exec.CommandContext(ctx, "herdr", "api", "snapshot")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return Snapshot{}, fmt.Errorf("herdr api snapshot: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return ParseSnapshot(stdout.Bytes())
}

func ParseSnapshot(data []byte) (Snapshot, error) {
	var env snapshotEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return Snapshot{}, fmt.Errorf("parse herdr snapshot: %w", err)
	}
	return env.Result.Snapshot, nil
}

func BuildEntries(snap Snapshot, st State) []Entry {
	workspaces := indexWorkspaces(snap.Workspaces)
	tabs := indexTabs(snap.Tabs)
	agents := indexAgents(snap.Agents)

	entries := make([]Entry, 0, len(snap.Panes))
	for _, p := range snap.Panes {
		entries = append(entries, buildEntry(p, workspaces[p.WorkspaceID], tabs[p.TabID], agents[p.PaneID], st))
	}
	return entries
}

func FilterEntries(entries []Entry, f Filter) []Entry {
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if matchesFilter(e, f) {
			out = append(out, e)
		}
	}
	return out
}

func matchesFilter(e Entry, f Filter) bool {
	if f.AgentsOnly && e.AgentKind == "" {
		return false
	}
	if f.Workspace != "" && e.WorkspaceID != f.Workspace && e.WorkspaceLabel != f.Workspace {
		return false
	}
	if f.Worktree != "" && filepath.Clean(e.WorktreePath) != filepath.Clean(f.Worktree) {
		return false
	}
	if f.Role != "" && e.Role != f.Role {
		return false
	}
	if f.Kind != "" && e.AgentKind != f.Kind {
		return false
	}
	if f.RunID != "" && e.runID != f.RunID {
		return false
	}
	if f.Workflow != "" && e.workflow != f.Workflow {
		return false
	}
	return true
}

func indexWorkspaces(list []Workspace) map[string]Workspace {
	m := make(map[string]Workspace, len(list))
	for _, w := range list {
		m[w.WorkspaceID] = w
	}
	return m
}

func indexTabs(list []Tab) map[string]Tab {
	m := make(map[string]Tab, len(list))
	for _, t := range list {
		m[t.TabID] = t
	}
	return m
}

func indexAgents(list []Agent) map[string]Agent {
	m := make(map[string]Agent, len(list))
	for _, a := range list {
		m[a.PaneID] = a
	}
	return m
}

func buildEntry(p Pane, w Workspace, t Tab, a Agent, st State) Entry {
	e := Entry{
		WorkspaceID:    p.WorkspaceID,
		WorkspaceLabel: w.Label,
		TabID:          p.TabID,
		TabLabel:       t.Label,
		PaneID:         p.PaneID,
		CWD:            p.CWD,
		Focused:        p.Focused,
		AgentKind:      p.Agent,
		AgentStatus:    p.AgentStatus,
	}
	applyWorktree(&e, w.Worktree)
	applyAgent(&e, a, p.AgentSession)
	applyRole(&e, st, p.TerminalID)
	return e
}

func applyWorktree(e *Entry, wt *Worktree) {
	if wt == nil {
		return
	}
	e.RepoName = wt.RepoName
	e.WorktreePath = wt.CheckoutPath
	e.IsLinkedWorktree = wt.IsLinkedWorktree
}

func applyAgent(e *Entry, a Agent, paneSession *AgentSession) {
	if a.Kind != "" {
		e.AgentKind = a.Kind
	}
	if a.Name != "" {
		e.AgentName = a.Name
	}
	if a.Status != "" {
		e.AgentStatus = a.Status
	}
	if a.AgentSession != nil && a.AgentSession.Value != "" {
		e.SessionID = a.AgentSession.Value
		return
	}
	if paneSession != nil {
		e.SessionID = paneSession.Value
	}
}

func applyRole(e *Entry, st State, liveTerminalID string) {
	if meta, ok := st.ByPaneID[e.PaneID]; ok {
		e.Role = meta.Role
		e.Purpose = meta.Purpose
		e.runID = verifiedRunID(meta, liveTerminalID)
		e.workflow = verifiedWorkflow(meta, liveTerminalID)
		return
	}
	if e.AgentName != "" {
		if meta, ok := st.ByAgentName[e.AgentName]; ok {
			e.Role = meta.Role
			e.Purpose = meta.Purpose
			e.runID = verifiedRunID(meta, liveTerminalID)
			e.workflow = verifiedWorkflow(meta, liveTerminalID)
		}
	}
}

// terminalAnchorVerified reports whether the recorded terminal_id anchor is
// present and matches the live pane's terminal_id.
func terminalAnchorVerified(meta RoleMeta, liveTerminalID string) bool {
	return meta.TerminalID != "" && meta.TerminalID == liveTerminalID
}

// verifiedRunID returns meta.RunID only when the recorded terminal_id anchor
// is present and matches the live pane's terminal_id; mismatched, missing, or
// empty anchors yield "" so --run filtering excludes the stale entry.
func verifiedRunID(meta RoleMeta, liveTerminalID string) string {
	if meta.RunID == "" || !terminalAnchorVerified(meta, liveTerminalID) {
		return ""
	}
	return meta.RunID
}

// verifiedWorkflow returns meta.Workflow only when the recorded terminal_id
// anchor is present and matches the live pane's terminal_id, so --workflow
// filtering excludes stale entries the same way --run does.
func verifiedWorkflow(meta RoleMeta, liveTerminalID string) string {
	if meta.Workflow == "" || !terminalAnchorVerified(meta, liveTerminalID) {
		return ""
	}
	return meta.Workflow
}
