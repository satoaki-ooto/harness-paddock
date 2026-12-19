package paddock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// approvalTestPayload returns the design's Git example as a mutable map:
// the canonical valid payload every rejection case derives from.
func approvalTestPayload() map[string]any {
	return map[string]any{
		"kind":         "approval",
		"harness":      "agy",
		"request_kind": "command",
		"operation":    "git",
		"offered": []any{
			map[string]any{"choice": "once"},
			map[string]any{"choice": "session", "match": "prefix"},
			map[string]any{"choice": "persistent", "match": "prefix"},
			map[string]any{"choice": "deny"},
		},
		"recommendation": "once",
		"choice":         "unknown",
		"choice_source":  "unknown",
		"effective_scope": map[string]any{
			"duration": "unknown",
			"match":    "unknown",
			"target":   "unknown",
		},
	}
}

func approvalTestJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal test payload: %v", err)
	}
	return data
}

// approvalTestParse runs ParseApprovalPayload over raw bytes.
func approvalTestParse(t *testing.T, data []byte) (ApprovalEvent, error) {
	t.Helper()
	return ParseApprovalPayload(bytes.NewReader(data))
}

// approvalTestMutateJSON marshals the base payload after applying mutate.
func approvalTestMutateJSON(t *testing.T, mutate func(map[string]any)) []byte {
	t.Helper()
	m := approvalTestPayload()
	mutate(m)
	return approvalTestJSON(t, m)
}

// approvalTestOfferedJSON marshals a payload whose offered field is val.
func approvalTestOfferedJSON(t *testing.T, val any) []byte {
	t.Helper()
	return approvalTestMutateJSON(t, func(m map[string]any) { m["offered"] = val })
}

// approvalTestEvent returns a valid caller-built ApprovalEvent for
// WriteApproval tests. Stamped fields are left zero; WriteApproval fills
// them.
func approvalTestEvent() ApprovalEvent {
	return ApprovalEvent{
		Kind:        "approval",
		Harness:     "agy",
		RequestKind: "command",
		Operation:   "git",
		Offered: []ApprovalOption{
			{Choice: "once"},
			{Choice: "session", Match: "prefix"},
			{Choice: "persistent", Match: "prefix"},
			{Choice: "deny"},
		},
		Recommendation: "once",
		Choice:         "unknown",
		ChoiceSource:   "unknown",
		EffectiveScope: ApprovalScope{Duration: "unknown", Match: "unknown", Target: "unknown"},
	}
}

// approvalTestStoredEvent returns a fully valid stored-mode event for
// LoadApprovals fixture files.
func approvalTestStoredEvent() ApprovalEvent {
	ev := approvalTestEvent()
	ev.SchemaVersion = ApprovalSchemaVersion
	ev.EventID = "apv-1767225600000000000-0123456789abcdef"
	ev.Timestamp = "2026-01-01T00:00:00Z"
	return ev
}

// approvalTestStoredMap decodes a stored event into a mutable map so tests
// can inject wrong-typed or missing stored fields.
func approvalTestStoredMap(t *testing.T, ev ApprovalEvent) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(approvalTestJSON(t, ev), &m); err != nil {
		t.Fatalf("unmarshal stored event: %v", err)
	}
	return m
}

// approvalTestWriteEventFile writes ev as one stored .json file under dir,
// creating dir when needed.
func approvalTestWriteEventFile(t *testing.T, dir, name string, ev ApprovalEvent) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := append(approvalTestJSON(t, ev), '\n')
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// approvalTestWriteStoredJSON writes a raw stored-mode JSON document.
func approvalTestWriteStoredJSON(t *testing.T, dir, name string, m map[string]any) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := append(approvalTestJSON(t, m), '\n')
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// approvalTestEventsDir resolves the approval events dir or fails.
func approvalTestEventsDir(t *testing.T, ledgerRoot string) string {
	t.Helper()
	dir, err := ApprovalEventsDir(ledgerRoot)
	if err != nil {
		t.Fatalf("ApprovalEventsDir(%q): %v", ledgerRoot, err)
	}
	return dir
}

// approvalTestAssertInvalid checks err is an ApprovalInputError (wrapping
// ErrInvalidInput) whose message contains want — a schema-constant
// fragment, never rejected input.
func approvalTestAssertInvalid(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected rejection containing %q, got success", want)
	}
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error %v does not wrap ErrInvalidInput", err)
	}
	var aerr *ApprovalInputError
	if !errors.As(err, &aerr) {
		t.Fatalf("error %v is not an ApprovalInputError", err)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not contain %q", err.Error(), want)
	}
}

func TestApprovalEventsDir(t *testing.T) {
	if _, err := ApprovalEventsDir(""); err == nil {
		t.Fatal("ApprovalEventsDir(\"\") succeeded, want error")
	}
	root := filepath.Join(t.TempDir(), "ledger")
	dir, err := ApprovalEventsDir(root)
	if err != nil {
		t.Fatalf("ApprovalEventsDir failed: %v", err)
	}
	want := filepath.Join(root, "approvals", "events")
	if dir != want {
		t.Fatalf("ApprovalEventsDir = %q, want %q", dir, want)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ApprovalEventsDir performed I/O: stat %s = %v", dir, err)
	}
}

func TestApprovalParsePayloadGitExample(t *testing.T) {
	ev, err := approvalTestParse(t, approvalTestJSON(t, approvalTestPayload()))
	if err != nil {
		t.Fatalf("ParseApprovalPayload failed: %v", err)
	}
	if ev.Kind != "approval" || ev.Harness != "agy" || ev.RequestKind != "command" ||
		ev.Operation != "git" || ev.Recommendation != "once" {
		t.Fatalf("unexpected scalar fields: %+v", ev)
	}
	if ev.Choice != "unknown" || ev.ChoiceSource != "unknown" {
		t.Fatalf("choice/source = %q/%q, want unknown/unknown", ev.Choice, ev.ChoiceSource)
	}
	if ev.EffectiveScope != (ApprovalScope{Duration: "unknown", Match: "unknown", Target: "unknown"}) {
		t.Fatalf("EffectiveScope = %+v", ev.EffectiveScope)
	}
	wantOffered := []ApprovalOption{
		{Choice: "once"},
		{Choice: "session", Match: "prefix"},
		{Choice: "persistent", Match: "prefix"},
		{Choice: "deny"},
	}
	if !slices.Equal(ev.Offered, wantOffered) {
		t.Fatalf("Offered = %+v, want %+v", ev.Offered, wantOffered)
	}
	// Payload mode leaves Paddock-stamped fields empty.
	if ev.SchemaVersion != 0 || ev.EventID != "" || ev.Timestamp != "" {
		t.Fatalf("payload leaked stamped fields: %+v", ev)
	}
	if ev.Subject != nil || ev.Repository != "" {
		t.Fatalf("optional context unexpectedly set: %+v", ev)
	}
}

func TestApprovalParsePayloadSortsOfferedCanonically(t *testing.T) {
	ev, err := approvalTestParse(t, approvalTestMutateJSON(t, func(m map[string]any) {
		m["offered"] = []any{
			map[string]any{"choice": "deny"},
			map[string]any{"choice": "persistent", "match": "any"},
			map[string]any{"choice": "session", "match": "prefix"},
			map[string]any{"choice": "once"},
		}
	}))
	if err != nil {
		t.Fatalf("ParseApprovalPayload failed: %v", err)
	}
	want := []ApprovalOption{
		{Choice: "once"},
		{Choice: "session", Match: "prefix"},
		{Choice: "persistent", Match: "any"},
		{Choice: "deny"},
	}
	if !slices.Equal(ev.Offered, want) {
		t.Fatalf("Offered = %+v, want canonical %+v", ev.Offered, want)
	}
}

// TestApprovalOfferedThreeStates locks the null / [] / nonempty distinction
// through parse and marshal, byte for byte on the offered value.
func TestApprovalOfferedThreeStates(t *testing.T) {
	nonempty := []any{
		map[string]any{"choice": "deny"},
		map[string]any{"choice": "persistent", "match": "any"},
		map[string]any{"choice": "session", "match": "prefix"},
		map[string]any{"choice": "once"},
	}
	cases := []struct {
		name      string
		offered   any
		wantJSON  string
		wantEmpty bool // non-nil but len 0
	}{
		{"null", nil, `null`, false},
		{"empty", []any{}, `[]`, true},
		{"nonempty", nonempty, `[{"choice":"once"},{"choice":"session","match":"prefix"},{"choice":"persistent","match":"any"},{"choice":"deny"}]`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := approvalTestParse(t, approvalTestMutateJSON(t, func(m map[string]any) {
				m["offered"] = tc.offered
			}))
			if err != nil {
				t.Fatalf("ParseApprovalPayload failed: %v", err)
			}
			if tc.name == "null" {
				if ev.Offered != nil {
					t.Fatalf("Offered = %+v, want nil for JSON null", ev.Offered)
				}
			} else if ev.Offered == nil {
				t.Fatalf("Offered is nil, want non-nil for %s", tc.name)
			} else if tc.wantEmpty && len(ev.Offered) != 0 {
				t.Fatalf("Offered len = %d, want 0", len(ev.Offered))
			}
			got, err := json.Marshal(ev.Offered)
			if err != nil {
				t.Fatalf("marshal Offered: %v", err)
			}
			if string(got) != tc.wantJSON {
				t.Fatalf("marshal(Offered) = %s, want %s", got, tc.wantJSON)
			}
		})
	}
}

// TestApprovalOfferedSameChoiceDifferentMatch verifies the same choice with
// distinct match rules is preserved, not deduplicated.
func TestApprovalOfferedSameChoiceDifferentMatch(t *testing.T) {
	ev, err := approvalTestParse(t, approvalTestMutateJSON(t, func(m map[string]any) {
		m["offered"] = []any{
			map[string]any{"choice": "session", "match": "exact"},
			map[string]any{"choice": "session", "match": "prefix"},
		}
	}))
	if err != nil {
		t.Fatalf("ParseApprovalPayload failed: %v", err)
	}
	want := []ApprovalOption{
		{Choice: "session", Match: "exact"},
		{Choice: "session", Match: "prefix"},
	}
	if !slices.Equal(ev.Offered, want) {
		t.Fatalf("Offered = %+v, want %+v", ev.Offered, want)
	}
}

// TestApprovalKnownChoiceAccepted verifies a known choice is accepted when
// offered is null or [] (e.g. a human report) and when it appears in a
// nonempty offered list.
func TestApprovalKnownChoiceAccepted(t *testing.T) {
	cases := []struct {
		name    string
		offered any
		choice  string
	}{
		{"null offered", nil, "once"},
		{"empty offered", []any{}, "persistent"},
		{"in offered", "__BASE__", "session"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := approvalTestParse(t, approvalTestMutateJSON(t, func(m map[string]any) {
				if tc.offered != "__BASE__" {
					m["offered"] = tc.offered
				}
				m["choice"] = tc.choice
				m["choice_source"] = "human_report"
			}))
			if err != nil {
				t.Fatalf("ParseApprovalPayload failed: %v", err)
			}
			if ev.Choice != tc.choice || ev.ChoiceSource != "human_report" {
				t.Fatalf("choice/source = %q/%q", ev.Choice, ev.ChoiceSource)
			}
		})
	}
}

// TestApprovalSubjectValid verifies explicit subject context round-trips.
func TestApprovalSubjectValid(t *testing.T) {
	ev, err := approvalTestParse(t, approvalTestMutateJSON(t, func(m map[string]any) {
		m["subject"] = map[string]any{"run_id": "r-abc", "role": "coder"}
	}))
	if err != nil {
		t.Fatalf("ParseApprovalPayload failed: %v", err)
	}
	if ev.Subject == nil || ev.Subject.RunID != "r-abc" || ev.Subject.Role != "coder" {
		t.Fatalf("Subject = %+v", ev.Subject)
	}

	ev, err = approvalTestParse(t, approvalTestMutateJSON(t, func(m map[string]any) {
		m["subject"] = map[string]any{"role": "reviewer"}
	}))
	if err != nil {
		t.Fatalf("ParseApprovalPayload failed: %v", err)
	}
	if ev.Subject == nil || ev.Subject.RunID != "" || ev.Subject.Role != "reviewer" {
		t.Fatalf("Subject = %+v", ev.Subject)
	}
}

func TestApprovalParsePayloadRejections(t *testing.T) {
	type rejection struct {
		name string
		data []byte
		want string
	}
	var tests []rejection
	add := func(name string, data []byte, want string) {
		tests = append(tests, rejection{name: name, data: data, want: want})
	}
	mutate := func(f func(map[string]any)) []byte {
		return approvalTestMutateJSON(t, f)
	}
	set := func(key string, v any) func(map[string]any) {
		return func(m map[string]any) { m[key] = v }
	}

	// Missing each required top-level field.
	for _, key := range []string{
		"kind", "harness", "request_kind", "operation", "offered",
		"recommendation", "choice", "choice_source", "effective_scope",
	} {
		add("missing "+key, mutate(func(m map[string]any) { delete(m, key) }),
			fmt.Sprintf("missing required field %q", key))
	}

	// Unsupported top-level fields, including Paddock-assigned and raw input.
	for _, kv := range []struct {
		key string
		val any
	}{
		{"command", "rm -rf /"}, {"args", []any{"git", "push"}}, {"path", "/etc/passwd"},
		{"prompt", "allow?"}, {"rule", "prefix:*"}, {"label", "x"}, {"text", "x"},
		{"schema_version", 1}, {"event_id", "apv-1-aaaaaaaaaaaaaaaa"},
		{"ts", "2026-01-01T00:00:00Z"}, {"repository", "rc1-0123456789abcdef0123456789abcdef"},
		{"pane_id", "w1:p1"}, {"bogus", "x"},
	} {
		add("unsupported "+kv.key, mutate(set(kv.key, kv.val)),
			"unsupported field in top-level object")
	}

	// Enum violations: wrong case, unknown member, non-string.
	for _, tc := range []struct {
		key   string
		value any
		want  string
	}{
		{"kind", "Approval", `field "kind" must be one of: approval`},
		{"kind", "verdict", `field "kind" must be one of: approval`},
		{"kind", "", `field "kind" must be one of: approval`},
		{"harness", "CLAUDE", `field "harness" must be one of:`},
		{"harness", "unknownharness", `field "harness" must be one of:`},
		{"harness", 123, `field "harness" must be one of:`},
		{"request_kind", "shell", `field "request_kind" must be one of:`},
		{"operation", "ghp_secret", `field "operation" must be one of:`},
		{"operation", "GIT", `field "operation" must be one of:`},
		{"operation", "git ", `field "operation" must be one of:`},
		{"recommendation", "allow", `field "recommendation" must be one of:`},
		{"choice", "allow", `field "choice" must be one of:`},
		{"choice_source", "agent", `field "choice_source" must be one of:`},
	} {
		add("enum "+tc.key+"="+fmt.Sprint(tc.value), mutate(set(tc.key, tc.value)), tc.want)
	}

	// offered: non-array shapes and placeholder or malformed elements.
	for _, tc := range []struct {
		name string
		val  any
		want string
	}{
		{"scalar unknown", "unknown", `field "offered" must be null or an array of option objects`},
		{"number", 123, `field "offered" must be null or an array of option objects`},
		{"bool", true, `field "offered" must be null or an array of option objects`},
		{"object", map[string]any{"choice": "once"}, `field "offered" must be null or an array of option objects`},
		{"string element", []any{"unknown"}, `field "offered[0]" must be an object`},
		{"number element", []any{123}, `field "offered[0]" must be an object`},
		{"null element", []any{nil}, `field "offered[0]" must be an object`},
		{"unknown choice element", []any{map[string]any{"choice": "unknown"}}, `field "offered[0].choice" must be one of: once, session, persistent, deny`},
		{"missing choice", []any{map[string]any{"match": "prefix"}}, `missing required field "offered[0].choice"`},
		{"empty option", []any{map[string]any{}}, `missing required field "offered[0].choice"`},
		{"extra option key", []any{map[string]any{"choice": "once", "note": "x"}}, "unsupported field in offered[0]"},
		{"once with match", []any{map[string]any{"choice": "once", "match": "exact"}}, `must be omitted when choice is once or deny`},
		{"deny with match", []any{map[string]any{"choice": "deny", "match": "any"}}, `must be omitted when choice is once or deny`},
		{"session without match", []any{map[string]any{"choice": "session"}}, `is required when choice is session or persistent`},
		{"persistent without match", []any{map[string]any{"choice": "persistent"}}, `is required when choice is session or persistent`},
		{"bad match value", []any{map[string]any{"choice": "session", "match": "bogus"}}, `field "offered[0].match" must be one of:`},
		{"duplicate once", []any{map[string]any{"choice": "once"}, map[string]any{"choice": "once"}}, "offered[1] duplicates an earlier option"},
		{"duplicate session", []any{
			map[string]any{"choice": "session", "match": "prefix"},
			map[string]any{"choice": "session", "match": "prefix"},
		}, "offered[1] duplicates an earlier option"},
	} {
		add("offered "+tc.name, approvalTestOfferedJSON(t, tc.val), tc.want)
	}

	// effective_scope violations.
	for _, tc := range []struct {
		name string
		val  any
		want string
	}{
		{"string", "x", `field "effective_scope" must be an object`},
		{"number", 123, `field "effective_scope" must be an object`},
		{"null", nil, `field "effective_scope" must be an object`},
		{"array", []any{}, `field "effective_scope" must be an object`},
		{"empty", map[string]any{}, `missing required field "effective_scope.duration"`},
		{"missing match", map[string]any{"duration": "unknown"}, `missing required field "effective_scope.match"`},
		{"extra key", map[string]any{"duration": "unknown", "match": "unknown", "target": "unknown", "extra": 1}, "unsupported field in effective_scope"},
		{"deny duration", map[string]any{"duration": "deny", "match": "unknown", "target": "unknown"}, `field "effective_scope.duration" must be one of: once, session, persistent, unknown`},
		{"bad match", map[string]any{"duration": "unknown", "match": "bogus", "target": "unknown"}, `field "effective_scope.match" must be one of:`},
		{"bad target", map[string]any{"duration": "unknown", "match": "unknown", "target": "bogus"}, `field "effective_scope.target" must be one of:`},
		{"null duration", map[string]any{"duration": nil, "match": "unknown", "target": "unknown"}, `field "effective_scope.duration" must be one of:`},
	} {
		add("scope "+tc.name, mutate(func(m map[string]any) { m["effective_scope"] = tc.val }), tc.want)
	}

	// subject violations.
	for _, tc := range []struct {
		name string
		val  any
		want string
	}{
		{"string", "x", `field "subject" must be an object`},
		{"null", nil, `field "subject" must be an object`},
		{"array", []any{}, `field "subject" must be an object`},
		{"empty object", map[string]any{}, `field "subject" must contain run_id and/or role`},
		{"pane_id key", map[string]any{"pane_id": "w1:p1"}, "unsupported field in subject"},
		{"extra key", map[string]any{"run_id": "r-1", "note": "x"}, "unsupported field in subject"},
		{"uppercase run_id", map[string]any{"run_id": "R-1"}, `field "subject.run_id" must match`},
		{"bad chars run_id", map[string]any{"run_id": "bad id!"}, `field "subject.run_id" must match`},
		{"empty role", map[string]any{"role": ""}, `field "subject.role" must match`},
		{"number run_id", map[string]any{"run_id": 123}, `field "subject.run_id" must match`},
		{"null run_id", map[string]any{"run_id": nil}, `field "subject.run_id" must match`},
		{"bad role", map[string]any{"role": "Not A Role"}, `field "subject.role" must match`},
	} {
		add("subject "+tc.name, mutate(func(m map[string]any) { m["subject"] = tc.val }), tc.want)
	}

	// choice / choice_source consistency.
	add("choice absent from offered", mutate(func(m map[string]any) {
		m["offered"] = []any{map[string]any{"choice": "once"}, map[string]any{"choice": "deny"}}
		m["choice"] = "persistent"
		m["choice_source"] = "observed"
	}), `field "choice" must match an offered option when offered is nonempty`)
	add("unknown choice with observed source", mutate(func(m map[string]any) {
		m["choice_source"] = "observed"
	}), `field "choice_source" must be unknown when choice is unknown`)
	add("known choice with unknown source", mutate(func(m map[string]any) {
		m["choice"] = "once"
		m["choice_source"] = "unknown"
	}), `field "choice_source" must be observed or human_report when choice is known`)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := approvalTestParse(t, tc.data)
			approvalTestAssertInvalid(t, err, tc.want)
		})
	}
}

// TestApprovalParsePayloadSingleObject covers inputs that are not exactly
// one JSON object: non-objects, trailing values, and malformed JSON. Every
// failure maps to the same fixed reason without echoing input.
func TestApprovalParsePayloadSingleObject(t *testing.T) {
	valid := approvalTestJSON(t, approvalTestPayload())
	cases := []struct {
		name string
		data []byte
	}{
		{"empty", []byte{}},
		{"whitespace", []byte("  \n\t ")},
		{"null", []byte("null")},
		{"array", []byte("[]")},
		{"string", []byte(`"hello"`)},
		{"number", []byte("123")},
		{"bool", []byte("true")},
		{"two objects", append(append([]byte{}, valid...), append([]byte(" "), valid...)...)},
		{"object then garbage", append(append([]byte{}, valid...), []byte(" garbage")...)},
		{"object then number", append(append([]byte{}, valid...), []byte(" 123")...)},
		{"truncated", []byte(`{"kind":"approval","harness":`)},
		{"malformed", []byte("{not json")},
		{"bare token", []byte("not json")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := approvalTestParse(t, tc.data)
			approvalTestAssertInvalid(t, err, "payload must be a single JSON object")
		})
	}

	t.Run("trailing newline accepted", func(t *testing.T) {
		data := append(append([]byte{}, valid...), '\n')
		if _, err := approvalTestParse(t, data); err != nil {
			t.Fatalf("ParseApprovalPayload rejected trailing newline: %v", err)
		}
	})
}

func TestApprovalParsePayloadSizeLimit(t *testing.T) {
	valid := approvalTestJSON(t, approvalTestPayload())
	pad := func(total int) []byte {
		out := append([]byte{}, valid...)
		return append(out, bytes.Repeat([]byte(" "), total-len(valid))...)
	}

	t.Run("65536 bytes accepted", func(t *testing.T) {
		if _, err := approvalTestParse(t, pad(approvalMaxPayloadBytes)); err != nil {
			t.Fatalf("ParseApprovalPayload rejected exactly %d bytes: %v", approvalMaxPayloadBytes, err)
		}
	})
	t.Run("65537 bytes rejected", func(t *testing.T) {
		_, err := approvalTestParse(t, pad(approvalMaxPayloadBytes+1))
		approvalTestAssertInvalid(t, err, "payload exceeds 65536 bytes")
	})
}

// TestApprovalParsePayloadDuplicateKeys locks the last-wins decode: a
// duplicated key validates as its last value.
func TestApprovalParsePayloadDuplicateKeys(t *testing.T) {
	valid := string(approvalTestJSON(t, approvalTestPayload()))

	t.Run("last wins", func(t *testing.T) {
		dup := strings.Replace(valid, `"harness":"agy"`, `"harness":"agy","harness":"devin"`, 1)
		ev, err := approvalTestParse(t, []byte(dup))
		if err != nil {
			t.Fatalf("ParseApprovalPayload failed: %v", err)
		}
		if ev.Harness != "devin" {
			t.Fatalf("Harness = %q, want last-wins %q", ev.Harness, "devin")
		}
	})

	t.Run("last value validated", func(t *testing.T) {
		dup := strings.Replace(valid, `"harness":"agy"`, `"harness":"devin","harness":"bogus"`, 1)
		_, err := approvalTestParse(t, []byte(dup))
		approvalTestAssertInvalid(t, err, `field "harness" must be one of:`)
	})
}

// TestApprovalParsePayloadNoEcho verifies rejected input — including
// canary strings — never appears in diagnostics.
func TestApprovalParsePayloadNoEcho(t *testing.T) {
	canary := "ghp_CANARY0123456789abcdefABCDEF"
	cases := []struct {
		name string
		data []byte
	}{
		{"command field", approvalTestMutateJSON(t, func(m map[string]any) { m["command"] = canary })},
		{"unknown field", approvalTestMutateJSON(t, func(m map[string]any) { m[canary] = "x" })},
		{"operation", approvalTestMutateJSON(t, func(m map[string]any) { m["operation"] = canary })},
		{"offered element", approvalTestOfferedJSON(t, []any{canary})},
		{"subject run_id", approvalTestMutateJSON(t, func(m map[string]any) {
			m["subject"] = map[string]any{"run_id": canary}
		})},
		{"malformed json", []byte(`{"kind":"approval","huh":"` + canary + `"`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := approvalTestParse(t, tc.data)
			if err == nil {
				t.Fatal("ParseApprovalPayload succeeded, want rejection")
			}
			if strings.Contains(err.Error(), canary) {
				t.Fatalf("error %q echoes rejected input", err.Error())
			}
		})
	}
}

// TestApprovalRecommendationAndScopeRoundTrip records three observations
// proving recommendation (none vs unknown vs known), choice, source, and
// each effective_scope dimension round-trip independently through storage.
func TestApprovalRecommendationAndScopeRoundTrip(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		name           string
		recommendation string
		choice         string
		source         string
		scope          ApprovalScope
	}{
		{"known decision", "once", "session", "human_report",
			ApprovalScope{Duration: "unknown", Match: "prefix", Target: "worktree"}},
		{"no recommendation", "none", "unknown", "unknown",
			ApprovalScope{Duration: "unknown", Match: "unknown", Target: "unknown"}},
		{"unobserved recommendation", "unknown", "deny", "observed",
			ApprovalScope{Duration: "session", Match: "exact", Target: "command"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := approvalTestMutateJSON(t, func(m map[string]any) {
				m["recommendation"] = tc.recommendation
				m["choice"] = tc.choice
				m["choice_source"] = tc.source
				m["effective_scope"] = map[string]any{
					"duration": tc.scope.Duration, "match": tc.scope.Match, "target": tc.scope.Target,
				}
			})
			ev, err := approvalTestParse(t, payload)
			if err != nil {
				t.Fatalf("ParseApprovalPayload failed: %v", err)
			}
			stored, err := WriteApproval(filepath.Join(root, tc.name), ev)
			if err != nil {
				t.Fatalf("WriteApproval failed: %v", err)
			}
			events, err := LoadApprovals(filepath.Join(root, tc.name))
			if err != nil {
				t.Fatalf("LoadApprovals failed: %v", err)
			}
			if len(events) != 1 {
				t.Fatalf("LoadApprovals returned %d events, want 1", len(events))
			}
			got := events[0]
			if got.Recommendation != tc.recommendation || got.Choice != tc.choice ||
				got.ChoiceSource != tc.source || got.EffectiveScope != tc.scope {
				t.Fatalf("round-trip mismatch: %+v", got)
			}
			if !reflect.DeepEqual(got, stored) {
				t.Fatalf("stored event %+v != loaded %+v", stored, got)
			}
		})
	}
}

// TestApprovalWriteApprovalStampsAndStores verifies WriteApproval stamps
// schema_version/event_id/ts, overwrites caller-supplied values, carries
// subject and repository, and round-trips through LoadApprovals.
func TestApprovalWriteApprovalStampsAndStores(t *testing.T) {
	root := t.TempDir()
	ev := approvalTestEvent()
	ev.SchemaVersion = 99
	ev.EventID = "caller-supplied"
	ev.Timestamp = "not-a-time"
	ev.Subject = &ApprovalSubject{RunID: "run-1", Role: "coder"}
	ev.Repository = "rc1-0123456789abcdef0123456789abcdef"

	stored, err := WriteApproval(root, ev)
	if err != nil {
		t.Fatalf("WriteApproval failed: %v", err)
	}
	if stored.SchemaVersion != ApprovalSchemaVersion {
		t.Fatalf("SchemaVersion = %d, want %d", stored.SchemaVersion, ApprovalSchemaVersion)
	}
	if !approvalEventIDRe.MatchString(stored.EventID) {
		t.Fatalf("EventID = %q does not match %s", stored.EventID, approvalEventIDRe)
	}
	ts, err := time.Parse(time.RFC3339Nano, stored.Timestamp)
	if err != nil || !strings.HasSuffix(stored.Timestamp, "Z") || ts.Location() != time.UTC {
		t.Fatalf("Timestamp = %q is not RFC3339Nano UTC", stored.Timestamp)
	}
	if stored.Subject == nil || stored.Subject.RunID != "run-1" || stored.Subject.Role != "coder" {
		t.Fatalf("Subject = %+v", stored.Subject)
	}
	if stored.Repository != "rc1-0123456789abcdef0123456789abcdef" {
		t.Fatalf("Repository = %q", stored.Repository)
	}

	eventsDir := approvalTestEventsDir(t, root)
	filename := strings.TrimPrefix(stored.EventID, "apv-") + ".json"
	path := filepath.Join(eventsDir, filename)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("event file %s: %v", path, err)
	}
	if !bytes.Contains(data, []byte(`"kind": "approval"`)) {
		t.Fatalf("event file missing kind: %s", data)
	}

	events, err := LoadApprovals(root)
	if err != nil {
		t.Fatalf("LoadApprovals failed: %v", err)
	}
	if len(events) != 1 || !reflect.DeepEqual(events[0], stored) {
		t.Fatalf("LoadApprovals = %+v, want stored %+v", events, stored)
	}
}

// TestApprovalWriteApprovalRejectsInvalid proves validation runs before any
// I/O: every invalid event fails with ErrInvalidInput and creates no
// directory or file.
func TestApprovalWriteApprovalRejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*ApprovalEvent)
	}{
		{"bad kind", func(e *ApprovalEvent) { e.Kind = "verdict" }},
		{"bad harness", func(e *ApprovalEvent) { e.Harness = "bogus" }},
		{"token operation", func(e *ApprovalEvent) { e.Operation = "ghp_secret" }},
		{"once with match", func(e *ApprovalEvent) {
			e.Offered = []ApprovalOption{{Choice: "once", Match: "exact"}}
		}},
		{"duplicate offered", func(e *ApprovalEvent) {
			e.Offered = []ApprovalOption{{Choice: "once"}, {Choice: "once"}}
		}},
		{"choice not offered", func(e *ApprovalEvent) {
			e.Offered = []ApprovalOption{{Choice: "once"}, {Choice: "deny"}}
			e.Choice = "persistent"
			e.ChoiceSource = "observed"
		}},
		{"unknown choice observed source", func(e *ApprovalEvent) { e.ChoiceSource = "observed" }},
		{"deny duration", func(e *ApprovalEvent) { e.EffectiveScope.Duration = "deny" }},
		{"empty subject", func(e *ApprovalEvent) { e.Subject = &ApprovalSubject{} }},
		{"bad subject", func(e *ApprovalEvent) { e.Subject = &ApprovalSubject{RunID: "BAD ID"} }},
		{"bad repository", func(e *ApprovalEvent) { e.Repository = "not-a-key" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			ev := approvalTestEvent()
			tc.mut(&ev)
			_, err := WriteApproval(root, ev)
			approvalTestAssertInvalid(t, err, "invalid payload:")
			dir := approvalTestEventsDir(t, root)
			if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("rejected WriteApproval created %s", dir)
			}
		})
	}
}

func TestApprovalLoadApprovalsEmpty(t *testing.T) {
	events, err := LoadApprovals(t.TempDir())
	if err != nil {
		t.Fatalf("LoadApprovals failed: %v", err)
	}
	if events == nil || len(events) != 0 {
		t.Fatalf("LoadApprovals = %#v, want non-nil empty slice", events)
	}
}

// TestApprovalLoadApprovalsSkipsNonEvents verifies subdirectories, dotfiles,
// .tmp files, and non-.json names are skipped.
func TestApprovalLoadApprovalsSkipsNonEvents(t *testing.T) {
	root := t.TempDir()
	dir := approvalTestEventsDir(t, root)
	approvalTestWriteEventFile(t, dir, "1000-aaaaaaaaaaaaaaaa.json", approvalTestStoredEvent())
	approvalTestWriteEventFile(t, dir, ".hidden.json", approvalTestStoredEvent())
	approvalTestWriteEventFile(t, dir, "notes.txt", approvalTestStoredEvent())
	approvalTestWriteEventFile(t, dir, "data.json.tmp", approvalTestStoredEvent())
	approvalTestWriteEventFile(t, dir, ".DS_Store", approvalTestStoredEvent())
	if err := os.MkdirAll(filepath.Join(dir, "sub.json"), 0o700); err != nil {
		t.Fatal(err)
	}

	events, err := LoadApprovals(root)
	if err != nil {
		t.Fatalf("LoadApprovals failed: %v", err)
	}
	if len(events) != 1 || events[0].EventID != "apv-1767225600000000000-0123456789abcdef" {
		t.Fatalf("LoadApprovals = %+v, want the single valid event", events)
	}
}

// TestApprovalLoadApprovalsOrdering verifies (parsed UTC ts, event_id)
// ordering including same-timestamp ties.
func TestApprovalLoadApprovalsOrdering(t *testing.T) {
	root := t.TempDir()
	dir := approvalTestEventsDir(t, root)
	mk := func(ts, idHex string) ApprovalEvent {
		ev := approvalTestStoredEvent()
		ev.Timestamp = ts
		ev.EventID = "apv-1-" + idHex
		return ev
	}
	approvalTestWriteEventFile(t, dir, "b.json", mk("2026-01-01T00:00:02Z", "bbbbbbbbbbbbbbbb"))
	approvalTestWriteEventFile(t, dir, "a.json", mk("2026-01-01T00:00:01Z", "ffffffffffffffff"))
	approvalTestWriteEventFile(t, dir, "c.json", mk("2026-01-01T00:00:01Z", "aaaaaaaaaaaaaaaa"))

	events, err := LoadApprovals(root)
	if err != nil {
		t.Fatalf("LoadApprovals failed: %v", err)
	}
	wantIDs := []string{
		"apv-1-aaaaaaaaaaaaaaaa",
		"apv-1-ffffffffffffffff",
		"apv-1-bbbbbbbbbbbbbbbb",
	}
	if len(events) != len(wantIDs) {
		t.Fatalf("LoadApprovals returned %d events, want %d", len(events), len(wantIDs))
	}
	for i, want := range wantIDs {
		if events[i].EventID != want {
			t.Fatalf("events[%d].EventID = %q, want %q", i, events[i].EventID, want)
		}
	}
}

// TestApprovalLoadApprovalsV1Compat proves stored schema_version 1 records
// written before the v2 bump still load cleanly alongside v2 records.
func TestApprovalLoadApprovalsV1Compat(t *testing.T) {
	root := t.TempDir()
	eventsDir := approvalTestEventsDir(t, root)

	v1 := approvalTestStoredMap(t, approvalTestStoredEvent())
	v1["schema_version"] = 1
	approvalTestWriteStoredJSON(t, eventsDir, "1-0000000000000000.json", v1)

	v2Stored, err := WriteApproval(root, approvalTestEvent())
	if err != nil {
		t.Fatalf("WriteApproval failed: %v", err)
	}

	events, err := LoadApprovals(root)
	if err != nil {
		t.Fatalf("LoadApprovals failed: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("LoadApprovals returned %d events, want 2 (v1 + v2): %+v", len(events), events)
	}
	var v1Loaded, v2Loaded bool
	for _, ev := range events {
		switch {
		case ev.SchemaVersion == 1 && ev.EventID == "apv-1767225600000000000-0123456789abcdef":
			v1Loaded = true
		case ev.SchemaVersion == ApprovalSchemaVersion && ev.EventID == v2Stored.EventID:
			v2Loaded = true
		}
	}
	if !v1Loaded {
		t.Fatalf("v1 record not loaded unchanged: %+v", events)
	}
	if !v2Loaded {
		t.Fatalf("v2 record not loaded: %+v", events)
	}
}

// TestApprovalLoadApprovalsStoredRejections covers stored-mode validation:
// Paddock-assigned fields, repository format, and every payload rule
// applied to stored records.
func TestApprovalLoadApprovalsStoredRejections(t *testing.T) {
	storedMap := func(t *testing.T) map[string]any {
		return approvalTestStoredMap(t, approvalTestStoredEvent())
	}
	cases := []struct {
		name string
		mut  func(map[string]any)
		want string
	}{
		{"schema_version zero", func(m map[string]any) { m["schema_version"] = 0 }, "unsupported schema_version"},
		{"schema_version future", func(m map[string]any) { m["schema_version"] = 3 }, "unsupported schema_version"},
		{"schema_version negative", func(m map[string]any) { m["schema_version"] = -1 }, "unsupported schema_version"},
		{"schema_version string", func(m map[string]any) { m["schema_version"] = "1" }, `field "schema_version" must be an integer`},
		{"schema_version float", func(m map[string]any) { m["schema_version"] = 1.5 }, `field "schema_version" must be an integer`},
		{"missing schema_version", func(m map[string]any) { delete(m, "schema_version") }, `missing required field "schema_version"`},
		{"missing event_id", func(m map[string]any) { delete(m, "event_id") }, `missing required field "event_id"`},
		{"missing ts", func(m map[string]any) { delete(m, "ts") }, `missing required field "ts"`},
		{"missing kind", func(m map[string]any) { delete(m, "kind") }, `missing required field "kind"`},
		{"bad event_id", func(m map[string]any) { m["event_id"] = "evt-1-aaaa" }, `field "event_id" must match ^apv-`},
		{"empty event_id", func(m map[string]any) { m["event_id"] = "" }, `field "event_id" must match ^apv-`},
		{"ts with offset", func(m map[string]any) { m["ts"] = "2026-01-01T00:00:00+09:00" }, `field "ts" must be an RFC3339`},
		{"ts no zone", func(m map[string]any) { m["ts"] = "2026-01-01T00:00:00" }, `field "ts" must be an RFC3339`},
		{"ts bad format", func(m map[string]any) { m["ts"] = "2026-01-01 00:00:00Z" }, `field "ts" must be an RFC3339`},
		{"ts comma fraction", func(m map[string]any) { m["ts"] = "2026-01-01T00:00:00,123Z" }, `field "ts" must be an RFC3339`},
		{"ts non-canonical fraction", func(m map[string]any) { m["ts"] = "2026-01-01T00:00:00.100Z" }, `field "ts" must be an RFC3339`},
		{"repository bad", func(m map[string]any) { m["repository"] = "bogus" }, `field "repository" must match ^rc1-`},
		{"repository number", func(m map[string]any) { m["repository"] = 123 }, `field "repository" must match ^rc1-`},
		{"extra stored key", func(m map[string]any) { m["pane_id"] = "w1:p1" }, "unsupported field in top-level object"},
		{"bad harness", func(m map[string]any) { m["harness"] = "bogus" }, `field "harness" must be one of:`},
		{"missing offered", func(m map[string]any) { delete(m, "offered") }, `missing required field "offered"`},
		{"duplicate offered", func(m map[string]any) {
			m["offered"] = []any{map[string]any{"choice": "once"}, map[string]any{"choice": "once"}}
		}, "duplicates an earlier option"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := approvalTestEventsDir(t, root)
			m := storedMap(t)
			tc.mut(m)
			approvalTestWriteStoredJSON(t, dir, "1-aaaaaaaaaaaaaaaa.json", m)
			_, err := LoadApprovals(root)
			if err == nil {
				t.Fatalf("LoadApprovals succeeded, want rejection containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), "approval event file") {
				t.Fatalf("error %q lacks 'approval event file' prefix", err.Error())
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.want)
			}
		})
	}
}

// TestApprovalLoadApprovalsRejectsNonCanonicalOffered verifies stored-mode
// canonical-order enforcement: a stored offered array that is valid but out
// of canonical (choice, match) order is rejected, never silently re-sorted.
func TestApprovalLoadApprovalsRejectsNonCanonicalOffered(t *testing.T) {
	root := t.TempDir()
	dir := approvalTestEventsDir(t, root)
	m := approvalTestStoredMap(t, approvalTestStoredEvent())
	m["offered"] = []any{
		map[string]any{"choice": "deny"},
		map[string]any{"choice": "once"},
		map[string]any{"choice": "session", "match": "prefix"},
		map[string]any{"choice": "persistent", "match": "prefix"},
	}
	approvalTestWriteStoredJSON(t, dir, "1-aaaaaaaaaaaaaaaa.json", m)

	_, err := LoadApprovals(root)
	if err == nil {
		t.Fatal("LoadApprovals accepted non-canonical stored offered, want rejection")
	}
	if !strings.Contains(err.Error(), `field "offered" must be in canonical order`) {
		t.Fatalf("error %q does not report canonical-order violation", err.Error())
	}
}

// TestApprovalLoadApprovalsStoredValid verifies stored records carrying
// subject and repository load with every field preserved.
func TestApprovalLoadApprovalsStoredValid(t *testing.T) {
	root := t.TempDir()
	dir := approvalTestEventsDir(t, root)
	ev := approvalTestStoredEvent()
	ev.Subject = &ApprovalSubject{RunID: "run-1", Role: "coder"}
	ev.Repository = "rc1-0123456789abcdef0123456789abcdef"
	approvalTestWriteEventFile(t, dir, "1-aaaaaaaaaaaaaaaa.json", ev)

	events, err := LoadApprovals(root)
	if err != nil {
		t.Fatalf("LoadApprovals failed: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("LoadApprovals returned %d events, want 1", len(events))
	}
	got := events[0]
	if got.Subject == nil || got.Subject.RunID != "run-1" || got.Subject.Role != "coder" {
		t.Fatalf("Subject = %+v", got.Subject)
	}
	if got.Repository != "rc1-0123456789abcdef0123456789abcdef" {
		t.Fatalf("Repository = %q", got.Repository)
	}
}

// TestApprovalLoadApprovalsStoredNoEcho verifies a stored file containing a
// canary value fails without echoing it.
func TestApprovalLoadApprovalsStoredNoEcho(t *testing.T) {
	canary := "ghp_CANARY0123456789abcdefABCDEF"
	root := t.TempDir()
	dir := approvalTestEventsDir(t, root)
	m := approvalTestStoredMap(t, approvalTestStoredEvent())
	m["harness"] = canary
	approvalTestWriteStoredJSON(t, dir, "1-aaaaaaaaaaaaaaaa.json", m)

	_, err := LoadApprovals(root)
	if err == nil {
		t.Fatal("LoadApprovals succeeded, want rejection")
	}
	if strings.Contains(err.Error(), canary) {
		t.Fatalf("error %q echoes stored file content", err.Error())
	}
}

// TestApprovalConcurrentWrite hammers WriteApproval from 32 goroutines and
// verifies every event lands, IDs are unique, and LoadApprovals returns
// them in deterministic order. Run with -race.
func TestApprovalConcurrentWrite(t *testing.T) {
	root := t.TempDir()
	const n = 32
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = WriteApproval(root, approvalTestEvent())
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("WriteApproval %d failed: %v", i, err)
		}
	}

	events, err := LoadApprovals(root)
	if err != nil {
		t.Fatalf("LoadApprovals failed: %v", err)
	}
	if len(events) != n {
		t.Fatalf("LoadApprovals returned %d events, want %d", len(events), n)
	}
	seen := make(map[string]bool, n)
	for i, ev := range events {
		if seen[ev.EventID] {
			t.Fatalf("duplicate event_id %q", ev.EventID)
		}
		seen[ev.EventID] = true
		if i > 0 {
			prev := events[i-1]
			prevTS, err1 := time.Parse(time.RFC3339Nano, prev.Timestamp)
			curTS, err2 := time.Parse(time.RFC3339Nano, ev.Timestamp)
			if err1 != nil || err2 != nil {
				t.Fatalf("unparseable ts in loaded events: %q / %q", prev.Timestamp, ev.Timestamp)
			}
			if prevTS.After(curTS) || (prevTS.Equal(curTS) && prev.EventID > ev.EventID) {
				t.Fatalf("events out of order at %d: %+v then %+v", i, prev, ev)
			}
		}
	}
}

// TestApprovalIsolationFromRunLedger proves a malformed approval file fails
// LoadApprovals while the same ledger root's run memory, verdict, and gate
// results are completely unaffected.
func TestApprovalIsolationFromRunLedger(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	ctx := context.Background()
	repoKey, err := ResolveRepoKey(ctx, repo)
	if err != nil {
		t.Fatalf("ResolveRepoKey failed: %v", err)
	}
	sha := gitRun(t, repo, "rev-parse", "HEAD")

	if _, _, err := WriteEvent(ledgerDir, repoKey, Event{
		Kind: "memory", MemoryType: "decision", Body: "keep schema_version 1",
		RunID: "run-1", WorkItemID: "wi-1", ActorRole: "coder", OriginMode: "fleet",
	}); err != nil {
		t.Fatalf("WriteEvent(memory) failed: %v", err)
	}
	if _, _, err := WriteEvent(ledgerDir, repoKey, Event{
		Kind: "verdict", RunID: "run-1", WorkItemID: "wi-1",
		ActorRole: "reviewer", OriginMode: "fleet", Provenance: "verified",
		Verdict: "pass", CommitSHA: sha, Target: "wi", Summary: "looks good",
	}); err != nil {
		t.Fatalf("WriteEvent(verdict) failed: %v", err)
	}

	memBefore, err := ListMemory(ctx, MemoryListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: repo})
	if err != nil {
		t.Fatalf("ListMemory failed: %v", err)
	}
	verBefore, err := ListVerdicts(ctx, VerdictListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: repo})
	if err != nil {
		t.Fatalf("ListVerdicts failed: %v", err)
	}
	gateBefore, err := CheckGate(ctx, GateCheckRequest{RunID: "run-1", SHA: "HEAD", LedgerDir: ledgerDir, CWD: repo})
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if !gateBefore.Passed {
		t.Fatalf("fixture gate not passing: %+v", gateBefore.Failures)
	}

	// Plant a malformed approval record under the same ledger root.
	eventsDir := approvalTestEventsDir(t, ledgerDir)
	if err := os.MkdirAll(eventsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(eventsDir, "1-0000000000000000.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadApprovals(ledgerDir); err == nil {
		t.Fatal("LoadApprovals succeeded with malformed approval file, want error")
	}

	memAfter, err := ListMemory(ctx, MemoryListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: repo})
	if err != nil {
		t.Fatalf("ListMemory after malformed approval failed: %v", err)
	}
	verAfter, err := ListVerdicts(ctx, VerdictListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: repo})
	if err != nil {
		t.Fatalf("ListVerdicts after malformed approval failed: %v", err)
	}
	gateAfter, err := CheckGate(ctx, GateCheckRequest{RunID: "run-1", SHA: "HEAD", LedgerDir: ledgerDir, CWD: repo})
	if err != nil {
		t.Fatalf("CheckGate after malformed approval failed: %v", err)
	}
	if !reflect.DeepEqual(memBefore, memAfter) {
		t.Fatalf("ListMemory changed: before %+v after %+v", memBefore, memAfter)
	}
	if !reflect.DeepEqual(verBefore, verAfter) {
		t.Fatalf("ListVerdicts changed: before %+v after %+v", verBefore, verAfter)
	}
	if !reflect.DeepEqual(gateBefore, gateAfter) {
		t.Fatalf("CheckGate changed: before %+v after %+v", gateBefore, gateAfter)
	}
}

// TestApprovalPayloadHarnessCodex proves the codex agent kind is accepted
// end to end: payload parse, WriteApproval validation stamping
// schema_version 2, and LoadApprovals round-trip (the acceptance side of
// the drift guard in TestApprovalHarnessCoversAgentProfiles).
func TestApprovalPayloadHarnessCodex(t *testing.T) {
	ev, err := approvalTestParse(t, approvalTestMutateJSON(t, func(m map[string]any) {
		m["harness"] = "codex"
	}))
	if err != nil {
		t.Fatalf("ParseApprovalPayload rejected codex harness: %v", err)
	}
	if ev.Harness != "codex" {
		t.Fatalf("Harness = %q, want codex", ev.Harness)
	}

	root := t.TempDir()
	want := approvalTestEvent()
	want.Harness = "codex"
	stored, err := WriteApproval(root, want)
	if err != nil {
		t.Fatalf("WriteApproval failed: %v", err)
	}
	if stored.SchemaVersion != 2 {
		t.Fatalf("codex record SchemaVersion = %d, want 2", stored.SchemaVersion)
	}
	events, err := LoadApprovals(root)
	if err != nil {
		t.Fatalf("LoadApprovals failed: %v", err)
	}
	if len(events) != 1 || !reflect.DeepEqual(events[0], stored) {
		t.Fatalf("LoadApprovals = %+v, want stored %+v", events, stored)
	}
	if events[0].Harness != "codex" {
		t.Fatalf("round-trip Harness = %q, want codex", events[0].Harness)
	}
}

// TestApprovalHarnessCoversAgentProfiles is the harness drift guard: every
// agent profile kind must be representable in the approval harness enum.
func TestApprovalHarnessCoversAgentProfiles(t *testing.T) {
	for kind := range agentProfiles {
		if !approvalHarnessValues.contains(kind) {
			t.Errorf("agentProfiles key %q missing from approval harness enum %v", kind, approvalHarnessValues)
		}
	}
}
