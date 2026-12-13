package paddock

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

var (
	gateTestSHA1    = strings.Repeat("a", 40)
	gateTestSHA1Alt = strings.Repeat("b", 40)
	gateTestSHA256  = strings.Repeat("c", 64)
)

const (
	gateTestTS1 = "2026-12-13T10:00:00Z"
	gateTestTS2 = "2026-12-13T11:00:00Z"
	gateTestTS3 = "2026-12-13T12:00:00Z"
)

// gateTestRequirement builds a "<role>:pass" requirement literal.
func gateTestRequirement(role string) GateRequirement {
	return GateRequirement{Role: role, Result: "pass", Raw: role + ":pass"}
}

// gateTestVerdictEvent returns a baseline kind="verdict" fleet verified pass
// event for run-1 on gateTestSHA1 under wi-1; tests mutate fields per case.
func gateTestVerdictEvent(eventID, ts, role, verdict string) Event {
	return Event{
		SchemaVersion: LedgerSchemaVersion,
		EventID:       eventID,
		Kind:          "verdict",
		Timestamp:     ts,
		RunID:         "run-1",
		WorkItemID:    "wi-1",
		ActorRole:     role,
		OriginMode:    "fleet",
		Provenance:    "verified",
		Verdict:       verdict,
		CommitSHA:     gateTestSHA1,
		Target:        "wi",
	}
}

// gateTestOpts returns default evaluation options: run-1 on gateTestSHA1
// with a single reviewer:pass requirement and asserted verdicts excluded.
func gateTestOpts() GateEvalOptions {
	return GateEvalOptions{
		RunID:        "run-1",
		CommitSHA:    gateTestSHA1,
		Requirements: []GateRequirement{gateTestRequirement("reviewer")},
	}
}

func TestParseGateRequirement(t *testing.T) {
	valid := []struct {
		raw  string
		want GateRequirement
	}{
		{"reviewer:pass", GateRequirement{Role: "reviewer", Result: "pass", Raw: "reviewer:pass"}},
		{"a:b:pass", GateRequirement{Role: "a:b", Result: "pass", Raw: "a:b:pass"}},
	}
	for _, tt := range valid {
		got, err := ParseGateRequirement(tt.raw)
		if err != nil {
			t.Fatalf("ParseGateRequirement(%q): %v", tt.raw, err)
		}
		if got != tt.want {
			t.Fatalf("ParseGateRequirement(%q) = %+v, want %+v", tt.raw, got, tt.want)
		}
	}

	invalid := []string{
		"", "reviewer", ":", ":pass", "reviewer:",
		"reviewer:fail", "reviewer:PASS", "reviewer: pass", "reviewer:pass ",
	}
	for _, raw := range invalid {
		if _, err := ParseGateRequirement(raw); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("ParseGateRequirement(%q) error %v, want ErrInvalidInput", raw, err)
		}
	}
}

func TestEvaluateGatePass(t *testing.T) {
	ev := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "pass")
	ev.Target = "spec"
	ev.Summary = "looks good"
	opts := gateTestOpts()
	opts.Workflow = "issue-to-pr"
	opts.Gate = "push"

	res := EvaluateGate([]Event{ev}, opts)

	if !res.Passed {
		t.Fatalf("Passed = false, failures = %+v", res.Failures)
	}
	if res.SchemaVersion != GateSchemaVersion {
		t.Fatalf("SchemaVersion = %d, want %d", res.SchemaVersion, GateSchemaVersion)
	}
	for _, f := range []struct {
		name string
		got  string
		want string
	}{
		{"RunID", res.RunID, "run-1"},
		{"CommitSHA", res.CommitSHA, gateTestSHA1},
		{"Workflow", res.Workflow, "issue-to-pr"},
		{"Gate", res.Gate, "push"},
	} {
		if f.got != f.want {
			t.Fatalf("%s = %q, want %q", f.name, f.got, f.want)
		}
	}
	if res.AllowAsserted {
		t.Fatal("AllowAsserted = true, want false")
	}
	if !slices.Equal(res.Requirements, []string{"reviewer:pass"}) {
		t.Fatalf("Requirements = %v", res.Requirements)
	}
	if len(res.Matched) != 1 {
		t.Fatalf("Matched = %+v, want exactly one entry", res.Matched)
	}
	m := res.Matched[0]
	for _, f := range []struct {
		name string
		got  string
		want string
	}{
		{"Role", m.Role, "reviewer"},
		{"EventID", m.EventID, "evt-1-aaaa"},
		{"Timestamp", m.Timestamp, gateTestTS1},
		{"Verdict", m.Verdict, "pass"},
		{"Provenance", m.Provenance, "verified"},
		{"WorkItemID", m.WorkItemID, "wi-1"},
		{"CommitSHA", m.CommitSHA, gateTestSHA1},
		{"OriginMode", m.OriginMode, "fleet"},
		{"Target", m.Target, "spec"},
		{"Summary", m.Summary, "looks good"},
	} {
		if f.got != f.want {
			t.Fatalf("Matched[0].%s = %q, want %q", f.name, f.got, f.want)
		}
	}
	if len(res.Failures) != 0 {
		t.Fatalf("Failures = %+v, want none", res.Failures)
	}
}

func TestEvaluateGateNoMatchingVerdict(t *testing.T) {
	res := EvaluateGate(nil, gateTestOpts())

	if res.Passed {
		t.Fatal("Passed = true with no events, want false")
	}
	if res.Matched == nil || res.Requirements == nil || res.Failures == nil {
		t.Fatal("Requirements/Matched/Failures must be non-nil slices")
	}
	if len(res.Failures) != 1 {
		t.Fatalf("Failures = %+v, want exactly one entry", res.Failures)
	}
	f := res.Failures[0]
	if f.Role != "reviewer" || f.Required != "pass" {
		t.Fatalf("failure role/required = %q/%q", f.Role, f.Required)
	}
	if f.Reason == "" {
		t.Fatal("failure Reason is empty")
	}
	if f.EventID != "" || f.Verdict != "" || f.Provenance != "" || f.Timestamp != "" {
		t.Fatalf("no-candidate failure must not name an event: %+v", f)
	}
}

func TestEvaluateGateExcludesNonCandidates(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Event)
	}{
		{"memory kind", func(ev *Event) { ev.Kind = "memory" }},
		{"swarm origin", func(ev *Event) { ev.OriginMode = "swarm" }},
		{"empty origin", func(ev *Event) { ev.OriginMode = "" }},
		{"other run", func(ev *Event) { ev.RunID = "run-2" }},
		{"other sha", func(ev *Event) { ev.CommitSHA = gateTestSHA1Alt }},
		{"other role", func(ev *Event) { ev.ActorRole = "coder" }},
		{"verdict skipped", func(ev *Event) { ev.Verdict = "skipped" }},
		{"empty verdict", func(ev *Event) { ev.Verdict = "" }},
		{"unparseable ts", func(ev *Event) { ev.Timestamp = "not-a-time" }},
		{"empty ts", func(ev *Event) { ev.Timestamp = "" }},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			ev := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "pass")
			tt.mutate(&ev)
			if res := EvaluateGate([]Event{ev}, gateTestOpts()); res.Passed {
				t.Fatalf("Passed = true for excluded event %s", tt.name)
			}
		})
	}
}

func TestEvaluateGateRequiresNormalizedSHA(t *testing.T) {
	short := "abc123"
	ev := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "pass")
	ev.CommitSHA = short
	opts := gateTestOpts()
	opts.CommitSHA = short

	if res := EvaluateGate([]Event{ev}, opts); res.Passed {
		t.Fatal("Passed = true for non-normalized commit_sha, want false")
	}
}

func TestEvaluateGateSHA256(t *testing.T) {
	opts := gateTestOpts()
	opts.CommitSHA = gateTestSHA256

	ev256 := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "pass")
	ev256.CommitSHA = gateTestSHA256
	if res := EvaluateGate([]Event{ev256}, opts); !res.Passed {
		t.Fatalf("64-hex SHA-256 verdict did not satisfy gate: %+v", res.Failures)
	}

	ev40 := gateTestVerdictEvent("evt-2-bbbb", gateTestTS1, "reviewer", "pass")
	if res := EvaluateGate([]Event{ev40}, opts); res.Passed {
		t.Fatal("40-hex verdict satisfied a 64-hex gate, want false")
	}
}

func TestEvaluateGateNewerFailSupersedesPass(t *testing.T) {
	pass := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "pass")
	fail := gateTestVerdictEvent("evt-2-bbbb", gateTestTS2, "reviewer", "fail")

	res := EvaluateGate([]Event{pass, fail}, gateTestOpts())

	if res.Passed {
		t.Fatal("Passed = true, want false (newer fail supersedes pass)")
	}
	if len(res.Matched) != 1 || res.Matched[0].EventID != "evt-2-bbbb" {
		t.Fatalf("Matched = %+v, want the superseding fail event", res.Matched)
	}
	if len(res.Failures) != 1 {
		t.Fatalf("Failures = %+v, want exactly one entry", res.Failures)
	}
	f := res.Failures[0]
	if f.EventID != "evt-2-bbbb" || f.Verdict != "fail" || f.Provenance != "verified" || f.Timestamp != gateTestTS2 {
		t.Fatalf("failure does not name the superseding fail event: %+v", f)
	}
}

func TestEvaluateGateExactTieFailWins(t *testing.T) {
	// fail carries the lexically lower event_id so only verdict rank can
	// decide the tie.
	pass := gateTestVerdictEvent("evt-9-zzzz", gateTestTS1, "reviewer", "pass")
	fail := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "fail")

	res := EvaluateGate([]Event{pass, fail}, gateTestOpts())

	if res.Passed {
		t.Fatal("Passed = true on exact ts tie, want false (fail wins)")
	}
	if len(res.Matched) != 1 || res.Matched[0].EventID != "evt-1-aaaa" || res.Matched[0].Verdict != "fail" {
		t.Fatalf("Matched = %+v, want the tied fail event", res.Matched)
	}
}

func TestEvaluateGateSameVerdictTieHighestEventID(t *testing.T) {
	lo := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "pass")
	hi := gateTestVerdictEvent("evt-2-bbbb", gateTestTS1, "reviewer", "pass")

	res := EvaluateGate([]Event{lo, hi}, gateTestOpts())

	if !res.Passed {
		t.Fatalf("Passed = false, failures = %+v", res.Failures)
	}
	if len(res.Matched) != 1 || res.Matched[0].EventID != "evt-2-bbbb" {
		t.Fatalf("Matched = %+v, want higher lexical event_id evt-2-bbbb", res.Matched)
	}
}

func TestEvaluateGateReReviewPassSupersedesFail(t *testing.T) {
	fail := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "fail")
	pass := gateTestVerdictEvent("evt-2-bbbb", gateTestTS2, "reviewer", "pass")

	res := EvaluateGate([]Event{fail, pass}, gateTestOpts())

	if !res.Passed {
		t.Fatalf("Passed = false after re-review pass, failures = %+v", res.Failures)
	}
	if len(res.Matched) != 1 || res.Matched[0].EventID != "evt-2-bbbb" || res.Matched[0].Verdict != "pass" {
		t.Fatalf("Matched = %+v, want the newer pass event", res.Matched)
	}
}

func TestEvaluateGateAssertedExclusion(t *testing.T) {
	ev := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "pass")
	ev.Provenance = "asserted"

	res := EvaluateGate([]Event{ev}, gateTestOpts())
	if res.Passed {
		t.Fatal("Passed = true with only an asserted verdict, want false")
	}
	if res.AllowAsserted {
		t.Fatal("AllowAsserted = true, want false")
	}
	if len(res.Failures) != 1 {
		t.Fatalf("Failures = %+v, want exactly one entry", res.Failures)
	}
	if !strings.Contains(res.Failures[0].Reason, "--allow-asserted") {
		t.Fatalf("failure reason does not mention --allow-asserted: %q", res.Failures[0].Reason)
	}

	opts := gateTestOpts()
	opts.AllowAsserted = true
	res2 := EvaluateGate([]Event{ev}, opts)
	if !res2.Passed {
		t.Fatalf("Passed = false with --allow-asserted, failures = %+v", res2.Failures)
	}
	if !res2.AllowAsserted {
		t.Fatal("AllowAsserted = false, want true")
	}
	if len(res2.Matched) != 1 || res2.Matched[0].Provenance != "asserted" {
		t.Fatalf("Matched = %+v, want the asserted event", res2.Matched)
	}
}

func TestEvaluateGateAssertedCompetesWhenAllowed(t *testing.T) {
	verifiedPass := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "pass")
	assertedFail := gateTestVerdictEvent("evt-2-bbbb", gateTestTS2, "reviewer", "fail")
	assertedFail.Provenance = "asserted"

	// Without --allow-asserted the asserted fail is invisible: the older
	// verified pass is the latest candidate.
	res := EvaluateGate([]Event{verifiedPass, assertedFail}, gateTestOpts())
	if !res.Passed {
		t.Fatalf("Passed = false, want true (asserted fail excluded): %+v", res.Failures)
	}

	// With --allow-asserted the newer asserted fail wins the total order.
	opts := gateTestOpts()
	opts.AllowAsserted = true
	res2 := EvaluateGate([]Event{verifiedPass, assertedFail}, opts)
	if res2.Passed {
		t.Fatal("Passed = true, want false (newer asserted fail supersedes)")
	}
	if len(res2.Matched) != 1 || res2.Matched[0].Provenance != "asserted" || res2.Matched[0].Verdict != "fail" {
		t.Fatalf("Matched = %+v, want the asserted fail event", res2.Matched)
	}
}

func TestEvaluateGateMultiRole(t *testing.T) {
	opts := gateTestOpts()
	opts.Requirements = []GateRequirement{gateTestRequirement("reviewer"), gateTestRequirement("security")}

	reviewer := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "pass")
	security := gateTestVerdictEvent("evt-2-bbbb", gateTestTS1, "security", "pass")

	res := EvaluateGate([]Event{reviewer, security}, opts)
	if !res.Passed {
		t.Fatalf("Passed = false, failures = %+v", res.Failures)
	}
	if len(res.Matched) != 2 {
		t.Fatalf("Matched = %+v, want two entries", res.Matched)
	}
	if !slices.Equal(res.Requirements, []string{"reviewer:pass", "security:pass"}) {
		t.Fatalf("Requirements = %v", res.Requirements)
	}

	res2 := EvaluateGate([]Event{reviewer}, opts)
	if res2.Passed {
		t.Fatal("Passed = true with only reviewer verdict, want false")
	}
	if len(res2.Matched) != 1 || res2.Matched[0].Role != "reviewer" {
		t.Fatalf("Matched = %+v, want only the reviewer entry", res2.Matched)
	}
	if len(res2.Failures) != 1 || res2.Failures[0].Role != "security" {
		t.Fatalf("Failures = %+v, want only the security entry", res2.Failures)
	}
}

func TestEvaluateGateWorkItemScoping(t *testing.T) {
	evOtherWI := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "pass")
	evOtherWI.WorkItemID = "wi-2"
	evNoWI := gateTestVerdictEvent("evt-2-bbbb", gateTestTS1, "reviewer", "pass")
	evNoWI.WorkItemID = ""

	// Scoped to wi-1: verdicts under wi-2 or no wi_id do not count.
	optsWI1 := gateTestOpts()
	optsWI1.WorkItemID = "wi-1"
	for _, ev := range []Event{evOtherWI, evNoWI} {
		if res := EvaluateGate([]Event{ev}, optsWI1); res.Passed {
			t.Fatalf("Passed = true for out-of-scope wi_id %q", ev.WorkItemID)
		}
	}

	// Unscoped: any wi_id (or none) for (run_id, commit_sha) counts.
	for _, ev := range []Event{evOtherWI, evNoWI} {
		res := EvaluateGate([]Event{ev}, gateTestOpts())
		if !res.Passed {
			t.Fatalf("Passed = false for unscoped wi_id %q: %+v", ev.WorkItemID, res.Failures)
		}
	}

	// Scoped to the matching wi_id passes and echoes wi_id.
	optsWI2 := gateTestOpts()
	optsWI2.WorkItemID = "wi-2"
	res := EvaluateGate([]Event{evOtherWI}, optsWI2)
	if !res.Passed {
		t.Fatalf("Passed = false for matching wi_id: %+v", res.Failures)
	}
	if res.WorkItemID != "wi-2" || res.Matched[0].WorkItemID != "wi-2" {
		t.Fatalf("wi_id not echoed: result %+v matched %+v", res, res.Matched)
	}
}

func TestEvaluateGateJSONContract(t *testing.T) {
	res := EvaluateGate(nil, gateTestOpts())
	data, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if decoded["schema_version"] != float64(GateSchemaVersion) {
		t.Fatalf("schema_version = %v", decoded["schema_version"])
	}
	if decoded["passed"] != false {
		t.Fatalf("passed = %v, want false", decoded["passed"])
	}
	allow, ok := decoded["allow_asserted"]
	if !ok || allow != false {
		t.Fatalf("allow_asserted missing or not explicit false: %v", decoded["allow_asserted"])
	}
	for _, key := range []string{"requirements", "matched", "failures"} {
		v, ok := decoded[key].([]any)
		if !ok || v == nil {
			t.Fatalf("%s = %v, want a non-null JSON array", key, decoded[key])
		}
	}
	for _, key := range []string{"wi_id", "workflow", "gate"} {
		if _, ok := decoded[key]; ok {
			t.Fatalf("%s must be omitted when empty, got %v", key, decoded[key])
		}
	}
}

func TestEvaluateGateEmptyRequirements(t *testing.T) {
	opts := gateTestOpts()
	opts.Requirements = nil

	res := EvaluateGate([]Event{gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "pass")}, opts)

	if res.Passed {
		t.Fatal("Passed = true with no requirements, want false (fail-closed)")
	}
	if len(res.Requirements) != 0 || len(res.Matched) != 0 {
		t.Fatalf("unexpected entries: %+v", res)
	}
	if len(res.Failures) != 1 || res.Failures[0].Reason == "" {
		t.Fatalf("want exactly one synthetic failure with a reason, got %+v", res.Failures)
	}
}

func TestEvaluateGatePassJSONContractMatchedKeys(t *testing.T) {
	ev := gateTestVerdictEvent("evt-1-aaaa", gateTestTS1, "reviewer", "pass")
	ev.WorkItemID = "wi-1"
	ev.Target = "spec"
	ev.Summary = "ship it"
	opts := gateTestOpts()
	opts.WorkItemID = "wi-1"

	res := EvaluateGate([]Event{ev}, opts)
	if !res.Passed {
		t.Fatalf("Passed = false, failures = %+v", res.Failures)
	}
	data, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var decoded struct {
		Matched []map[string]any `json:"matched"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if len(decoded.Matched) != 1 {
		t.Fatalf("matched = %v, want exactly one entry", decoded.Matched)
	}
	m := decoded.Matched[0]
	for _, key := range []string{
		"role", "event_id", "ts", "verdict", "provenance",
		"wi_id", "commit_sha", "origin_mode", "target", "summary",
	} {
		if _, ok := m[key]; !ok {
			t.Fatalf("matched[0] missing key %q: %v", key, m)
		}
	}
	for k, want := range map[string]any{
		"role":        "reviewer",
		"event_id":    "evt-1-aaaa",
		"ts":          gateTestTS1,
		"verdict":     "pass",
		"provenance":  "verified",
		"wi_id":       "wi-1",
		"commit_sha":  gateTestSHA1,
		"origin_mode": "fleet",
		"target":      "spec",
		"summary":     "ship it",
	} {
		if m[k] != want {
			t.Fatalf("matched[0][%q] = %v, want %v", k, m[k], want)
		}
	}
}
