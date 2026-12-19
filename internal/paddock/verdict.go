package paddock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// ErrInvalidInput marks verdict request failures caused by bad or
// contradictory user input. The CLI maps it to exit code 2; every other
// error (git resolution, pane-context fail-closed, ledger I/O) exits 1.
var ErrInvalidInput = errors.New("invalid input")

// VerdictRecordRequest carries the `pdk verdict record` flags. Empty string
// means unset on every field.
type VerdictRecordRequest struct {
	SHA        string
	Result     string
	RunID      string
	WorkItemID string
	Target     string
	Summary    string
	Role       string
	Slot       string
	Mode       string
	LedgerDir  string
	StateFile  string
	PaneID     string
	CWD        string
}

// VerdictListRequest carries the `pdk verdict list` flags. Empty string
// means unset on every field.
type VerdictListRequest struct {
	RunID      string
	WorkItemID string
	SHA        string
	LedgerDir  string
	CWD        string
}

// RecordVerdict validates req, resolves the caller's provenance, normalizes
// the commit SHA and repo key, and appends a kind="verdict" event to the
// run's ledger. Under HERDR_ENV=1 the pane identity is verified via
// ResolvePaneContext: explicit flags may confirm but never contradict a
// non-empty recorded identity field, --wi and --mode may backfill empty
// pane fields, and --run, --role, and --slot never backfill; outside Herdr
// the explicit --run and --role flags supply asserted provenance.
func RecordVerdict(ctx context.Context, req VerdictRecordRequest, fetchSnapshot func(context.Context) (Snapshot, error)) (Event, string, error) {
	if err := validateVerdictRecordInput(req); err != nil {
		return Event{}, "", err
	}
	ev, err := resolveVerdictProvenance(ctx, req, fetchSnapshot)
	if err != nil {
		return Event{}, "", err
	}
	cwd := req.CWD
	if cwd == "" {
		cwd = "."
	}
	sha, err := NormalizeCommitSHA(ctx, cwd, req.SHA)
	if err != nil {
		return Event{}, "", err
	}
	repoKey, err := ResolveRepoKey(ctx, cwd)
	if err != nil {
		return Event{}, "", err
	}
	ev.Kind = "verdict"
	ev.Verdict = req.Result
	ev.CommitSHA = sha
	ev.Target = verdictTarget(req.Target)
	ev.Summary = req.Summary

	ledgerRoot := req.LedgerDir
	if ledgerRoot == "" {
		ledgerRoot = DefaultLedgerRoot()
	}
	return WriteEvent(ledgerRoot, repoKey, ev)
}

// ListVerdicts returns the run's kind="verdict" events matching the optional
// wi_id and commit_sha filters in LoadRunEvents' deterministic order.
func ListVerdicts(ctx context.Context, req VerdictListRequest) ([]Event, error) {
	if err := validateVerdictListInput(req); err != nil {
		return nil, err
	}
	cwd := req.CWD
	if cwd == "" {
		cwd = "."
	}
	repoKey, err := ResolveRepoKey(ctx, cwd)
	if err != nil {
		return nil, err
	}
	var sha string
	if req.SHA != "" {
		sha, err = NormalizeCommitSHA(ctx, cwd, req.SHA)
		if err != nil {
			return nil, err
		}
	}
	ledgerRoot := req.LedgerDir
	if ledgerRoot == "" {
		ledgerRoot = DefaultLedgerRoot()
	}
	events, err := LoadRunEvents(ledgerRoot, repoKey, req.RunID)
	if err != nil {
		return nil, err
	}
	out := []Event{}
	for _, ev := range events {
		if ev.Kind != "verdict" {
			continue
		}
		if req.WorkItemID != "" && ev.WorkItemID != req.WorkItemID {
			continue
		}
		if sha != "" && ev.CommitSHA != sha {
			continue
		}
		out = append(out, ev)
	}
	return out, nil
}

// validateVerdictRecordInput checks the flags that are invalid regardless of
// provenance: --sha shape, --result, --target, --mode, and identifier syntax
// for --run/--wi/--slot. --role is deliberately not identifier-checked here
// (asserted provenance accepts any non-empty role; verified compares it
// verbatim against the recorded role).
func validateVerdictRecordInput(req VerdictRecordRequest) error {
	if req.SHA == "" {
		return fmt.Errorf("%w: --sha is required", ErrInvalidInput)
	}
	if strings.HasPrefix(req.SHA, "-") {
		return fmt.Errorf("%w: --sha %q looks like a command-line option", ErrInvalidInput, req.SHA)
	}
	if req.Result != "pass" && req.Result != "fail" {
		return fmt.Errorf("%w: --result must be \"pass\" or \"fail\", got %q", ErrInvalidInput, req.Result)
	}
	switch verdictTarget(req.Target) {
	case "wi", "spec", "final":
	default:
		return fmt.Errorf("%w: --target must be \"wi\", \"spec\", or \"final\", got %q", ErrInvalidInput, req.Target)
	}
	if req.Mode != "" && req.Mode != "fleet" && req.Mode != "swarm" {
		return fmt.Errorf("%w: --mode must be \"fleet\" or \"swarm\", got %q", ErrInvalidInput, req.Mode)
	}
	for _, f := range []struct {
		flag string
		val  string
	}{
		{"--run", req.RunID},
		{"--wi", req.WorkItemID},
		{"--slot", req.Slot},
	} {
		if f.val != "" {
			if err := ValidateIdentifier(f.val); err != nil {
				return fmt.Errorf("%w: %s: %v", ErrInvalidInput, f.flag, err)
			}
		}
	}
	return nil
}

// verdictTarget applies the default target "wi".
func verdictTarget(target string) string {
	if target == "" {
		return "wi"
	}
	return target
}

// resolveVerdictProvenance fills the identity/provenance fields of the event
// from the verified pane context (HERDR_ENV=1) or the explicit asserted flags.
func resolveVerdictProvenance(ctx context.Context, req VerdictRecordRequest, fetchSnapshot func(context.Context) (Snapshot, error)) (Event, error) {
	if os.Getenv("HERDR_ENV") == "1" {
		return resolveVerifiedVerdict(ctx, req, fetchSnapshot)
	}
	return resolveAssertedVerdict(req)
}

// resolveVerifiedVerdict binds the event to the pane's verified identity.
// Fail-closed conditions (untracked/stale pane, missing verified run_id or
// role) return plain errors so the CLI exits 1; contradictory explicit
// flags, or --slot supplied when the verified pane has no recorded slot,
// return ErrInvalidInput so the CLI exits 2.
func resolveVerifiedVerdict(ctx context.Context, req VerdictRecordRequest, fetchSnapshot func(context.Context) (Snapshot, error)) (Event, error) {
	pc, err := ResolvePaneContext(ctx, req.StateFile, req.PaneID, fetchSnapshot)
	if err != nil {
		return Event{}, fmt.Errorf("cannot record verified verdict (run `pdk spawn --workflow <name> --slot reviewer --run <id>` first): %w", err)
	}
	if pc.RunID == "" || pc.Role == "" {
		return Event{}, fmt.Errorf("pane %s has no verified run_id/role identity; spawn a reviewer pane via `pdk spawn --workflow <name> --slot reviewer --run <id>`", pc.PaneID)
	}
	for _, c := range []struct {
		flag string
		name string
		got  string
		want string
	}{
		{"--run", "run_id", req.RunID, pc.RunID},
		{"--role", "role", req.Role, pc.Role},
		{"--wi", "wi_id", req.WorkItemID, pc.WorkItemID},
		{"--mode", "mode", req.Mode, pc.Mode},
		{"--slot", "slot", req.Slot, pc.Slot},
	} {
		if c.got == "" {
			continue
		}
		if c.want == "" {
			if c.flag == "--slot" {
				return Event{}, fmt.Errorf("%w: --slot cannot be supplied: verified pane %s has no recorded slot", ErrInvalidInput, pc.PaneID)
			}
			continue
		}
		if c.got != c.want {
			return Event{}, fmt.Errorf("%w: %s %q contradicts verified %s %q", ErrInvalidInput, c.flag, c.got, c.name, c.want)
		}
	}
	workItemID := pc.WorkItemID
	if workItemID == "" {
		workItemID = req.WorkItemID
	}
	mode := pc.Mode
	if mode == "" {
		mode = req.Mode
	}
	if mode == "" {
		mode = "fleet"
	}
	return Event{
		RunID:      pc.RunID,
		WorkItemID: workItemID,
		AttemptID:  pc.AttemptID,
		Workflow:   pc.Workflow,
		Slot:       pc.Slot,
		ActorRole:  pc.Role,
		OriginMode: mode,
		PaneID:     pc.PaneID,
		Provenance: "verified",
	}, nil
}

// resolveAssertedVerdict builds provenance from explicit flags for callers
// outside Herdr. --role only needs to be non-empty (no identifier syntax);
// --run/--wi/--slot were already identifier-checked. PaneID, Workflow, and
// AttemptID stay empty on the written event.
func resolveAssertedVerdict(req VerdictRecordRequest) (Event, error) {
	if req.RunID == "" {
		return Event{}, fmt.Errorf("%w: --run is required when recording outside Herdr (HERDR_ENV != 1)", ErrInvalidInput)
	}
	if req.Role == "" {
		return Event{}, fmt.Errorf("%w: --role is required when recording outside Herdr (HERDR_ENV != 1)", ErrInvalidInput)
	}
	mode := req.Mode
	if mode == "" {
		mode = "fleet"
	}
	return Event{
		RunID:      req.RunID,
		WorkItemID: req.WorkItemID,
		Slot:       req.Slot,
		ActorRole:  req.Role,
		OriginMode: mode,
		Provenance: "asserted",
	}, nil
}

// validateVerdictListInput checks --run (required), optional --wi
// identifier syntax, and that --sha is not option-like.
func validateVerdictListInput(req VerdictListRequest) error {
	if err := ValidateIdentifier(req.RunID); err != nil {
		return fmt.Errorf("%w: --run: %v", ErrInvalidInput, err)
	}
	if req.WorkItemID != "" {
		if err := ValidateIdentifier(req.WorkItemID); err != nil {
			return fmt.Errorf("%w: --wi: %v", ErrInvalidInput, err)
		}
	}
	if strings.HasPrefix(req.SHA, "-") {
		return fmt.Errorf("%w: --sha %q looks like a command-line option", ErrInvalidInput, req.SHA)
	}
	return nil
}
