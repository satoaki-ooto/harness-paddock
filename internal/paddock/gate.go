package paddock

import (
	"fmt"
	"strings"
	"time"
)

// GateSchemaVersion is the schema version emitted in GateCheckResult JSON.
const GateSchemaVersion = 1

// GateRequirement represents one parsed "<role>:<result>" requirement.
type GateRequirement struct {
	Role   string `json:"role"`
	Result string `json:"result"` // "pass"
	Raw    string `json:"raw"`    // "<role>:<result>"
}

// GateEvalOptions configures side-effect-free EvaluateGate evaluation.
type GateEvalOptions struct {
	RunID         string
	WorkItemID    string // optional; empty evaluates across all WIs for (RunID, CommitSHA)
	CommitSHA     string // normalized full lowercase hex (40-hex SHA-1 or 64-hex SHA-256)
	Workflow      string // optional metadata echoed in GateCheckResult
	Gate          string // optional metadata echoed in GateCheckResult
	Requirements  []GateRequirement
	AllowAsserted bool
}

// GateCheckRequest carries the `pdk gate check` inputs. Empty string means unset.
type GateCheckRequest struct {
	RunID         string
	WorkItemID    string
	SHA           string
	Workflow      string
	Gate          string
	Require       []string
	AllowAsserted bool
	LedgerDir     string
	WorkflowsDir  string
	CWD           string
}

// GateMatchedEvent captures the latest matching verdict event for a required role.
type GateMatchedEvent struct {
	Role       string `json:"role"`
	EventID    string `json:"event_id"`
	Timestamp  string `json:"ts"`
	Verdict    string `json:"verdict"`
	Provenance string `json:"provenance"`
	WorkItemID string `json:"wi_id,omitempty"`
	CommitSHA  string `json:"commit_sha"`
	OriginMode string `json:"origin_mode"`
	Target     string `json:"target,omitempty"`
	Summary    string `json:"summary,omitempty"`
}

// GateFailure explains why a single required role did not satisfy the gate.
type GateFailure struct {
	Role       string `json:"role"`
	Required   string `json:"required"`
	Reason     string `json:"reason"`
	EventID    string `json:"event_id,omitempty"`
	Provenance string `json:"provenance,omitempty"`
	Verdict    string `json:"verdict,omitempty"`
	Timestamp  string `json:"ts,omitempty"`
}

// GateCheckResult is the stable Phase 2b read-only JSON payload for `pdk gate check --json`.
type GateCheckResult struct {
	SchemaVersion int                `json:"schema_version"`
	Passed        bool               `json:"passed"`
	RunID         string             `json:"run_id"`
	WorkItemID    string             `json:"wi_id,omitempty"`
	CommitSHA     string             `json:"commit_sha"`
	Workflow      string             `json:"workflow,omitempty"`
	Gate          string             `json:"gate,omitempty"`
	AllowAsserted bool               `json:"allow_asserted"`
	Requirements  []string           `json:"requirements"`
	Matched       []GateMatchedEvent `json:"matched"`
	Failures      []GateFailure      `json:"failures"`
}

// ParseGateRequirement parses one "<role>:<result>" requirement, splitting on
// the last ':' so role names may themselves contain ':'. Only result "pass"
// is supported; every rejection wraps ErrInvalidInput.
func ParseGateRequirement(raw string) (GateRequirement, error) {
	idx := strings.LastIndex(raw, ":")
	if idx <= 0 {
		return GateRequirement{}, fmt.Errorf("%w: gate requirement %q must be \"<role>:<result>\"", ErrInvalidInput, raw)
	}
	role, result := raw[:idx], raw[idx+1:]
	if result != "pass" {
		return GateRequirement{}, fmt.Errorf("%w: gate requirement %q has result %q, want \"pass\"", ErrInvalidInput, raw, result)
	}
	return GateRequirement{Role: role, Result: result, Raw: raw}, nil
}

// EvaluateGate is a pure, side-effect-free join gate evaluation over ledger
// events. For each requirement it selects the latest candidate verdict —
// kind "verdict", matching run_id (and wi_id when opts.WorkItemID is set),
// exact normalized commit_sha, origin_mode "fleet", matching actor_role,
// verdict "pass"/"fail", provenance "verified" (or "asserted" only when
// opts.AllowAsserted) — ordered by (parsed ts UTC, fail > pass on an exact
// ts tie, lexical event_id). Target is informational and never filtered.
// An empty Requirements list fails closed: the result reports Passed=false
// with a synthetic failure rather than passing vacuously. Requirements,
// Matched, and Failures are always non-nil slices.
func EvaluateGate(events []Event, opts GateEvalOptions) GateCheckResult {
	result := GateCheckResult{
		SchemaVersion: GateSchemaVersion,
		RunID:         opts.RunID,
		WorkItemID:    opts.WorkItemID,
		CommitSHA:     opts.CommitSHA,
		Workflow:      opts.Workflow,
		Gate:          opts.Gate,
		AllowAsserted: opts.AllowAsserted,
		Requirements:  make([]string, 0, len(opts.Requirements)),
		Matched:       []GateMatchedEvent{},
		Failures:      []GateFailure{},
	}
	if len(opts.Requirements) == 0 {
		result.Failures = append(result.Failures, gateEmptyRequirementsFailure())
	}
	for _, req := range opts.Requirements {
		result.Requirements = append(result.Requirements, req.Raw)
		latest, assertedSeen := gateLatestVerdict(events, opts, req)
		if latest == nil {
			result.Failures = append(result.Failures, gateNoVerdictFailure(req, assertedSeen))
			continue
		}
		result.Matched = append(result.Matched, gateMatchedEvent(req, *latest))
		if latest.event.Verdict != req.Result {
			result.Failures = append(result.Failures, gateSupersededFailure(req, *latest))
		}
	}
	result.Passed = len(result.Failures) == 0
	return result
}

// gateVerdictCandidate is a ledger event that passed every EvaluateGate
// filter except provenance gating, paired with its parsed UTC timestamp.
type gateVerdictCandidate struct {
	event Event
	ts    time.Time
}

// gateLatestVerdict returns the latest candidate for req under the gate total
// order, plus whether any asserted-provenance candidate was excluded because
// opts.AllowAsserted is false.
func gateLatestVerdict(events []Event, opts GateEvalOptions, req GateRequirement) (*gateVerdictCandidate, bool) {
	var latest *gateVerdictCandidate
	assertedSeen := false
	for _, ev := range events {
		cand, ok := gateVerdictMatch(ev, opts, req.Role)
		if !ok {
			continue
		}
		if ev.Provenance == "verified" || (opts.AllowAsserted && ev.Provenance == "asserted") {
			if latest == nil || gateIsLaterVerdict(cand, *latest) {
				latest = &cand
			}
			continue
		}
		if ev.Provenance == "asserted" {
			assertedSeen = true
		}
	}
	return latest, assertedSeen
}

// gateVerdictMatch reports whether ev satisfies every EvaluateGate filter
// except provenance gating, returning the event as a candidate with its
// parsed UTC timestamp. Events with an unparseable ts are rejected
// defensively for direct Go callers bypassing LoadRunEvents.
func gateVerdictMatch(ev Event, opts GateEvalOptions, role string) (gateVerdictCandidate, bool) {
	if !gateEventInScope(ev, opts) || ev.ActorRole != role ||
		(ev.Verdict != "pass" && ev.Verdict != "fail") {
		return gateVerdictCandidate{}, false
	}
	ts, err := time.Parse(time.RFC3339Nano, ev.Timestamp)
	if err != nil {
		return gateVerdictCandidate{}, false
	}
	return gateVerdictCandidate{event: ev, ts: ts.UTC()}, true
}

// gateEventInScope reports whether ev belongs to the evaluated
// (run_id, commit_sha) scope: a kind "verdict" fleet event on the exact
// normalized commit SHA, wi-scoped only when opts.WorkItemID is set.
func gateEventInScope(ev Event, opts GateEvalOptions) bool {
	return ev.Kind == "verdict" &&
		ev.RunID == opts.RunID &&
		(opts.WorkItemID == "" || ev.WorkItemID == opts.WorkItemID) &&
		ev.CommitSHA == opts.CommitSHA &&
		gateNormalizedSHA(ev.CommitSHA) &&
		ev.OriginMode == "fleet"
}

// gateNormalizedSHA reports whether s is a normalized full lowercase hex
// commit SHA: 40 hex chars (SHA-1) or 64 (SHA-256).
func gateNormalizedSHA(s string) bool {
	return (len(s) == 40 || len(s) == 64) && isLowerHexSHA(s)
}

// gateIsLaterVerdict compares two candidates by the gate total-order key:
// later parsed UTC ts wins; on an exact ts tie "fail" outranks "pass"; on an
// equal verdict the lexically higher event_id wins.
func gateIsLaterVerdict(a, b gateVerdictCandidate) bool {
	if !a.ts.Equal(b.ts) {
		return a.ts.After(b.ts)
	}
	if ra, rb := gateVerdictRank(a.event.Verdict), gateVerdictRank(b.event.Verdict); ra != rb {
		return ra > rb
	}
	return a.event.EventID > b.event.EventID
}

// gateVerdictRank ranks verdicts for tie-breaking: fail (1) outranks pass (0).
func gateVerdictRank(verdict string) int {
	if verdict == "fail" {
		return 1
	}
	return 0
}

// gateMatchedEvent projects the winning candidate into the JSON contract.
func gateMatchedEvent(req GateRequirement, c gateVerdictCandidate) GateMatchedEvent {
	ev := c.event
	return GateMatchedEvent{
		Role:       req.Role,
		EventID:    ev.EventID,
		Timestamp:  ev.Timestamp,
		Verdict:    ev.Verdict,
		Provenance: ev.Provenance,
		WorkItemID: ev.WorkItemID,
		CommitSHA:  ev.CommitSHA,
		OriginMode: ev.OriginMode,
		Target:     ev.Target,
		Summary:    ev.Summary,
	}
}

// gateEmptyRequirementsFailure is the synthetic failure recorded when
// EvaluateGate is called with no requirements: a gate that demands nothing
// must not pass vacuously.
func gateEmptyRequirementsFailure() GateFailure {
	return GateFailure{Reason: "no gate requirements specified"}
}

// gateNoVerdictFailure explains a requirement with no matching candidate,
// surfacing excluded asserted verdicts so the caller knows --allow-asserted
// would change the outcome.
func gateNoVerdictFailure(req GateRequirement, assertedSeen bool) GateFailure {
	reason := fmt.Sprintf("no verified fleet verdict found for role %q", req.Role)
	if assertedSeen {
		reason += "; asserted verdicts were excluded (use --allow-asserted to include them)"
	}
	return GateFailure{Role: req.Role, Required: req.Result, Reason: reason}
}

// gateSupersededFailure explains a requirement whose latest verdict does not
// satisfy it, naming the superseding event's identity for auditability.
func gateSupersededFailure(req GateRequirement, c gateVerdictCandidate) GateFailure {
	ev := c.event
	return GateFailure{
		Role:       req.Role,
		Required:   req.Result,
		Reason:     fmt.Sprintf("latest verdict for role %q is %q", req.Role, ev.Verdict),
		EventID:    ev.EventID,
		Provenance: ev.Provenance,
		Verdict:    ev.Verdict,
		Timestamp:  ev.Timestamp,
	}
}
