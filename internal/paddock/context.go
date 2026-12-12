package paddock

import (
	"context"
	"fmt"
	"os"
)

// PaneContext is the verified self-identity of the calling pane, resolved
// from state.json and anchored to the live Herdr snapshot's terminal_id.
type PaneContext struct {
	PaneID     string `json:"pane_id"`
	Role       string `json:"role"`
	Purpose    string `json:"purpose,omitempty"`
	Workflow   string `json:"workflow,omitempty"`
	Slot       string `json:"slot,omitempty"`
	RunID      string `json:"run_id,omitempty"`
	WorkItemID string `json:"wi_id,omitempty"`
	AttemptID  string `json:"attempt_id,omitempty"`
	ParentRun  string `json:"parent_run,omitempty"`
	Ref        string `json:"ref,omitempty"`
	Mode       string `json:"mode,omitempty"`
}

// ResolvePaneContext resolves paneID's recorded identity from the state file
// at statePath (an empty statePath resolves via DefaultStatePath). It fails
// closed: the recorded terminal_id anchor must be present and match the live
// snapshot's terminal_id for the pane, and every error names the consulted
// statePath. Checks run in a fixed order — HERDR_ENV, paneID, state load,
// ByPaneID lookup, snapshot fetch, terminal_id verification — so failures are
// deterministic and the snapshot is never fetched for untracked panes.
func ResolvePaneContext(ctx context.Context, statePath, paneID string, fetchSnapshot func(context.Context) (Snapshot, error)) (PaneContext, error) {
	if statePath == "" {
		statePath = DefaultStatePath()
	}
	if os.Getenv("HERDR_ENV") != "1" {
		return PaneContext{}, fmt.Errorf("not running inside Herdr (HERDR_ENV != 1); consulted state file: %s", statePath)
	}
	if paneID == "" {
		return PaneContext{}, fmt.Errorf("HERDR_PANE_ID is not set; consulted state file: %s", statePath)
	}
	st, err := LoadState(statePath)
	if err != nil {
		return PaneContext{}, err
	}
	meta, ok := st.ByPaneID[paneID]
	if !ok {
		if _, named := st.ByAgentName[paneID]; named {
			return PaneContext{}, fmt.Errorf("pane %s matches an agent-name entry in state file %s, but context resolves by pane ID only", paneID, statePath)
		}
		return PaneContext{}, fmt.Errorf("pane %s is not tracked in state file %s", paneID, statePath)
	}
	snap, err := fetchSnapshot(ctx)
	if err != nil {
		return PaneContext{}, fmt.Errorf("fetch live snapshot for pane %s (state file %s): %w", paneID, statePath, err)
	}
	var live *Pane
	for i := range snap.Panes {
		if snap.Panes[i].PaneID == paneID {
			live = &snap.Panes[i]
			break
		}
	}
	if live == nil {
		return PaneContext{}, fmt.Errorf("pane %s not found in live Herdr snapshot (state file %s)", paneID, statePath)
	}
	if meta.TerminalID == "" {
		return PaneContext{}, fmt.Errorf("stale identity: pane %s in state file %s has no recorded terminal_id", paneID, statePath)
	}
	if meta.TerminalID != live.TerminalID {
		return PaneContext{}, fmt.Errorf("stale identity: recorded terminal_id %q for pane %s does not match live %q (state file %s)", meta.TerminalID, paneID, live.TerminalID, statePath)
	}
	return PaneContext{
		PaneID:     paneID,
		Role:       meta.Role,
		Purpose:    meta.Purpose,
		Workflow:   meta.Workflow,
		Slot:       meta.Slot,
		RunID:      meta.RunID,
		WorkItemID: meta.WorkItemID,
		AttemptID:  meta.AttemptID,
		ParentRun:  meta.ParentRun,
		Ref:        meta.Ref,
		Mode:       meta.Mode,
	}, nil
}
