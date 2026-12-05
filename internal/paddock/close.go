package paddock

import (
	"context"
	"errors"
	"fmt"
	"os"
)

type CloseRequest struct {
	Target     string
	Force      bool
	StateFile  string
	SelfPaneID string
}

type CloseResult struct {
	PaneID    string `json:"pane_id"`
	AgentName string `json:"agent_name,omitempty"`
	Role      string `json:"role,omitempty"`
}

func Close(ctx context.Context, req CloseRequest) (CloseResult, error) {
	if os.Getenv("HERDR_ENV") != "1" {
		return CloseResult{}, errors.New("not running inside Herdr (HERDR_ENV != 1)")
	}
	snap, err := FetchSnapshot(ctx)
	if err != nil {
		return CloseResult{}, err
	}
	st, err := LoadState(req.StateFile)
	if err != nil {
		return CloseResult{}, err
	}
	res, err := ResolveCloseTarget(snap, st, req.Target, req.SelfPaneID, req.Force)
	if err != nil {
		return CloseResult{}, err
	}
	if _, err := runCmd(ctx, "herdr", "pane", "close", res.PaneID); err != nil {
		return CloseResult{}, err
	}
	cleanupState(&st, res.PaneID, res.AgentName)
	if err := SaveState(req.StateFile, st); err != nil {
		return res, fmt.Errorf("closed pane %s but failed to update state: %w", res.PaneID, err)
	}
	return res, nil
}

func ResolveCloseTarget(snap Snapshot, st State, target, selfPaneID string, force bool) (CloseResult, error) {
	entry, ok := findTargetEntry(BuildEntries(snap, st), target)
	if !ok {
		return CloseResult{}, fmt.Errorf("target %q not found in Herdr snapshot", target)
	}
	if selfPaneID != "" && entry.PaneID == selfPaneID {
		return CloseResult{}, fmt.Errorf("refusing to close current pane %s", entry.PaneID)
	}
	if !force && !isManagedInState(st, entry.PaneID, entry.AgentName) {
		return CloseResult{}, fmt.Errorf("pane %s is not managed by paddock (pass --force to close anyway)", entry.PaneID)
	}
	if !force && isActiveAgentStatus(entry.AgentKind, entry.AgentStatus) {
		return CloseResult{}, fmt.Errorf("refusing to close pane %s: agent is %q (wait for idle/done or pass --force)", entry.PaneID, entry.AgentStatus)
	}
	return CloseResult{PaneID: entry.PaneID, AgentName: entry.AgentName, Role: entry.Role}, nil
}

func isActiveAgentStatus(kind, status string) bool {
	if kind == "" {
		return false
	}
	return status == "working" || status == "blocked"
}

func findTargetEntry(entries []Entry, target string) (Entry, bool) {
	for _, e := range entries {
		if e.PaneID == target || (e.AgentName != "" && e.AgentName == target) {
			return e, true
		}
	}
	return Entry{}, false
}

func isManagedInState(st State, paneID, agentName string) bool {
	if _, ok := st.ByPaneID[paneID]; ok {
		return true
	}
	if agentName != "" {
		if _, ok := st.ByAgentName[agentName]; ok {
			return true
		}
	}
	return false
}

func cleanupState(st *State, paneID, agentName string) {
	UnsetRole(st, paneID)
	if agentName != "" {
		UnsetRole(st, agentName)
	}
}
