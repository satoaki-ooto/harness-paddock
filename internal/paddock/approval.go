package paddock

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// ApprovalSchemaVersion is the schema version written to every approval
// event and the maximum version LoadApprovals accepts. Adding, removing, or
// renaming an enum value or field bumps it; older binaries then fail
// visibly on newer records instead of misreporting them.
const ApprovalSchemaVersion = 1

// approvalMaxPayloadBytes caps the JSON document ParseApprovalPayload and
// LoadApprovals accept.
const approvalMaxPayloadBytes = 65536

var (
	approvalEventIDRe    = regexp.MustCompile(`^apv-[0-9]{1,19}-[0-9a-f]{16}$`)
	approvalStoredRepoRe = regexp.MustCompile(`^rc1-[0-9a-f]{32}$`)
)

// ApprovalOption is one offered choice in an approval observation. Match is
// present only for session/persistent options and records which rule the
// option described; it is absent for once/deny.
type ApprovalOption struct {
	Choice string `json:"choice"`
	Match  string `json:"match,omitempty"`
}

// ApprovalScope records the effective permission dimensions observed after
// the interaction. Each dimension is independent and may be "unknown"; a
// refusal is a choice, never a duration.
type ApprovalScope struct {
	Duration string `json:"duration"`
	Match    string `json:"match"`
	Target   string `json:"target"`
}

// ApprovalSubject carries explicit run/role context for the observation. It
// is populated only from the payload — approval code never reads observer
// pane identity — and there is deliberately no pane_id field.
type ApprovalSubject struct {
	RunID string `json:"run_id,omitempty"`
	Role  string `json:"role,omitempty"`
}

// ApprovalEvent is one immutable approval observation record. Unlike the
// run-ledger Event it is run-optional: subject context is explicit opt-in
// and repository is an opaque correlation key, never a name or path.
type ApprovalEvent struct {
	SchemaVersion int    `json:"schema_version"`
	EventID       string `json:"event_id"`
	Kind          string `json:"kind"` // always "approval"
	Timestamp     string `json:"ts"`   // RFC3339Nano UTC
	Harness       string `json:"harness"`
	RequestKind   string `json:"request_kind"`
	Operation     string `json:"operation"`
	// Offered: nil = unseen/partial (null); non-nil empty = confirmed none
	// ([]); non-empty = the full canonically ordered option list. No
	// omitempty: nil must marshal as null, not be dropped.
	Offered        []ApprovalOption `json:"offered"`
	Recommendation string           `json:"recommendation"`
	Choice         string           `json:"choice"`
	ChoiceSource   string           `json:"choice_source"`
	EffectiveScope ApprovalScope    `json:"effective_scope"`
	Subject        *ApprovalSubject `json:"subject,omitempty"`
	Repository     string           `json:"repository,omitempty"`
}

// approvalEnum is a closed set of allowed field values in the order
// diagnostics print them.
type approvalEnum []string

func (e approvalEnum) contains(s string) bool {
	for _, v := range e {
		if v == s {
			return true
		}
	}
	return false
}

func (e approvalEnum) String() string { return strings.Join(e, ", ") }

var (
	approvalKindValues        = approvalEnum{"approval"}
	approvalHarnessValues     = approvalEnum{"claude", "agy", "codex", "devin", "droid", "pi", "pig", "octet", "unknown"}
	approvalRequestKindValues = approvalEnum{"command", "file_read", "file_write", "network", "mcp_tool", "workspace_trust", "unknown"}
	approvalOperationValues   = approvalEnum{"git", "gh", "go", "mise", "make", "npm", "npx", "pnpm", "yarn", "cargo", "python", "node", "docker", "kubectl", "curl", "wget", "ssh", "rm", "pdk", "herdr", "wt", "openspec", "unknown"}
	// Declaration order defines the canonical sort order for offered options.
	approvalOptionChoiceValues = approvalEnum{"once", "session", "persistent", "deny"}
	// Declaration order defines the canonical match sort order within a choice.
	approvalMatchValues          = approvalEnum{"exact", "prefix", "pattern", "any", "unknown"}
	approvalRecommendationValues = approvalEnum{"once", "session", "persistent", "deny", "none", "unknown"}
	approvalChoiceValues         = approvalEnum{"once", "session", "persistent", "deny", "unknown"}
	approvalChoiceSourceValues   = approvalEnum{"observed", "human_report", "unknown"}
	approvalDurationValues       = approvalEnum{"once", "session", "persistent", "unknown"}
	approvalScopeTargetValues    = approvalEnum{"command", "file", "directory", "worktree", "repository", "host", "tool", "unknown"}
)

// approvalPayloadKeys and approvalStoredKeys list the accepted top-level
// keys in stored field order; approvalStoredKeys adds the Paddock-assigned
// fields that only LoadApprovals accepts.
var approvalPayloadKeys = []string{
	"kind", "harness", "request_kind", "operation", "offered",
	"recommendation", "choice", "choice_source", "effective_scope", "subject",
}
var approvalStoredKeys = []string{
	"schema_version", "event_id", "kind", "ts", "harness", "request_kind",
	"operation", "offered", "recommendation", "choice", "choice_source",
	"effective_scope", "subject", "repository",
}

var (
	approvalPayloadKeySet = approvalKeySet(approvalPayloadKeys)
	approvalStoredKeySet  = approvalKeySet(approvalStoredKeys)
)

func approvalKeySet(keys []string) map[string]bool {
	set := make(map[string]bool, len(keys))
	for _, k := range keys {
		set[k] = true
	}
	return set
}

// ApprovalInputError reports a payload or stored-record validation failure.
// Its message is built only from schema constants — field paths, reason
// codes, and allowed values — so rejected input is never echoed. It wraps
// ErrInvalidInput, which the CLI maps to exit code 2.
type ApprovalInputError struct {
	msg string
}

func (e *ApprovalInputError) Error() string { return e.msg }
func (e *ApprovalInputError) Unwrap() error { return ErrInvalidInput }

func approvalInputError(msg string) *ApprovalInputError {
	return &ApprovalInputError{msg: msg}
}

func approvalInputErrorf(format string, args ...any) *ApprovalInputError {
	return &ApprovalInputError{msg: fmt.Sprintf(format, args...)}
}

// ApprovalEventsDir returns <ledgerRoot>/approvals/events and performs no
// I/O. The "approvals" segment can never collide with a run-ledger
// <repo-key> directory, keeping the two streams disjoint.
func ApprovalEventsDir(ledgerRoot string) (string, error) {
	if ledgerRoot == "" {
		return "", errors.New("ledger root is empty")
	}
	return filepath.Join(ledgerRoot, "approvals", "events"), nil
}

// ParseApprovalPayload reads at most 65536 bytes from r and validates them
// as exactly one approval observation payload. Payload-assigned fields
// (schema_version, event_id, ts, repository) are rejected as unsupported;
// Paddock stamps them later in WriteApproval.
func ParseApprovalPayload(r io.Reader) (ApprovalEvent, error) {
	data, err := io.ReadAll(io.LimitReader(r, approvalMaxPayloadBytes+1))
	if err != nil {
		return ApprovalEvent{}, fmt.Errorf("read approval payload: %w", err)
	}
	return decodeApprovalPayload(data, false)
}

// WriteApproval validates ev, stamps schema_version, event_id, and ts from
// a single UTC instant, and appends the event as one immutable JSON file
// under <ledgerRoot>/approvals/events/. Any caller-supplied schema_version,
// event_id, or ts is overwritten. Validation runs before any I/O, so a
// rejected event creates no directory and no file.
func WriteApproval(ledgerRoot string, ev ApprovalEvent) (ApprovalEvent, error) {
	eventsDir, err := ApprovalEventsDir(ledgerRoot)
	if err != nil {
		return ApprovalEvent{}, err
	}
	norm, err := approvalNormalizeEvent(ev)
	if err != nil {
		return ApprovalEvent{}, err
	}
	now := time.Now().UTC()
	var randBytes [8]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		return ApprovalEvent{}, fmt.Errorf("generate approval event id: %w", err)
	}
	hexID := hex.EncodeToString(randBytes[:])
	nanos := now.UnixNano()
	norm.SchemaVersion = ApprovalSchemaVersion
	norm.EventID = fmt.Sprintf("apv-%d-%s", nanos, hexID)
	norm.Timestamp = now.Format(time.RFC3339Nano)

	data, err := json.MarshalIndent(norm, "", "  ")
	if err != nil {
		return ApprovalEvent{}, fmt.Errorf("marshal approval event: %w", err)
	}
	data = append(data, '\n')

	path := filepath.Join(eventsDir, fmt.Sprintf("%d-%s.json", nanos, hexID))
	if err := os.MkdirAll(eventsDir, 0o700); err != nil {
		return ApprovalEvent{}, fmt.Errorf("create approval events dir %s: %w", eventsDir, err)
	}
	// deliberate: no O_EXCL/link publish; 64-bit random + nanos makes
	// rename-overwrite negligible. Switch to link(2)-publish if collisions
	// are ever observed.
	if err := writeFileAtomic(eventsDir, path, data); err != nil {
		return ApprovalEvent{}, err
	}
	return norm, nil
}

// LoadApprovals reads every approval event under
// <ledgerRoot>/approvals/events/ in deterministic order ((parsed UTC ts
// ascending, lexical event_id ascending)). It is strictly read-only: a
// missing events directory yields an empty slice, while subdirectories,
// dotfiles, .tmp files, and non-.json files are skipped. Any .json file
// that is unreadable or fails stored-mode validation fails the whole read
// without echoing file content.
func LoadApprovals(ledgerRoot string) ([]ApprovalEvent, error) {
	eventsDir, err := ApprovalEventsDir(ledgerRoot)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(eventsDir)
	if errors.Is(err, os.ErrNotExist) {
		return []ApprovalEvent{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read approval events dir %s: %w", eventsDir, err)
	}

	type timedEvent struct {
		event ApprovalEvent
		ts    time.Time
	}
	timed := make([]timedEvent, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") ||
			strings.HasSuffix(name, ".tmp") || !strings.HasSuffix(name, ".json") {
			continue
		}
		path := filepath.Join(eventsDir, name)
		info, err := entry.Info()
		if err != nil {
			return nil, fmt.Errorf("approval event file %s: %w", path, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("approval event file %s: not a regular file", path)
		}
		if info.Size() > approvalMaxPayloadBytes {
			return nil, fmt.Errorf("approval event file %s: exceeds 65536 bytes", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("approval event file %s: %w", path, err)
		}
		ev, err := decodeApprovalPayload(data, true)
		if err != nil {
			return nil, fmt.Errorf("approval event file %s: %w", path, err)
		}
		ts, err := time.Parse(time.RFC3339Nano, ev.Timestamp)
		if err != nil {
			return nil, fmt.Errorf("approval event file %s: invalid ts: %w", path, err)
		}
		timed = append(timed, timedEvent{event: ev, ts: ts.UTC()})
	}

	sort.Slice(timed, func(i, j int) bool {
		if !timed[i].ts.Equal(timed[j].ts) {
			return timed[i].ts.Before(timed[j].ts)
		}
		return timed[i].event.EventID < timed[j].event.EventID
	})
	events := make([]ApprovalEvent, len(timed))
	for i, te := range timed {
		events[i] = te.event
	}
	return events, nil
}

// approvalInputDoc is the payload-shaped view of an ApprovalEvent. It lets
// WriteApproval re-validate caller-built events through the exact decoder
// ParseApprovalPayload uses, so writer and parser can never diverge.
type approvalInputDoc struct {
	Kind           string           `json:"kind"`
	Harness        string           `json:"harness"`
	RequestKind    string           `json:"request_kind"`
	Operation      string           `json:"operation"`
	Offered        []ApprovalOption `json:"offered"`
	Recommendation string           `json:"recommendation"`
	Choice         string           `json:"choice"`
	ChoiceSource   string           `json:"choice_source"`
	EffectiveScope ApprovalScope    `json:"effective_scope"`
	Subject        *ApprovalSubject `json:"subject,omitempty"`
}

// approvalNormalizeEvent validates ev by round-tripping it through the
// payload decoder and returns the canonical form (sorted offered options,
// parsed subject). The opaque repository key is checked against its format
// and carried over; schema_version, event_id, and ts are left for
// WriteApproval to stamp.
func approvalNormalizeEvent(ev ApprovalEvent) (ApprovalEvent, error) {
	data, err := json.Marshal(approvalInputDoc{
		Kind:           ev.Kind,
		Harness:        ev.Harness,
		RequestKind:    ev.RequestKind,
		Operation:      ev.Operation,
		Offered:        ev.Offered,
		Recommendation: ev.Recommendation,
		Choice:         ev.Choice,
		ChoiceSource:   ev.ChoiceSource,
		EffectiveScope: ev.EffectiveScope,
		Subject:        ev.Subject,
	})
	if err != nil {
		return ApprovalEvent{}, fmt.Errorf("marshal approval event: %w", err)
	}
	norm, err := decodeApprovalPayload(data, false)
	if err != nil {
		return ApprovalEvent{}, err
	}
	if ev.Repository != "" {
		if !approvalStoredRepoRe.MatchString(ev.Repository) {
			return ApprovalEvent{}, approvalInputError(`invalid payload: field "repository" must match ^rc1-[0-9a-f]{32}$`)
		}
		norm.Repository = ev.Repository
	}
	return norm, nil
}

// decodeApprovalPayload validates one JSON document into an ApprovalEvent.
// stored=false applies the ParseApprovalPayload contract; stored=true adds
// the Paddock-assigned fields and rejects a non-canonical stored offered
// order instead of re-sorting it. Every failure is an ApprovalInputError
// built from schema constants only.
func decodeApprovalPayload(data []byte, stored bool) (ApprovalEvent, error) {
	if len(data) > approvalMaxPayloadBytes {
		return ApprovalEvent{}, approvalInputError("invalid payload: payload exceeds 65536 bytes")
	}
	top, err := approvalTopObject(data)
	if err != nil {
		return ApprovalEvent{}, err
	}
	keySet, keyList := approvalPayloadKeySet, approvalPayloadKeys
	if stored {
		keySet, keyList = approvalStoredKeySet, approvalStoredKeys
	}
	for k := range top {
		if !keySet[k] {
			return ApprovalEvent{}, approvalInputErrorf("invalid payload: unsupported field in top-level object; allowed fields: %s", strings.Join(keyList, ", "))
		}
	}
	ev, err := approvalParseFields(top, stored)
	if err != nil {
		return ApprovalEvent{}, err
	}
	if err := approvalCheckChoiceConsistency(ev); err != nil {
		return ApprovalEvent{}, err
	}
	return ev, nil
}

// approvalTopObject decodes data as exactly one JSON object: the first
// Decode must yield an object and the second must hit io.EOF, so trailing
// values or garbage are rejected. Syntax errors map to the same fixed
// reason and are never surfaced.
//
// deliberate: duplicate keys are last-wins; only validated enum values are
// ever stored or printed, so no rejected input can leak. Switch to
// token-level decoding if canonical-input strictness is required.
func approvalTopObject(data []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var top map[string]json.RawMessage
	if err := dec.Decode(&top); err != nil || top == nil {
		return nil, approvalInputError("invalid payload: payload must be a single JSON object")
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, approvalInputError("invalid payload: payload must be a single JSON object")
	}
	return top, nil
}

func approvalParseFields(top map[string]json.RawMessage, stored bool) (ApprovalEvent, error) {
	var ev ApprovalEvent
	if stored {
		if err := approvalParseStoredFields(top, &ev); err != nil {
			return ApprovalEvent{}, err
		}
	}
	if err := approvalParseEnumFields(top, &ev); err != nil {
		return ApprovalEvent{}, err
	}
	if err := approvalParseComplexFields(top, &ev, stored); err != nil {
		return ApprovalEvent{}, err
	}
	return ev, nil
}

// approvalParseStoredFields validates the Paddock-assigned stored fields:
// schema_version (integer in 1..ApprovalSchemaVersion), event_id (the
// apv-<unixnano>-<16hex> shape), and ts (RFC3339Nano with a UTC Z suffix).
func approvalParseStoredFields(top map[string]json.RawMessage, ev *ApprovalEvent) error {
	raw, ok := top["schema_version"]
	if !ok {
		return approvalInputError(`invalid payload: missing required field "schema_version"`)
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return approvalInputError(`invalid payload: field "schema_version" must be an integer`)
	}
	if n < 1 || n > ApprovalSchemaVersion {
		return approvalInputError("invalid payload: unsupported schema_version")
	}
	ev.SchemaVersion = n

	raw, ok = top["event_id"]
	if !ok {
		return approvalInputError(`invalid payload: missing required field "event_id"`)
	}
	var id string
	if err := json.Unmarshal(raw, &id); err != nil || !approvalEventIDRe.MatchString(id) {
		return approvalInputError(`invalid payload: field "event_id" must match ^apv-[0-9]{1,19}-[0-9a-f]{16}$`)
	}
	ev.EventID = id

	raw, ok = top["ts"]
	if !ok {
		return approvalInputError(`invalid payload: missing required field "ts"`)
	}
	var ts string
	if err := json.Unmarshal(raw, &ts); err != nil || !strings.HasSuffix(ts, "Z") {
		return approvalInputError(`invalid payload: field "ts" must be an RFC3339 timestamp in UTC`)
	}
	parsed, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil || parsed.Format(time.RFC3339Nano) != ts {
		return approvalInputError(`invalid payload: field "ts" must be an RFC3339 timestamp in UTC`)
	}
	ev.Timestamp = ts
	return nil
}

// approvalParseEnumFields validates the required scalar enum fields in
// schema order and reports the first missing or invalid one.
func approvalParseEnumFields(top map[string]json.RawMessage, ev *ApprovalEvent) error {
	for _, f := range []struct {
		key    string
		values approvalEnum
		dst    *string
	}{
		{"kind", approvalKindValues, &ev.Kind},
		{"harness", approvalHarnessValues, &ev.Harness},
		{"request_kind", approvalRequestKindValues, &ev.RequestKind},
		{"operation", approvalOperationValues, &ev.Operation},
		{"recommendation", approvalRecommendationValues, &ev.Recommendation},
		{"choice", approvalChoiceValues, &ev.Choice},
		{"choice_source", approvalChoiceSourceValues, &ev.ChoiceSource},
	} {
		raw, ok := top[f.key]
		if !ok {
			return approvalInputErrorf("invalid payload: missing required field %q", f.key)
		}
		v, err := approvalEnumRaw(raw, f.key, f.values)
		if err != nil {
			return err
		}
		*f.dst = v
	}
	return nil
}

// approvalParseComplexFields validates the structured fields: offered,
// effective_scope, and the optional subject and repository.
func approvalParseComplexFields(top map[string]json.RawMessage, ev *ApprovalEvent, stored bool) error {
	offeredRaw, err := approvalRequiredRaw(top, "offered")
	if err != nil {
		return err
	}
	offered, err := approvalParseOffered(offeredRaw, stored)
	if err != nil {
		return err
	}
	ev.Offered = offered

	scopeRaw, err := approvalRequiredRaw(top, "effective_scope")
	if err != nil {
		return err
	}
	scope, err := approvalParseScope(scopeRaw)
	if err != nil {
		return err
	}
	ev.EffectiveScope = scope

	return approvalParseOptionalFields(top, ev, stored)
}

func approvalParseOptionalFields(top map[string]json.RawMessage, ev *ApprovalEvent, stored bool) error {
	if raw, ok := top["subject"]; ok {
		sub, err := approvalParseSubject(raw)
		if err != nil {
			return err
		}
		ev.Subject = sub
	}
	if !stored {
		return nil
	}
	raw, ok := top["repository"]
	if !ok {
		return nil
	}
	var repo string
	if err := json.Unmarshal(raw, &repo); err != nil || !approvalStoredRepoRe.MatchString(repo) {
		return approvalInputError(`invalid payload: field "repository" must match ^rc1-[0-9a-f]{32}$`)
	}
	ev.Repository = repo
	return nil
}

func approvalRequiredRaw(top map[string]json.RawMessage, key string) (json.RawMessage, error) {
	raw, ok := top[key]
	if !ok {
		return nil, approvalInputErrorf("invalid payload: missing required field %q", key)
	}
	return raw, nil
}

// approvalEnumRaw decodes raw as a JSON string that is an exact member of
// values. Non-strings, null, and non-members all produce the same fixed
// diagnostic, so rejected values are never echoed.
func approvalEnumRaw(raw json.RawMessage, path string, values approvalEnum) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil || !values.contains(s) {
		return "", approvalInputErrorf("invalid payload: field %q must be one of: %s", path, values)
	}
	return s, nil
}

// approvalParseOffered decodes the required "offered" field. JSON null maps
// to a nil slice (unseen/partial), [] to a non-nil empty slice (confirmed
// none), and a nonempty array to the option list. Payload mode sorts the
// result into canonical (choice, match) order; stored mode rejects a
// non-canonical stored order so hand-edited or drifted files fail visibly.
func approvalParseOffered(raw json.RawMessage, stored bool) ([]ApprovalOption, error) {
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, approvalInputError(`invalid payload: field "offered" must be null or an array of option objects`)
	}
	var elems []json.RawMessage
	if err := json.Unmarshal(raw, &elems); err != nil {
		return nil, approvalInputError(`invalid payload: field "offered" must be null or an array of option objects`)
	}
	opts, err := approvalParseOptions(elems)
	if err != nil {
		return nil, err
	}
	if stored {
		if !approvalOptionsCanonical(opts) {
			return nil, approvalInputError(`invalid payload: field "offered" must be in canonical order`)
		}
		return opts, nil
	}
	sort.SliceStable(opts, func(i, j int) bool { return approvalOptionLess(opts[i], opts[j]) })
	return opts, nil
}

// approvalParseOptions validates each option element and rejects duplicate
// (choice, match) pairs.
func approvalParseOptions(elems []json.RawMessage) ([]ApprovalOption, error) {
	opts := make([]ApprovalOption, 0, len(elems))
	for i, elem := range elems {
		opt, err := approvalParseOption(elem, i)
		if err != nil {
			return nil, err
		}
		for _, prev := range opts {
			if opt == prev {
				return nil, approvalInputErrorf("invalid payload: offered[%d] duplicates an earlier option", i)
			}
		}
		opts = append(opts, opt)
	}
	return opts, nil
}

// approvalParseOption validates one offered element: an object with only
// "choice" and "match" keys. match is required for session/persistent and
// must be absent for once/deny. The option choice enum deliberately
// excludes "unknown": an unmappable option makes the list not fully
// observed, which is recorded as offered: null instead.
func approvalParseOption(elem json.RawMessage, i int) (ApprovalOption, error) {
	path := fmt.Sprintf("offered[%d]", i)
	var m map[string]json.RawMessage
	if err := json.Unmarshal(elem, &m); err != nil || m == nil {
		return ApprovalOption{}, approvalInputErrorf("invalid payload: field %q must be an object", path)
	}
	for k := range m {
		if k != "choice" && k != "match" {
			return ApprovalOption{}, approvalInputErrorf("invalid payload: unsupported field in %s; allowed fields: choice, match", path)
		}
	}
	raw, ok := m["choice"]
	if !ok {
		return ApprovalOption{}, approvalInputErrorf("invalid payload: missing required field %q", path+".choice")
	}
	choice, err := approvalEnumRaw(raw, path+".choice", approvalOptionChoiceValues)
	if err != nil {
		return ApprovalOption{}, err
	}
	matchRaw, hasMatch := m["match"]
	if choice == "once" || choice == "deny" {
		if hasMatch {
			return ApprovalOption{}, approvalInputErrorf("invalid payload: field %q must be omitted when choice is once or deny", path+".match")
		}
		return ApprovalOption{Choice: choice}, nil
	}
	if !hasMatch {
		return ApprovalOption{}, approvalInputErrorf("invalid payload: field %q is required when choice is session or persistent", path+".match")
	}
	match, err := approvalEnumRaw(matchRaw, path+".match", approvalMatchValues)
	if err != nil {
		return ApprovalOption{}, err
	}
	return ApprovalOption{Choice: choice, Match: match}, nil
}

// approvalParseScope validates effective_scope: an object with exactly the
// required duration, match, and target keys, each a closed enum.
func approvalParseScope(raw json.RawMessage) (ApprovalScope, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return ApprovalScope{}, approvalInputError(`invalid payload: field "effective_scope" must be an object`)
	}
	for k := range m {
		if k != "duration" && k != "match" && k != "target" {
			return ApprovalScope{}, approvalInputError(`invalid payload: unsupported field in effective_scope; allowed fields: duration, match, target`)
		}
	}
	var scope ApprovalScope
	for _, f := range []struct {
		key    string
		path   string
		values approvalEnum
		dst    *string
	}{
		{"duration", "effective_scope.duration", approvalDurationValues, &scope.Duration},
		{"match", "effective_scope.match", approvalMatchValues, &scope.Match},
		{"target", "effective_scope.target", approvalScopeTargetValues, &scope.Target},
	} {
		raw, ok := m[f.key]
		if !ok {
			return ApprovalScope{}, approvalInputErrorf("invalid payload: missing required field %q", f.path)
		}
		v, err := approvalEnumRaw(raw, f.path, f.values)
		if err != nil {
			return ApprovalScope{}, err
		}
		*f.dst = v
	}
	return scope, nil
}

// approvalParseSubject validates the optional explicit subject: an object
// with at least one of run_id or role and no other key. Values are checked
// with paddockIdentRe.MatchString rather than ValidateIdentifier, whose
// error message would echo the rejected input.
func approvalParseSubject(raw json.RawMessage) (*ApprovalSubject, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, approvalInputError(`invalid payload: field "subject" must be an object`)
	}
	for k := range m {
		if k != "run_id" && k != "role" {
			return nil, approvalInputError(`invalid payload: unsupported field in subject; allowed fields: run_id, role`)
		}
	}
	var sub ApprovalSubject
	found := false
	for _, f := range []struct {
		key  string
		path string
		dst  *string
	}{
		{"run_id", "subject.run_id", &sub.RunID},
		{"role", "subject.role", &sub.Role},
	} {
		raw, ok := m[f.key]
		if !ok {
			continue
		}
		found = true
		var s string
		if err := json.Unmarshal(raw, &s); err != nil || !paddockIdentRe.MatchString(s) {
			return nil, approvalInputErrorf("invalid payload: field %q must match %s", f.path, paddockIdentPattern)
		}
		*f.dst = s
	}
	if !found {
		return nil, approvalInputError(`invalid payload: field "subject" must contain run_id and/or role`)
	}
	return &sub, nil
}

// approvalCheckChoiceConsistency enforces the cross-field rules: a known
// choice must appear in a nonempty offered list, choice "unknown" requires
// choice_source "unknown", and a known choice requires an observed or
// human-reported source.
func approvalCheckChoiceConsistency(ev ApprovalEvent) error {
	if len(ev.Offered) > 0 && ev.Choice != "unknown" {
		found := false
		for _, o := range ev.Offered {
			if o.Choice == ev.Choice {
				found = true
				break
			}
		}
		if !found {
			return approvalInputError(`invalid payload: field "choice" must match an offered option when offered is nonempty`)
		}
	}
	if ev.Choice == "unknown" {
		if ev.ChoiceSource != "unknown" {
			return approvalInputError(`invalid payload: field "choice_source" must be unknown when choice is unknown`)
		}
		return nil
	}
	if ev.ChoiceSource != "observed" && ev.ChoiceSource != "human_report" {
		return approvalInputError(`invalid payload: field "choice_source" must be observed or human_report when choice is known`)
	}
	return nil
}

// approvalOptionLess orders options canonically: choice rank
// (once < session < persistent < deny), then match rank
// (absent < exact < prefix < pattern < any < unknown).
func approvalOptionLess(a, b ApprovalOption) bool {
	ra, rb := approvalChoiceRank(a.Choice), approvalChoiceRank(b.Choice)
	if ra != rb {
		return ra < rb
	}
	return approvalMatchRank(a.Match) < approvalMatchRank(b.Match)
}

func approvalChoiceRank(choice string) int {
	return slices.Index(approvalOptionChoiceValues, choice)
}

func approvalMatchRank(match string) int {
	return slices.Index(approvalMatchValues, match)
}

// approvalOptionsCanonical reports whether opts is already in canonical
// (choice, match) order. Duplicate pairs are rejected earlier, so adjacent
// strict increase is equivalent to sortedness.
func approvalOptionsCanonical(opts []ApprovalOption) bool {
	for i := 1; i < len(opts); i++ {
		if !approvalOptionLess(opts[i-1], opts[i]) {
			return false
		}
	}
	return true
}
