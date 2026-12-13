package paddock

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// memoryRepoKey resolves the repo key the same way AddMemory/ListMemory do.
func memoryRepoKey(t *testing.T, dir string) string {
	t.Helper()
	key, err := ResolveRepoKeyOrCWD(context.Background(), dir)
	if err != nil {
		t.Fatalf("ResolveRepoKeyOrCWD(%q): %v", dir, err)
	}
	return key
}

// memoryAssertNoMemoryEvents fails when the run ledger holds any event,
// proving a rejected AddMemory wrote nothing.
func memoryAssertNoMemoryEvents(t *testing.T, ledgerDir, repoKey, runID string) {
	t.Helper()
	events, err := LoadRunEvents(ledgerDir, repoKey, runID)
	if err != nil {
		t.Fatalf("LoadRunEvents after rejected add: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("rejected add still wrote %d events", len(events))
	}
}

// memoryVerifiedState returns a state.json body for pane w1:p1 anchored to
// term-live-1 with a full run identity.
func memoryVerifiedState() string {
	return verdictVerifiedState(
		`"role": "reviewer", "workflow": "issue-to-pr", "slot": "reviewer", `+
			`"run_id": "run-1", "wi_id": "wi-1", "attempt_id": "att-1", `+
			`"mode": "fleet", "terminal_id": "term-live-1"`)
}

func TestAddMemoryAsserted(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	ctx := context.Background()

	req := MemoryAddRequest{
		Type:       "nit",
		Body:       "extract shared helper",
		RunID:      "run-1",
		WorkItemID: "wi-1",
		Refs:       []string{"internal/paddock/state.go:42", "docs/design/2026-12-13-shared-ledger-and-join-gates.md"},
		Role:       "reviewer",
		Mode:       "swarm",
		LedgerDir:  ledgerDir,
		CWD:        repo,
	}
	ev, path, err := AddMemory(ctx, req, failFetch(t))
	if err != nil {
		t.Fatalf("AddMemory failed: %v", err)
	}

	if ev.Kind != "memory" || ev.MemoryType != "nit" || ev.Body != "extract shared helper" {
		t.Fatalf("event kind/type/body = %q/%q/%q", ev.Kind, ev.MemoryType, ev.Body)
	}
	if !slices.Equal(ev.Refs, req.Refs) {
		t.Fatalf("Refs = %v, want %v", ev.Refs, req.Refs)
	}
	for _, f := range []struct {
		name string
		got  string
		want string
	}{
		{"RunID", ev.RunID, "run-1"},
		{"WorkItemID", ev.WorkItemID, "wi-1"},
		{"ActorRole", ev.ActorRole, "reviewer"},
		{"OriginMode", ev.OriginMode, "swarm"},
		{"Provenance", ev.Provenance, ""},
		{"PaneID", ev.PaneID, ""},
		{"Workflow", ev.Workflow, ""},
		{"Slot", ev.Slot, ""},
		{"AttemptID", ev.AttemptID, ""},
	} {
		if f.got != f.want {
			t.Fatalf("%s = %q, want %q", f.name, f.got, f.want)
		}
	}
	if ev.SchemaVersion != LedgerSchemaVersion || ev.EventID == "" {
		t.Fatalf("event missing schema_version/event_id: %+v", ev)
	}
	if filepath.Dir(path) != ledgerEventsDir(t, ledgerDir, memoryRepoKey(t, repo), "run-1") {
		t.Fatalf("event path %q is not inside the run events dir", path)
	}

	events, err := ListMemory(ctx, MemoryListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: repo})
	if err != nil {
		t.Fatalf("ListMemory failed: %v", err)
	}
	if len(events) != 1 || !ledgerSameEvent(events[0], ev) {
		t.Fatalf("ListMemory = %+v, want single recorded event %+v", events, ev)
	}
}

func TestAddMemoryDefaults(t *testing.T) {
	t.Setenv("HERDR_ENV", "0")
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()

	// Optional --wi/--role/--mode/--ref omitted: origin_mode normalizes to
	// fleet, actor_role stays empty, refs stay omitted.
	ev, _, err := AddMemory(context.Background(), MemoryAddRequest{
		Type: "decision", Body: "keep schema_version 1",
		RunID: "run-1", LedgerDir: ledgerDir, CWD: repo,
	}, failFetch(t))
	if err != nil {
		t.Fatalf("AddMemory failed: %v", err)
	}
	if ev.OriginMode != "fleet" {
		t.Fatalf("OriginMode = %q, want fleet", ev.OriginMode)
	}
	if ev.ActorRole != "" || ev.WorkItemID != "" || len(ev.Refs) != 0 {
		t.Fatalf("optional fields must stay empty: %+v", ev)
	}
	if ev.Provenance != "" {
		t.Fatalf("Provenance = %q, want empty on memory events", ev.Provenance)
	}
}

func TestAddMemoryInputValidation(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()
	base := MemoryAddRequest{
		Type: "nit", Body: "note", RunID: "run-1",
		LedgerDir: t.TempDir(), CWD: repo,
	}

	tests := []struct {
		name string
		mut  func(*MemoryAddRequest)
	}{
		{"missing type", func(r *MemoryAddRequest) { r.Type = "" }},
		{"invalid type", func(r *MemoryAddRequest) { r.Type = "bug" }},
		{"empty body", func(r *MemoryAddRequest) { r.Body = "" }},
		{"whitespace body", func(r *MemoryAddRequest) { r.Body = "  \n\t " }},
		{"non-utf8 body", func(r *MemoryAddRequest) { r.Body = "bad\xffbody" }},
		{"invalid run", func(r *MemoryAddRequest) { r.RunID = "Bad Run" }},
		{"invalid wi", func(r *MemoryAddRequest) { r.WorkItemID = "wi 1" }},
		{"invalid mode", func(r *MemoryAddRequest) { r.Mode = "bogus" }},
		{"non-utf8 role", func(r *MemoryAddRequest) { r.Role = "bad\xffrole" }},
		{"empty ref", func(r *MemoryAddRequest) { r.Refs = []string{""} }},
		{"long ref", func(r *MemoryAddRequest) { r.Refs = []string{strings.Repeat("a", 257)} }},
		{"control-char ref", func(r *MemoryAddRequest) { r.Refs = []string{"bad\x01ref"} }},
		{"non-utf8 ref", func(r *MemoryAddRequest) { r.Refs = []string{"bad\xffref"} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := base
			req.LedgerDir = t.TempDir()
			tt.mut(&req)
			_, _, err := AddMemory(ctx, req, failFetch(t))
			if err == nil {
				t.Fatalf("AddMemory(%s) succeeded, want ErrInvalidInput", tt.name)
			}
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("AddMemory(%s) error %v is not ErrInvalidInput", tt.name, err)
			}
			memoryAssertNoMemoryEvents(t, req.LedgerDir, memoryRepoKey(t, repo), "run-1")
		})
	}

	t.Run("missing run outside herdr", func(t *testing.T) {
		req := base
		req.LedgerDir = t.TempDir()
		req.RunID = ""
		_, _, err := AddMemory(ctx, req, failFetch(t))
		if err == nil {
			t.Fatal("AddMemory without --run outside Herdr succeeded")
		}
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("error %v is not ErrInvalidInput", err)
		}
	})
}

func TestAddMemoryVerifiedDefaults(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	stateFile := writeContextState(t, memoryVerifiedState())

	ev, _, err := AddMemory(context.Background(), MemoryAddRequest{
		Type: "handoff", Body: "WI-2 ready for integration",
		StateFile: stateFile, PaneID: "w1:p1",
		LedgerDir: ledgerDir, CWD: repo,
	}, verdictOKFetch("w1:p1", "term-live-1"))
	if err != nil {
		t.Fatalf("AddMemory failed: %v", err)
	}
	for _, f := range []struct {
		name string
		got  string
		want string
	}{
		{"Kind", ev.Kind, "memory"},
		{"MemoryType", ev.MemoryType, "handoff"},
		{"Body", ev.Body, "WI-2 ready for integration"},
		{"RunID", ev.RunID, "run-1"},
		{"WorkItemID", ev.WorkItemID, "wi-1"},
		{"AttemptID", ev.AttemptID, "att-1"},
		{"Workflow", ev.Workflow, "issue-to-pr"},
		{"Slot", ev.Slot, "reviewer"},
		{"ActorRole", ev.ActorRole, "reviewer"},
		{"OriginMode", ev.OriginMode, "fleet"},
		{"PaneID", ev.PaneID, "w1:p1"},
		{"Provenance", ev.Provenance, ""},
	} {
		if f.got != f.want {
			t.Fatalf("%s = %q, want %q", f.name, f.got, f.want)
		}
	}
}

func TestAddMemoryRoleOverrideClearsSlot(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	stateFile := writeContextState(t, memoryVerifiedState())

	ev, _, err := AddMemory(context.Background(), MemoryAddRequest{
		Type: "decision", Body: "defer refactor",
		WorkItemID: "wi-2", Role: "tech-lead", Mode: "swarm",
		StateFile: stateFile, PaneID: "w1:p1",
		LedgerDir: ledgerDir, CWD: repo,
	}, verdictOKFetch("w1:p1", "term-live-1"))
	if err != nil {
		t.Fatalf("AddMemory failed: %v", err)
	}
	for _, f := range []struct {
		name string
		got  string
		want string
	}{
		{"RunID", ev.RunID, "run-1"},
		{"WorkItemID", ev.WorkItemID, "wi-2"},
		{"ActorRole", ev.ActorRole, "tech-lead"},
		{"OriginMode", ev.OriginMode, "swarm"},
		{"Slot", ev.Slot, ""},
		{"AttemptID", ev.AttemptID, "att-1"},
		{"Workflow", ev.Workflow, "issue-to-pr"},
		{"PaneID", ev.PaneID, "w1:p1"},
	} {
		if f.got != f.want {
			t.Fatalf("%s = %q, want %q", f.name, f.got, f.want)
		}
	}
}

func TestAddMemoryRunOverrideClearsPaneAttrs(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	stateFile := writeContextState(t, memoryVerifiedState())

	ev, path, err := AddMemory(context.Background(), MemoryAddRequest{
		Type: "handoff", Body: "cross-run note",
		RunID: "run-2", Role: "tech-lead",
		StateFile: stateFile, PaneID: "w1:p1",
		LedgerDir: ledgerDir, CWD: repo,
	}, verdictOKFetch("w1:p1", "term-live-1"))
	if err != nil {
		t.Fatalf("AddMemory failed: %v", err)
	}
	for _, f := range []struct {
		name string
		got  string
		want string
	}{
		{"RunID", ev.RunID, "run-2"},
		{"ActorRole", ev.ActorRole, "tech-lead"},
		{"OriginMode", ev.OriginMode, "fleet"},
		{"WorkItemID", ev.WorkItemID, ""},
		{"AttemptID", ev.AttemptID, ""},
		{"Workflow", ev.Workflow, ""},
		{"Slot", ev.Slot, ""},
		{"PaneID", ev.PaneID, ""},
	} {
		if f.got != f.want {
			t.Fatalf("%s = %q, want %q", f.name, f.got, f.want)
		}
	}
	if filepath.Dir(path) != ledgerEventsDir(t, ledgerDir, memoryRepoKey(t, repo), "run-2") {
		t.Fatalf("cross-run event path %q is not inside run-2 events dir", path)
	}
	// run-1's ledger must stay untouched.
	memoryAssertNoMemoryEvents(t, ledgerDir, memoryRepoKey(t, repo), "run-1")
}

func TestAddMemorySameRunIDKeepsPaneAttrs(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	stateFile := writeContextState(t, memoryVerifiedState())

	ev, _, err := AddMemory(context.Background(), MemoryAddRequest{
		Type: "nit", Body: "same run explicit",
		RunID: "run-1",
		StateFile: stateFile, PaneID: "w1:p1",
		LedgerDir: ledgerDir, CWD: repo,
	}, verdictOKFetch("w1:p1", "term-live-1"))
	if err != nil {
		t.Fatalf("AddMemory failed: %v", err)
	}
	if ev.RunID != "run-1" || ev.AttemptID != "att-1" || ev.Workflow != "issue-to-pr" ||
		ev.Slot != "reviewer" || ev.PaneID != "w1:p1" || ev.ActorRole != "reviewer" {
		t.Fatalf("explicit --run matching pane run must keep pane attributes: %+v", ev)
	}
}

func TestAddMemoryPaneFallback(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()

	t.Run("untracked pane falls back to flags", func(t *testing.T) {
		t.Setenv("HERDR_ENV", "1")
		ledgerDir := t.TempDir()
		stateFile := writeContextState(t, `{}`)
		ev, _, err := AddMemory(ctx, MemoryAddRequest{
			Type: "nit", Body: "minor typo",
			RunID: "run-1", Role: "reviewer",
			StateFile: stateFile, PaneID: "w1:p1",
			LedgerDir: ledgerDir, CWD: repo,
		}, failFetch(t))
		if err != nil {
			t.Fatalf("AddMemory failed: %v", err)
		}
		if ev.RunID != "run-1" || ev.ActorRole != "reviewer" || ev.OriginMode != "fleet" {
			t.Fatalf("fallback event = %+v, want explicit flags + fleet", ev)
		}
		if ev.PaneID != "" || ev.Workflow != "" || ev.Slot != "" || ev.AttemptID != "" {
			t.Fatalf("fallback event must not carry pane attributes: %+v", ev)
		}
	})

	t.Run("stale pane falls back to flags", func(t *testing.T) {
		t.Setenv("HERDR_ENV", "1")
		ledgerDir := t.TempDir()
		stateFile := writeContextState(t, verdictVerifiedState(
			`"role": "reviewer", "run_id": "run-1", "terminal_id": "term-old"`))
		ev, _, err := AddMemory(ctx, MemoryAddRequest{
			Type: "nit", Body: "minor typo",
			RunID: "run-1", Role: "reviewer",
			StateFile: stateFile, PaneID: "w1:p1",
			LedgerDir: ledgerDir, CWD: repo,
		}, verdictOKFetch("w1:p1", "term-live-1"))
		if err != nil {
			t.Fatalf("AddMemory failed: %v", err)
		}
		if ev.RunID != "run-1" || ev.ActorRole != "reviewer" || ev.PaneID != "" {
			t.Fatalf("stale-pane fallback event = %+v, want explicit flags only", ev)
		}
	})

	t.Run("untracked pane without --run fails", func(t *testing.T) {
		t.Setenv("HERDR_ENV", "1")
		stateFile := writeContextState(t, `{}`)
		_, _, err := AddMemory(ctx, MemoryAddRequest{
			Type: "nit", Body: "minor typo",
			StateFile: stateFile, PaneID: "w1:p1",
			LedgerDir: t.TempDir(), CWD: repo,
		}, failFetch(t))
		if err == nil {
			t.Fatal("AddMemory without --run on untracked pane succeeded")
		}
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("error %v is not ErrInvalidInput", err)
		}
	})
}

func TestAddMemoryNonGitCWD(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	ctx := context.Background()
	dir := t.TempDir()
	ceilingGitDiscovery(t, dir)
	ledgerDir := t.TempDir()

	ev, path, err := AddMemory(ctx, MemoryAddRequest{
		Type: "decision", Body: "standalone note",
		RunID: "run-1", LedgerDir: ledgerDir, CWD: dir,
	}, failFetch(t))
	if err != nil {
		t.Fatalf("AddMemory outside git failed: %v", err)
	}
	repoKey := memoryRepoKey(t, dir)
	if filepath.Dir(path) != ledgerEventsDir(t, ledgerDir, repoKey, "run-1") {
		t.Fatalf("event path %q is not inside cwd-derived repo key dir", path)
	}

	events, err := ListMemory(ctx, MemoryListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: dir})
	if err != nil {
		t.Fatalf("ListMemory outside git failed: %v", err)
	}
	if len(events) != 1 || !ledgerSameEvent(events[0], ev) {
		t.Fatalf("ListMemory = %+v, want recorded event %+v", events, ev)
	}
}

func TestListMemory(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	ctx := context.Background()
	repoKey := memoryRepoKey(t, repo)

	writeMemory := func(runID, wiID, memType, body string) Event {
		t.Helper()
		ev, _, err := WriteEvent(ledgerDir, repoKey, Event{
			RunID: runID, Kind: "memory", WorkItemID: wiID,
			ActorRole: "reviewer", OriginMode: "fleet",
			MemoryType: memType, Body: body,
		})
		if err != nil {
			t.Fatalf("WriteEvent memory failed: %v", err)
		}
		return ev
	}
	writeVerdict := func(runID string) {
		t.Helper()
		if _, _, err := WriteEvent(ledgerDir, repoKey, Event{
			RunID: runID, Kind: "verdict", Provenance: "asserted",
			Verdict: "pass", Target: "wi",
		}); err != nil {
			t.Fatalf("WriteEvent verdict failed: %v", err)
		}
	}

	m1 := writeMemory("run-1", "wi-1", "nit", "first note")
	writeVerdict("run-1")
	m2 := writeMemory("run-1", "wi-2", "decision", "second note")
	m3 := writeMemory("run-2", "wi-1", "handoff", "cross-run note")
	writeVerdict("run-2")

	t.Run("run filter excludes verdicts", func(t *testing.T) {
		events, err := ListMemory(ctx, MemoryListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListMemory failed: %v", err)
		}
		if len(events) != 2 {
			t.Fatalf("ListMemory returned %d events, want 2 memories: %+v", len(events), events)
		}
		if !ledgerSameEvent(events[0], m1) || !ledgerSameEvent(events[1], m2) {
			t.Fatalf("events = %+v, want write order %q then %q", events, m1.EventID, m2.EventID)
		}
		for _, ev := range events {
			if ev.Kind != "memory" {
				t.Fatalf("ListMemory returned non-memory event: %+v", ev)
			}
		}
	})

	t.Run("wi and type filters", func(t *testing.T) {
		events, err := ListMemory(ctx, MemoryListRequest{RunID: "run-1", WorkItemID: "wi-2", LedgerDir: ledgerDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListMemory failed: %v", err)
		}
		if len(events) != 1 || !ledgerSameEvent(events[0], m2) {
			t.Fatalf("wi filter = %+v, want only %q", events, m2.EventID)
		}
		events, err = ListMemory(ctx, MemoryListRequest{RunID: "run-1", Type: "decision", LedgerDir: ledgerDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListMemory failed: %v", err)
		}
		if len(events) != 1 || !ledgerSameEvent(events[0], m2) {
			t.Fatalf("type filter = %+v, want only %q", events, m2.EventID)
		}
		events, err = ListMemory(ctx, MemoryListRequest{RunID: "run-1", Type: "handoff", LedgerDir: ledgerDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListMemory failed: %v", err)
		}
		if events == nil || len(events) != 0 {
			t.Fatalf("type filter with no match = %#v, want non-nil empty", events)
		}
	})

	t.Run("omitted run scans all runs", func(t *testing.T) {
		events, err := ListMemory(ctx, MemoryListRequest{LedgerDir: ledgerDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListMemory failed: %v", err)
		}
		if len(events) != 3 {
			t.Fatalf("cross-run ListMemory returned %d events, want 3: %+v", len(events), events)
		}
		got := []string{events[0].EventID, events[1].EventID, events[2].EventID}
		want := []string{m1.EventID, m2.EventID, m3.EventID}
		if !slices.Equal(got, want) {
			t.Fatalf("cross-run order = %v, want %v", got, want)
		}
		for _, ev := range events {
			if ev.Kind != "memory" {
				t.Fatalf("cross-run ListMemory returned non-memory event: %+v", ev)
			}
		}
	})

	t.Run("deterministic order", func(t *testing.T) {
		// Rewrite run-3 with raw files whose timestamps interleave run-1's.
		run3dir := ledgerEventsDir(t, ledgerDir, repoKey, "run-3")
		ledgerWriteRawFile(t, run3dir, "x.json",
			fmt.Sprintf(`{"schema_version":1,"event_id":"evt-aaa","kind":"memory","memory_type":"nit","ts":"2026-01-01T00:00:00.5Z","run_id":"run-3","body":"old"}`))
		events, err := ListMemory(ctx, MemoryListRequest{LedgerDir: ledgerDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListMemory failed: %v", err)
		}
		if len(events) != 4 || events[0].EventID != "evt-aaa" {
			t.Fatalf("expected oldest ts first across runs, got %+v", events)
		}
	})

	t.Run("mutual exclusion with ListVerdicts", func(t *testing.T) {
		mems, err := ListMemory(ctx, MemoryListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListMemory failed: %v", err)
		}
		verd, err := ListVerdicts(ctx, VerdictListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListVerdicts failed: %v", err)
		}
		if len(mems) != 2 || len(verd) != 1 {
			t.Fatalf("run-1 split = %d memory / %d verdict, want 2/1", len(mems), len(verd))
		}
		for _, ev := range mems {
			if ev.Kind != "memory" {
				t.Fatalf("ListMemory returned verdict: %+v", ev)
			}
		}
		for _, ev := range verd {
			if ev.Kind != "verdict" {
				t.Fatalf("ListVerdicts returned memory: %+v", ev)
			}
		}
	})
}

func TestListMemoryInputValidation(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()
	base := MemoryListRequest{LedgerDir: t.TempDir(), CWD: repo}

	tests := []struct {
		name string
		mut  func(*MemoryListRequest)
	}{
		{"invalid run", func(r *MemoryListRequest) { r.RunID = "Bad Run" }},
		{"invalid wi", func(r *MemoryListRequest) { r.WorkItemID = "wi 1" }},
		{"invalid type", func(r *MemoryListRequest) { r.Type = "bug" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := base
			req.LedgerDir = t.TempDir()
			tt.mut(&req)
			_, err := ListMemory(ctx, req)
			if err == nil {
				t.Fatalf("ListMemory(%s) succeeded, want ErrInvalidInput", tt.name)
			}
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("ListMemory(%s) error %v is not ErrInvalidInput", tt.name, err)
			}
		})
	}
}

func TestListMemoryErrors(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	ctx := context.Background()

	t.Run("corrupt json", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		ledgerDir := t.TempDir()
		repoKey := memoryRepoKey(t, repo)
		dir := ledgerEventsDir(t, ledgerDir, repoKey, "run-1")
		ledgerWriteRawFile(t, dir, "bad.json", `{"schema_version": 1,`)
		_, err := ListMemory(ctx, MemoryListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: repo})
		if err == nil {
			t.Fatal("ListMemory succeeded with corrupt event JSON")
		}
		if errors.Is(err, ErrInvalidInput) {
			t.Fatalf("corrupt JSON error %v must not be ErrInvalidInput (exit 1)", err)
		}
	})

	t.Run("corrupt json in another run fails cross-run list", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		ledgerDir := t.TempDir()
		repoKey := memoryRepoKey(t, repo)
		ledgerWriteRawFile(t, ledgerEventsDir(t, ledgerDir, repoKey, "run-9"), "bad.json", `{"schema_version": 1,`)
		_, err := ListMemory(ctx, MemoryListRequest{LedgerDir: ledgerDir, CWD: repo})
		if err == nil {
			t.Fatal("cross-run ListMemory succeeded with corrupt event JSON")
		}
		if errors.Is(err, ErrInvalidInput) {
			t.Fatalf("corrupt JSON error %v must not be ErrInvalidInput (exit 1)", err)
		}
	})
}

