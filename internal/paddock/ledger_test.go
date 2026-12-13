package paddock

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

const ledgerTestRepoKey = "test-repo-0123456789ab"

func ledgerTestEvent(runID, kind string) Event {
	return Event{
		RunID:      runID,
		Kind:       kind,
		WorkItemID: "wi-1",
		ActorRole:  "reviewer",
		OriginMode: "fleet",
		Provenance: "verified",
		Verdict:    "pass",
		CommitSHA:  strings.Repeat("a", 40),
		Target:     "wi",
		Summary:    "looks good",
	}
}

func ledgerEventsDir(t *testing.T, ledgerRoot, repoKey, runID string) string {
	t.Helper()
	dir, err := RunEventsDir(ledgerRoot, repoKey, runID)
	if err != nil {
		t.Fatalf("RunEventsDir(%q, %q, %q) failed: %v", ledgerRoot, repoKey, runID, err)
	}
	return dir
}

func ledgerMustWrite(t *testing.T, ledgerRoot, repoKey string, ev Event) (Event, string) {
	t.Helper()
	got, path, err := WriteEvent(ledgerRoot, repoKey, ev)
	if err != nil {
		t.Fatalf("WriteEvent failed: %v", err)
	}
	return got, path
}

func ledgerWriteRawFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func ledgerAssertRootEmpty(t *testing.T, ledgerRoot string) {
	t.Helper()
	entries, err := os.ReadDir(ledgerRoot)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", ledgerRoot, err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no files under %q after rejected write, found %d", ledgerRoot, len(entries))
	}
}

func TestLedgerDefaultRootPrecedence(t *testing.T) {
	t.Run("PADDOCK_LEDGER_DIR wins", func(t *testing.T) {
		t.Setenv("PADDOCK_LEDGER_DIR", "/custom/ledger")
		t.Setenv("XDG_STATE_HOME", "/xdg")
		t.Setenv("HOME", "/home/test")
		if got := DefaultLedgerRoot(); got != "/custom/ledger" {
			t.Fatalf("DefaultLedgerRoot() = %q, want %q", got, "/custom/ledger")
		}
	})

	t.Run("XDG_STATE_HOME", func(t *testing.T) {
		t.Setenv("PADDOCK_LEDGER_DIR", "")
		t.Setenv("XDG_STATE_HOME", "/xdg")
		t.Setenv("HOME", "/home/test")
		want := filepath.Join("/xdg", "paddock", "ledger")
		if got := DefaultLedgerRoot(); got != want {
			t.Fatalf("DefaultLedgerRoot() = %q, want %q", got, want)
		}
	})

	t.Run("home fallback", func(t *testing.T) {
		t.Setenv("PADDOCK_LEDGER_DIR", "")
		t.Setenv("XDG_STATE_HOME", "")
		home := t.TempDir()
		t.Setenv("HOME", home)
		want := filepath.Join(home, ".local", "state", "paddock", "ledger")
		if got := DefaultLedgerRoot(); got != want {
			t.Fatalf("DefaultLedgerRoot() = %q, want %q", got, want)
		}
	})

	t.Run("no home", func(t *testing.T) {
		t.Setenv("PADDOCK_LEDGER_DIR", "")
		t.Setenv("XDG_STATE_HOME", "")
		t.Setenv("HOME", "")
		if got := DefaultLedgerRoot(); got != "" {
			t.Fatalf("DefaultLedgerRoot() = %q, want empty", got)
		}
	})
}

func TestLedgerRunEventsDir(t *testing.T) {
	got, err := RunEventsDir("/ledger", ledgerTestRepoKey, "run-1")
	if err != nil {
		t.Fatalf("RunEventsDir failed: %v", err)
	}
	want := filepath.Join("/ledger", ledgerTestRepoKey, "runs", "run-1", "events")
	if got != want {
		t.Fatalf("RunEventsDir = %q, want %q", got, want)
	}

	valid := []string{
		"a-0123456789ab",
		"my.repo_name-0123456789ab",
		strings.Repeat("a", 64) + "-0123456789ab",
	}
	for _, key := range valid {
		if _, err := RunEventsDir("/ledger", key, "run-1"); err != nil {
			t.Errorf("RunEventsDir repo key %q: %v", key, err)
		}
	}
}

func TestLedgerRunEventsDirRejectsInvalid(t *testing.T) {
	tests := []struct {
		name    string
		root    string
		repoKey string
		runID   string
	}{
		{"empty ledger root", "", ledgerTestRepoKey, "run-1"},
		{"uppercase repo key", "/ledger", "Test-Repo-0123456789ab", "run-1"},
		{"repo key missing hash", "/ledger", "test-repo", "run-1"},
		{"repo key leading dot", "/ledger", ".test-repo-0123456789ab", "run-1"},
		{"repo key short hash", "/ledger", "test-repo-0123456789a", "run-1"},
		{"repo key uppercase hash", "/ledger", "test-repo-0123456789AB", "run-1"},
		{"repo key long name", "/ledger", strings.Repeat("a", 65) + "-0123456789ab", "run-1"},
		{"run traversal", "/ledger", ledgerTestRepoKey, "../escape"},
		{"run uppercase", "/ledger", ledgerTestRepoKey, "Run-1"},
		{"run empty", "/ledger", ledgerTestRepoKey, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := RunEventsDir(tt.root, tt.repoKey, tt.runID); err == nil {
				t.Fatalf("RunEventsDir(%q, %q, %q) = nil error, want rejection", tt.root, tt.repoKey, tt.runID)
			}
		})
	}
}

func TestLedgerWriteEventFields(t *testing.T) {
	root := t.TempDir()
	in := ledgerTestEvent("run-1", "verdict")
	got, path := ledgerMustWrite(t, root, ledgerTestRepoKey, in)

	if got.SchemaVersion != LedgerSchemaVersion {
		t.Fatalf("SchemaVersion = %d, want %d", got.SchemaVersion, LedgerSchemaVersion)
	}
	for _, f := range []struct {
		name string
		want string
		got  string
	}{
		{"RunID", "run-1", got.RunID},
		{"Kind", "verdict", got.Kind},
		{"WorkItemID", "wi-1", got.WorkItemID},
		{"ActorRole", "reviewer", got.ActorRole},
		{"OriginMode", "fleet", got.OriginMode},
		{"Provenance", "verified", got.Provenance},
		{"Verdict", "pass", got.Verdict},
		{"CommitSHA", strings.Repeat("a", 40), got.CommitSHA},
		{"Target", "wi", got.Target},
		{"Summary", "looks good", got.Summary},
	} {
		if f.got != f.want {
			t.Fatalf("%s = %q, want %q", f.name, f.got, f.want)
		}
	}

	eventIDRe := regexp.MustCompile(`^evt-[0-9]+-[0-9a-f]{8}$`)
	if !eventIDRe.MatchString(got.EventID) {
		t.Fatalf("EventID %q does not match evt-<unix-ns>-<rand-hex>", got.EventID)
	}
	if !strings.HasSuffix(got.Timestamp, "Z") {
		t.Fatalf("Timestamp %q is not UTC RFC3339Nano", got.Timestamp)
	}
	ts, err := time.Parse(time.RFC3339Nano, got.Timestamp)
	if err != nil {
		t.Fatalf("Timestamp %q does not parse: %v", got.Timestamp, err)
	}
	if time.Since(ts) > time.Minute {
		t.Fatalf("Timestamp %q is not recent", got.Timestamp)
	}

	wantDir := ledgerEventsDir(t, root, ledgerTestRepoKey, "run-1")
	if filepath.Dir(path) != wantDir {
		t.Fatalf("WriteEvent path %q is not inside %q", path, wantDir)
	}
	base := filepath.Base(path)
	fileRe := regexp.MustCompile(`^[0-9]+-[0-9a-f]{8}-verdict\.json$`)
	if !fileRe.MatchString(base) {
		t.Fatalf("filename %q does not match <unix-ns>-<rand-hex>-<kind>.json", base)
	}
	// The filename's <unix-ns>-<rand-hex> shares the event's single instant.
	if !strings.HasPrefix("evt-"+strings.TrimSuffix(base, ".json"), got.EventID+"-") {
		t.Fatalf("filename %q does not share event_id %q instant/rand", base, got.EventID)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q): %v", path, err)
	}
	var disk Event
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatalf("event file does not unmarshal: %v", err)
	}
	if disk != got {
		t.Fatalf("on-disk event = %+v, want %+v", disk, got)
	}

	events, err := LoadRunEvents(root, ledgerTestRepoKey, "run-1")
	if err != nil {
		t.Fatalf("LoadRunEvents failed: %v", err)
	}
	if len(events) != 1 || events[0] != got {
		t.Fatalf("LoadRunEvents = %+v, want single event %+v", events, got)
	}
}

func TestLedgerWriteEventOmitsEmptyFields(t *testing.T) {
	root := t.TempDir()
	_, path := ledgerMustWrite(t, root, ledgerTestRepoKey, Event{RunID: "run-1", Kind: "note"})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(data)
	for _, key := range []string{`"wi_id"`, `"attempt_id"`, `"workflow"`, `"slot"`,
		`"actor_role"`, `"origin_mode"`, `"pane_id"`, `"provenance"`, `"verdict"`,
		`"commit_sha"`, `"target"`, `"summary"`} {
		if strings.Contains(raw, key) {
			t.Fatalf("empty field %s must be omitted, got:\n%s", key, raw)
		}
	}
	if !strings.Contains(raw, `"schema_version": 1`) {
		t.Fatalf("event missing schema_version:\n%s", raw)
	}
}

func TestLedgerWriteEventRejectsInvalid(t *testing.T) {
	badWIEv := ledgerTestEvent("run-1", "verdict")
	badWIEv.WorkItemID = "wi 1"
	badKindEv := ledgerTestEvent("run-1", "bad/kind")
	tests := []struct {
		name      string
		emptyRoot bool
		repoKey   string
		ev        Event
	}{
		{"empty ledger root", true, ledgerTestRepoKey, ledgerTestEvent("run-1", "verdict")},
		{"bad repo key", false, "BAD-KEY", ledgerTestEvent("run-1", "verdict")},
		{"run traversal", false, ledgerTestRepoKey, ledgerTestEvent("../escape", "verdict")},
		{"run empty", false, ledgerTestRepoKey, ledgerTestEvent("", "verdict")},
		{"wi invalid", false, ledgerTestRepoKey, badWIEv},
		{"kind empty", false, ledgerTestRepoKey, ledgerTestEvent("run-1", "")},
		{"kind invalid", false, ledgerTestRepoKey, badKindEv},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ledgerRoot := t.TempDir()
			if tt.emptyRoot {
				ledgerRoot = ""
			}
			if _, _, err := WriteEvent(ledgerRoot, tt.repoKey, tt.ev); err == nil {
				t.Fatalf("WriteEvent(%q, %q, %+v) = nil error, want rejection", ledgerRoot, tt.repoKey, tt.ev)
			}
			if !tt.emptyRoot {
				ledgerAssertRootEmpty(t, ledgerRoot)
			}
		})
	}
}

func TestLedgerLoadRunEventsMissingDir(t *testing.T) {
	events, err := LoadRunEvents(t.TempDir(), ledgerTestRepoKey, "run-1")
	if err != nil {
		t.Fatalf("LoadRunEvents on missing dir failed: %v", err)
	}
	if events == nil || len(events) != 0 {
		t.Fatalf("LoadRunEvents on missing dir = %#v, want non-nil empty slice", events)
	}
}

func TestLedgerLoadRunEventsSkipsNonEvents(t *testing.T) {
	root := t.TempDir()
	want, _ := ledgerMustWrite(t, root, ledgerTestRepoKey, ledgerTestEvent("run-1", "verdict"))
	dir := ledgerEventsDir(t, root, ledgerTestRepoKey, "run-1")

	ledgerWriteRawFile(t, dir, ".DS_Store", "junk")
	ledgerWriteRawFile(t, dir, ".hidden.json", "not json")
	ledgerWriteRawFile(t, dir, ".state-123.tmp", "{}")
	ledgerWriteRawFile(t, dir, "partial.tmp", "{}")
	ledgerWriteRawFile(t, dir, "notes.txt", "{}")
	if err := os.MkdirAll(filepath.Join(dir, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	ledgerWriteRawFile(t, filepath.Join(dir, "nested"), "x.json", "not json")

	events, err := LoadRunEvents(root, ledgerTestRepoKey, "run-1")
	if err != nil {
		t.Fatalf("LoadRunEvents failed: %v", err)
	}
	if len(events) != 1 || events[0] != want {
		t.Fatalf("LoadRunEvents = %+v, want single event %+v", events, want)
	}
}

func TestLedgerLoadRunEventsRejectsBadFiles(t *testing.T) {
	valid := func(extra string) string {
		return fmt.Sprintf(`{"schema_version":1,"event_id":"evt-1-aaaaaaaa","kind":"verdict","ts":"2026-01-01T00:00:00Z","run_id":"run-1"%s}`, extra)
	}
	tests := []struct {
		name     string
		fileName string
		content  string
	}{
		{"corrupt json", "bad.json", `{"schema_version": 1,`},
		{"json array", "arr.json", `[1,2,3]`},
		{"run mismatch", "mismatch.json", strings.Replace(valid(""), `"run-1"`, `"run-2"`, 1)},
		{"schema zero", "schema0.json", strings.Replace(valid(""), `"schema_version":1`, `"schema_version":0`, 1)},
		{"schema future", "schema9.json", strings.Replace(valid(""), `"schema_version":1`, `"schema_version":9`, 1)},
		{"missing event_id", "noid.json", `{"schema_version":1,"kind":"verdict","ts":"2026-01-01T00:00:00Z","run_id":"run-1"}`},
		{"missing kind", "nokind.json", `{"schema_version":1,"event_id":"evt-1","ts":"2026-01-01T00:00:00Z","run_id":"run-1"}`},
		{"missing ts", "nots.json", `{"schema_version":1,"event_id":"evt-1","kind":"verdict","run_id":"run-1"}`},
		{"bad ts", "badts.json", strings.Replace(valid(""), `"ts":"2026-01-01T00:00:00Z"`, `"ts":"yesterday"`, 1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			dir := ledgerEventsDir(t, root, ledgerTestRepoKey, "run-1")
			ledgerWriteRawFile(t, dir, tt.fileName, tt.content)
			_, err := LoadRunEvents(root, ledgerTestRepoKey, "run-1")
			if err == nil {
				t.Fatalf("LoadRunEvents with %s = nil error, want rejection", tt.fileName)
			}
			if !strings.Contains(err.Error(), tt.fileName) {
				t.Fatalf("error %q does not mention file %q", err, tt.fileName)
			}
		})
	}
}

func TestLedgerLoadRunEventsDeterministicOrder(t *testing.T) {
	root := t.TempDir()
	dir := ledgerEventsDir(t, root, ledgerTestRepoKey, "run-1")
	write := func(name, eventID, ts string) {
		content := fmt.Sprintf(`{"schema_version":1,"event_id":%q,"kind":"verdict","ts":%q,"run_id":"run-1"}`, eventID, ts)
		ledgerWriteRawFile(t, dir, name, content)
	}
	// Written out of order; evt-d's +09:00 offset equals 00:00:01Z UTC,
	// producing a three-way timestamp tie broken by lexical event_id.
	write("c.json", "evt-c", "2026-01-01T00:00:02Z")
	write("a.json", "evt-b", "2026-01-01T00:00:01Z")
	write("b.json", "evt-a", "2026-01-01T00:00:01Z")
	write("d.json", "evt-d", "2026-01-01T09:00:01+09:00")

	events, err := LoadRunEvents(root, ledgerTestRepoKey, "run-1")
	if err != nil {
		t.Fatalf("LoadRunEvents failed: %v", err)
	}
	want := []string{"evt-a", "evt-b", "evt-d", "evt-c"}
	if len(events) != len(want) {
		t.Fatalf("LoadRunEvents returned %d events, want %d", len(events), len(want))
	}
	for i, id := range want {
		if events[i].EventID != id {
			t.Fatalf("events[%d].EventID = %q, want %q (full order: %v)", i, events[i].EventID, id, events)
		}
	}
}

func TestLedgerConcurrentWrites(t *testing.T) {
	root := t.TempDir()
	const writers = 8
	const perWriter = 25
	wantTotal := writers * perWriter

	errCh := make(chan error, wantTotal+1)
	stop := make(chan struct{})
	var readWG sync.WaitGroup
	readWG.Add(1)
	go func() {
		defer readWG.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := LoadRunEvents(root, ledgerTestRepoKey, "run-1"); err != nil {
				errCh <- fmt.Errorf("LoadRunEvents during concurrent writes: %w", err)
				return
			}
		}
	}()

	var wg sync.WaitGroup
	for g := 0; g < writers; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				ev := ledgerTestEvent("run-1", "verdict")
				ev.Summary = fmt.Sprintf("g%d-e%d", g, i)
				if _, _, err := WriteEvent(root, ledgerTestRepoKey, ev); err != nil {
					errCh <- fmt.Errorf("WriteEvent g%d e%d: %w", g, i, err)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(stop)
	readWG.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("%v", err)
	}
	if t.Failed() {
		return
	}

	events, err := LoadRunEvents(root, ledgerTestRepoKey, "run-1")
	if err != nil {
		t.Fatalf("LoadRunEvents failed: %v", err)
	}
	if len(events) != wantTotal {
		t.Fatalf("LoadRunEvents returned %d events, want %d", len(events), wantTotal)
	}
	seenIDs := make(map[string]bool, wantTotal)
	seenSummaries := make(map[string]bool, wantTotal)
	for _, ev := range events {
		if seenIDs[ev.EventID] {
			t.Fatalf("duplicate event_id %q", ev.EventID)
		}
		seenIDs[ev.EventID] = true
		if seenSummaries[ev.Summary] {
			t.Fatalf("duplicate summary %q (lost write?)", ev.Summary)
		}
		seenSummaries[ev.Summary] = true
		if ev.RunID != "run-1" || ev.Kind != "verdict" || ev.SchemaVersion != LedgerSchemaVersion {
			t.Fatalf("corrupted event: %+v", ev)
		}
	}

	dir := ledgerEventsDir(t, root, ledgerTestRepoKey, "run-1")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", dir, err)
	}
	jsonFiles := 0
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".json") {
			jsonFiles++
		}
	}
	if jsonFiles != wantTotal {
		t.Fatalf("events dir holds %d .json files, want %d", jsonFiles, wantTotal)
	}
}
