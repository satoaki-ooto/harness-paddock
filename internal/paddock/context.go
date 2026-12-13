package paddock

import (
	"context"
	"errors"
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

// Sentinel errors classifying ResolvePaneContext failures so callers (e.g.
// the pre-push hook) can distinguish failure modes via errors.Is without
// parsing message text. Each wraps the corresponding existing error return;
// the check order, message text, and success contract are unchanged.
var (
	ErrOutsideHerdr   = errors.New("not running inside Herdr")
	ErrEmptyPaneID    = errors.New("HERDR_PANE_ID is not set")
	ErrPaneUntracked  = errors.New("pane is not tracked")
	ErrSnapshotFailed = errors.New("fetch live snapshot failed")
	ErrPaneStale      = errors.New("stale identity")
)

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
		return PaneContext{}, fmt.Errorf("%w (HERDR_ENV != 1); consulted state file: %s", ErrOutsideHerdr, statePath)
	}
	if paneID == "" {
		return PaneContext{}, fmt.Errorf("%w; consulted state file: %s", ErrEmptyPaneID, statePath)
	}
	st, err := LoadState(statePath)
	if err != nil {
		return PaneContext{}, err
	}
	meta, ok := st.ByPaneID[paneID]
	if !ok {
		if _, named := st.ByAgentName[paneID]; named {
			return PaneContext{}, fmt.Errorf("%w: pane %s matches an agent-name entry in state file %s, but context resolves by pane ID only", ErrPaneUntracked, paneID, statePath)
		}
		return PaneContext{}, fmt.Errorf("%w: pane %s is not tracked in state file %s", ErrPaneUntracked, paneID, statePath)
	}
	snap, err := fetchSnapshot(ctx)
	if err != nil {
		return PaneContext{}, fmt.Errorf("%w for pane %s (state file %s): %w", ErrSnapshotFailed, paneID, statePath, err)
	}
	var live *Pane
	for i := range snap.Panes {
		if snap.Panes[i].PaneID == paneID {
			live = &snap.Panes[i]
			break
		}
	}
	if live == nil {
		return PaneContext{}, fmt.Errorf("%w: pane %s not found in live Herdr snapshot (state file %s)", ErrPaneStale, paneID, statePath)
	}
	if meta.TerminalID == "" {
		return PaneContext{}, fmt.Errorf("%w: pane %s in state file %s has no recorded terminal_id", ErrPaneStale, paneID, statePath)
	}
	if meta.TerminalID != live.TerminalID {
		return PaneContext{}, fmt.Errorf("%w: recorded terminal_id %q for pane %s does not match live %q (state file %s)", ErrPaneStale, meta.TerminalID, paneID, live.TerminalID, statePath)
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
