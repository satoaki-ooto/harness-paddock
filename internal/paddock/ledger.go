package paddock

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// LedgerSchemaVersion is the schema version written to every event and the
// maximum version LoadRunEvents accepts. New event kinds extend Event
// additively without bumping it.
const LedgerSchemaVersion = 1

// ledgerRepoKeyPattern matches the canonical <repo-key> produced by
// ResolveRepoKey/FormatRepoKey: <sanitized-name>-<sha256[:12]>.
var ledgerRepoKeyRe = regexp.MustCompile(`^[a-z0-9_-][a-z0-9._-]{0,63}-[0-9a-f]{12}$`)

// Event is one immutable ledger record. Kind selects which field group is
// populated: "verdict" facts or "memory" notes.
type Event struct {
	SchemaVersion int    `json:"schema_version"`
	EventID       string `json:"event_id"`
	Kind          string `json:"kind"` // "verdict" | "memory"
	Timestamp     string `json:"ts"`   // RFC3339Nano UTC
	RunID         string `json:"run_id"`
	WorkItemID    string `json:"wi_id,omitempty"`
	AttemptID     string `json:"attempt_id,omitempty"`
	Workflow      string `json:"workflow,omitempty"`
	Slot          string `json:"slot,omitempty"`
	ActorRole     string `json:"actor_role,omitempty"`
	OriginMode    string `json:"origin_mode,omitempty"`
	PaneID        string `json:"pane_id,omitempty"`

	// Fact verdict fields (Kind == "verdict")
	Provenance string `json:"provenance,omitempty"` // "verified" | "asserted"
	Verdict    string `json:"verdict,omitempty"`    // "pass" | "fail"
	CommitSHA  string `json:"commit_sha,omitempty"` // 40-hex (SHA-1) or 64-hex (SHA-256) lowercase
	Target     string `json:"target,omitempty"`     // "wi" | "spec" | "final"
	Summary    string `json:"summary,omitempty"`

	// Derived memory fields (Kind == "memory")
	MemoryType string   `json:"memory_type,omitempty"` // "decision" | "nit" | "handoff"
	Body       string   `json:"body,omitempty"`
	Refs       []string `json:"refs,omitempty"`
}

// DefaultLedgerRoot returns the ledger root directory:
// PADDOCK_LEDGER_DIR > $XDG_STATE_HOME/paddock/ledger >
// ~/.local/state/paddock/ledger. An explicit --ledger-dir flag overrides
// this at the CLI layer by passing ledgerRoot directly.
func DefaultLedgerRoot() string {
	if dir := os.Getenv("PADDOCK_LEDGER_DIR"); dir != "" {
		return dir
	}
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "paddock", "ledger")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "state", "paddock", "ledger")
}

// RunEventsDir validates the ledger coordinates and returns the directory
// holding one JSON file per event for the run:
// <ledgerRoot>/<repoKey>/runs/<runID>/events. It performs no I/O.
func RunEventsDir(ledgerRoot, repoKey, runID string) (string, error) {
	if ledgerRoot == "" {
		return "", errors.New("ledger root is empty")
	}
	if !ledgerRepoKeyRe.MatchString(repoKey) {
		return "", fmt.Errorf("invalid repo key %q", repoKey)
	}
	if err := ValidateIdentifier(runID); err != nil {
		return "", fmt.Errorf("run_id: %w", err)
	}
	return filepath.Join(ledgerRoot, repoKey, "runs", runID, "events"), nil
}

// WriteEvent assigns ev's schema_version, event_id, and timestamp from a
// single UTC instant, persists it as one immutable JSON file via
// writeFileAtomic, and returns the recorded event and its file path.
func WriteEvent(ledgerRoot, repoKey string, ev Event) (Event, string, error) {
	eventsDir, err := RunEventsDir(ledgerRoot, repoKey, ev.RunID)
	if err != nil {
		return Event{}, "", err
	}
	if ev.WorkItemID != "" {
		if err := ValidateIdentifier(ev.WorkItemID); err != nil {
			return Event{}, "", fmt.Errorf("wi_id: %w", err)
		}
	}
	if err := ValidateIdentifier(ev.Kind); err != nil {
		return Event{}, "", fmt.Errorf("kind: %w", err)
	}

	now := time.Now().UTC()
	var randBytes [4]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		return Event{}, "", fmt.Errorf("generate event id: %w", err)
	}
	randHex := hex.EncodeToString(randBytes[:])
	nanos := now.UnixNano()
	ev.SchemaVersion = LedgerSchemaVersion
	ev.EventID = fmt.Sprintf("evt-%d-%s", nanos, randHex)
	ev.Timestamp = now.Format(time.RFC3339Nano)

	data, err := json.MarshalIndent(ev, "", "  ")
	if err != nil {
		return Event{}, "", fmt.Errorf("marshal event: %w", err)
	}
	data = append(data, '\n')

	filename := fmt.Sprintf("%d-%s-%s.json", nanos, randHex, ev.Kind)
	path := filepath.Join(eventsDir, filename)
	if err := os.MkdirAll(eventsDir, 0o700); err != nil {
		return Event{}, "", fmt.Errorf("create events dir %s: %w", eventsDir, err)
	}
	if err := writeFileAtomic(eventsDir, path, data); err != nil {
		return Event{}, "", err
	}
	return ev, path, nil
}

// LoadRunEvents reads every event file for the run in deterministic order
// ((parsed UTC ts ascending, lexical event_id ascending)). It is strictly
// read-only: a missing events directory yields an empty slice, while
// subdirectories, dotfiles, .tmp files, and non-.json files are skipped.
// Any .json file that is unreadable, unparseable, or violates the event
// invariants fails the whole read.
func LoadRunEvents(ledgerRoot, repoKey, runID string) ([]Event, error) {
	eventsDir, err := RunEventsDir(ledgerRoot, repoKey, runID)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(eventsDir)
	if errors.Is(err, os.ErrNotExist) {
		return []Event{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read events dir %s: %w", eventsDir, err)
	}

	type timedEvent struct {
		event Event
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
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read event file %s: %w", path, err)
		}
		var ev Event
		if err := json.Unmarshal(data, &ev); err != nil {
			return nil, fmt.Errorf("parse event file %s: %w", path, err)
		}
		if err := validateLedgerEvent(ev, runID); err != nil {
			return nil, fmt.Errorf("event file %s: %w", path, err)
		}
		ts, err := time.Parse(time.RFC3339Nano, ev.Timestamp)
		if err != nil {
			return nil, fmt.Errorf("event file %s: invalid ts %q: %w", path, ev.Timestamp, err)
		}
		timed = append(timed, timedEvent{event: ev, ts: ts.UTC()})
	}

	sort.Slice(timed, func(i, j int) bool {
		if !timed[i].ts.Equal(timed[j].ts) {
			return timed[i].ts.Before(timed[j].ts)
		}
		return timed[i].event.EventID < timed[j].event.EventID
	})
	events := make([]Event, len(timed))
	for i, te := range timed {
		events[i] = te.event
	}
	return events, nil
}

// LoadAllRunEvents reads every event across all runs of the repo in
// deterministic order ((parsed UTC ts ascending, lexical event_id ascending)).
// It is strictly read-only: a missing runs directory yields an empty slice,
// while dotfiles, non-directories, and run directories whose name fails
// ValidateIdentifier are skipped. Any corrupt .json or I/O error inside a
// valid run directory fails the whole read.
func LoadAllRunEvents(ledgerRoot, repoKey string) ([]Event, error) {
	if ledgerRoot == "" {
		return nil, errors.New("ledger root is empty")
	}
	if !ledgerRepoKeyRe.MatchString(repoKey) {
		return nil, fmt.Errorf("invalid repo key %q", repoKey)
	}
	runsDir := filepath.Join(ledgerRoot, repoKey, "runs")
	entries, err := os.ReadDir(runsDir)
	if errors.Is(err, os.ErrNotExist) {
		return []Event{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read runs dir %s: %w", runsDir, err)
	}

	merged := []Event{}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		if err := ValidateIdentifier(name); err != nil {
			continue
		}
		events, err := LoadRunEvents(ledgerRoot, repoKey, name)
		if err != nil {
			return nil, err
		}
		merged = append(merged, events...)
	}
	return ledgerSortEvents(merged)
}

// ledgerSortEvents orders events by (parsed UTC ts ascending, lexical
// event_id ascending), the same ordering LoadRunEvents applies within one
// run. Timestamps were already validated by LoadRunEvents; a parse failure
// here is still surfaced rather than silently misordering.
func ledgerSortEvents(events []Event) ([]Event, error) {
	type timedEvent struct {
		event Event
		ts    time.Time
	}
	timed := make([]timedEvent, 0, len(events))
	for _, ev := range events {
		ts, err := time.Parse(time.RFC3339Nano, ev.Timestamp)
		if err != nil {
			return nil, fmt.Errorf("event %s: invalid ts %q: %w", ev.EventID, ev.Timestamp, err)
		}
		timed = append(timed, timedEvent{event: ev, ts: ts.UTC()})
	}
	sort.Slice(timed, func(i, j int) bool {
		if !timed[i].ts.Equal(timed[j].ts) {
			return timed[i].ts.Before(timed[j].ts)
		}
		return timed[i].event.EventID < timed[j].event.EventID
	})
	for i, te := range timed {
		events[i] = te.event
	}
	return events, nil
}

// validateLedgerEvent checks the invariants every persisted event must
// satisfy: matching run_id, an accepted schema_version, and non-empty
// event_id, kind, ts, and run_id.
func validateLedgerEvent(ev Event, runID string) error {
	if ev.RunID != runID {
		return fmt.Errorf("run_id %q does not match %q", ev.RunID, runID)
	}
	if ev.SchemaVersion < 1 || ev.SchemaVersion > LedgerSchemaVersion {
		return fmt.Errorf("unsupported schema_version %d", ev.SchemaVersion)
	}
	for _, f := range []struct {
		name string
		val  string
	}{
		{"event_id", ev.EventID},
		{"kind", ev.Kind},
		{"ts", ev.Timestamp},
		{"run_id", ev.RunID},
	} {
		if f.val == "" {
			return fmt.Errorf("missing required field %s", f.name)
		}
	}
	return nil
}
