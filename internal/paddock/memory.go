package paddock

import (
	"context"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"
)

// MemoryAddRequest carries the `pdk memory add` flags. Empty string means
// unset on every field.
type MemoryAddRequest struct {
	Type       string
	Body       string
	RunID      string
	WorkItemID string
	Refs       []string
	Role       string
	Mode       string
	LedgerDir  string
	StateFile  string
	PaneID     string
	CWD        string
}

// MemoryListRequest carries the `pdk memory list` flags. Empty string means
// unset on every field; an empty RunID lists memory across all runs.
type MemoryListRequest struct {
	RunID      string
	WorkItemID string
	Type       string
	LedgerDir  string
	CWD        string
}

// memoryTypes is the closed set of derived-memory kinds accepted by
// `pdk memory add` and usable as a `pdk memory list` filter.
var memoryTypes = map[string]bool{
	"decision": true,
	"nit":      true,
	"handoff":  true,
}

// AddMemory validates req, resolves the caller's identity (verified pane
// context under HERDR_ENV=1 with best-effort fallback to explicit flags),
// resolves the repo key (git common dir, or canonical cwd outside git), and
// appends a kind="memory" event to the run's ledger. Unlike verdict record,
// memory notes never fail closed on a stale pane: they are advisory and do
// not feed Join Gate evaluation.
func AddMemory(ctx context.Context, req MemoryAddRequest, fetchSnapshot func(context.Context) (Snapshot, error)) (Event, string, error) {
	if err := validateMemoryAddInput(req); err != nil {
		return Event{}, "", err
	}
	ev, err := resolveMemoryIdentity(ctx, req, fetchSnapshot)
	if err != nil {
		return Event{}, "", err
	}
	cwd := req.CWD
	if cwd == "" {
		cwd = "."
	}
	repoKey, err := ResolveRepoKeyOrCWD(ctx, cwd)
	if err != nil {
		return Event{}, "", err
	}
	ledgerRoot := req.LedgerDir
	if ledgerRoot == "" {
		ledgerRoot = DefaultLedgerRoot()
	}
	ev.Kind = "memory"
	ev.MemoryType = req.Type
	ev.Body = req.Body
	ev.Refs = req.Refs
	return WriteEvent(ledgerRoot, repoKey, ev)
}

// ListMemory returns the kind="memory" events matching the optional
// run_id/wi_id/memory_type filters in LoadRunEvents' deterministic order.
// An empty RunID scans every run of the resolved repo. The result is always
// a non-nil slice so --json encodes [] rather than null.
func ListMemory(ctx context.Context, req MemoryListRequest) ([]Event, error) {
	if err := validateMemoryListInput(req); err != nil {
		return nil, err
	}
	cwd := req.CWD
	if cwd == "" {
		cwd = "."
	}
	repoKey, err := ResolveRepoKeyOrCWD(ctx, cwd)
	if err != nil {
		return nil, err
	}
	ledgerRoot := req.LedgerDir
	if ledgerRoot == "" {
		ledgerRoot = DefaultLedgerRoot()
	}
	var events []Event
	if req.RunID != "" {
		events, err = LoadRunEvents(ledgerRoot, repoKey, req.RunID)
	} else {
		events, err = LoadAllRunEvents(ledgerRoot, repoKey)
	}
	if err != nil {
		return nil, err
	}
	out := []Event{}
	for _, ev := range events {
		if ev.Kind != "memory" {
			continue
		}
		if req.WorkItemID != "" && ev.WorkItemID != req.WorkItemID {
			continue
		}
		if req.Type != "" && ev.MemoryType != req.Type {
			continue
		}
		out = append(out, ev)
	}
	return out, nil
}

// validateMemoryAddInput checks every flag that is invalid regardless of
// provenance: --type, --body, identifier syntax for --run/--wi, --mode, and
// each --ref.
func validateMemoryAddInput(req MemoryAddRequest) error {
	if !memoryTypes[req.Type] {
		return fmt.Errorf("%w: --type must be \"decision\", \"nit\", or \"handoff\", got %q", ErrInvalidInput, req.Type)
	}
	if strings.TrimSpace(req.Body) == "" {
		return fmt.Errorf("%w: --body must not be empty", ErrInvalidInput)
	}
	if !utf8.ValidString(req.Body) {
		return fmt.Errorf("%w: --body must be valid UTF-8", ErrInvalidInput)
	}
	if req.RunID != "" {
		if err := ValidateIdentifier(req.RunID); err != nil {
			return fmt.Errorf("%w: --run: %v", ErrInvalidInput, err)
		}
	}
	if req.WorkItemID != "" {
		if err := ValidateIdentifier(req.WorkItemID); err != nil {
			return fmt.Errorf("%w: --wi: %v", ErrInvalidInput, err)
		}
	}
	if req.Mode != "" && req.Mode != "fleet" && req.Mode != "swarm" {
		return fmt.Errorf("%w: --mode must be \"fleet\" or \"swarm\", got %q", ErrInvalidInput, req.Mode)
	}
	if !utf8.ValidString(req.Role) {
		return fmt.Errorf("%w: --role must be valid UTF-8", ErrInvalidInput)
	}
	for _, ref := range req.Refs {
		if !utf8.ValidString(ref) {
			return fmt.Errorf("%w: --ref must be valid UTF-8", ErrInvalidInput)
		}
		if err := validateRef(ref); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
	}
	return nil
}

// validateMemoryListInput checks optional --run/--wi identifier syntax and
// the --type filter against the closed memory type set.
func validateMemoryListInput(req MemoryListRequest) error {
	if req.RunID != "" {
		if err := ValidateIdentifier(req.RunID); err != nil {
			return fmt.Errorf("%w: --run: %v", ErrInvalidInput, err)
		}
	}
	if req.WorkItemID != "" {
		if err := ValidateIdentifier(req.WorkItemID); err != nil {
			return fmt.Errorf("%w: --wi: %v", ErrInvalidInput, err)
		}
	}
	if req.Type != "" && !memoryTypes[req.Type] {
		return fmt.Errorf("%w: --type must be \"decision\", \"nit\", or \"handoff\", got %q", ErrInvalidInput, req.Type)
	}
	return nil
}

// resolveMemoryIdentity fills the identity fields of the memory event. Under
// HERDR_ENV=1 a verified pane context supplies defaults that explicit flags
// may override; an untracked or stale pane falls back to explicit flags
// without failing. Outside Herdr only explicit flags apply, and pane-scoped
// attributes (attempt_id, workflow, slot, pane_id) always stay empty.
// Provenance intentionally stays empty on kind="memory" events.
func resolveMemoryIdentity(ctx context.Context, req MemoryAddRequest, fetchSnapshot func(context.Context) (Snapshot, error)) (Event, error) {
	ev := memoryEventFromFlags(req)
	if os.Getenv("HERDR_ENV") == "1" {
		if pc, err := ResolvePaneContext(ctx, req.StateFile, req.PaneID, fetchSnapshot); err == nil {
			ev = memoryEventFromPane(pc, req)
		}
	}
	if ev.RunID == "" {
		return Event{}, fmt.Errorf("%w: --run is required when no verified pane run_id is available", ErrInvalidInput)
	}
	if ev.OriginMode == "" {
		ev.OriginMode = "fleet"
	}
	return ev, nil
}

// memoryEventFromFlags builds the event identity from explicit flags only.
// PaneID, Workflow, Slot, and AttemptID remain empty.
func memoryEventFromFlags(req MemoryAddRequest) Event {
	return Event{
		RunID:      req.RunID,
		WorkItemID: req.WorkItemID,
		ActorRole:  req.Role,
		OriginMode: req.Mode,
	}
}

// memoryEventFromPane builds the event identity from the verified pane
// context. A --run naming a different run clears every pane-derived
// attribute so another run's ledger is never polluted with this pane's
// attempt_id/workflow/slot/pane_id; explicit flags then stand alone. On the
// pane's own run, explicit non-empty --wi/--role/--mode override the
// recorded defaults, and a --role differing from the pane role clears slot
// to avoid an actor_role/slot contradiction.
func memoryEventFromPane(pc PaneContext, req MemoryAddRequest) Event {
	if req.RunID != "" && req.RunID != pc.RunID {
		return memoryEventFromFlags(req)
	}
	ev := Event{
		RunID:      pc.RunID,
		WorkItemID: pc.WorkItemID,
		AttemptID:  pc.AttemptID,
		Workflow:   pc.Workflow,
		Slot:       pc.Slot,
		ActorRole:  pc.Role,
		OriginMode: pc.Mode,
		PaneID:     pc.PaneID,
	}
	if req.WorkItemID != "" {
		ev.WorkItemID = req.WorkItemID
	}
	if req.Role != "" {
		ev.ActorRole = req.Role
		if req.Role != pc.Role {
			ev.Slot = ""
		}
	}
	if req.Mode != "" {
		ev.OriginMode = req.Mode
	}
	return ev
}
