package paddock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// verdictOKFetch returns a snapshot containing paneID anchored to terminalID.
func verdictOKFetch(paneID, terminalID string) func(context.Context) (Snapshot, error) {
	return func(context.Context) (Snapshot, error) {
		return contextSnapshot(paneID, terminalID), nil
	}
}

func verdictRepoKey(t *testing.T, repo string) string {
	t.Helper()
	key, err := ResolveRepoKey(context.Background(), repo)
	if err != nil {
		t.Fatalf("ResolveRepoKey(%q): %v", repo, err)
	}
	return key
}

func verdictAssertNoEvents(t *testing.T, ledgerDir, repoKey, runID string) {
	t.Helper()
	events, err := LoadRunEvents(ledgerDir, repoKey, runID)
	if err != nil {
		t.Fatalf("LoadRunEvents after rejected record: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("rejected record still wrote %d events", len(events))
	}
}

func TestRecordVerdictAsserted(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	ctx := context.Background()
	wantSHA := gitRun(t, repo, "rev-parse", "HEAD")

	req := VerdictRecordRequest{
		SHA:        "HEAD",
		Result:     "pass",
		RunID:      "run-1",
		WorkItemID: "wi-1",
		Target:     "spec",
		Summary:    "missing scenario",
		Role:       "reviewer",
		Slot:       "coder",
		Mode:       "swarm",
		LedgerDir:  ledgerDir,
		CWD:        repo,
	}
	ev, path, err := RecordVerdict(ctx, req, failFetch(t))
	if err != nil {
		t.Fatalf("RecordVerdict failed: %v", err)
	}

	if ev.Kind != "verdict" || ev.Provenance != "asserted" || ev.Verdict != "pass" {
		t.Fatalf("event kind/provenance/verdict = %q/%q/%q", ev.Kind, ev.Provenance, ev.Verdict)
	}
	if ev.CommitSHA != wantSHA {
		t.Fatalf("CommitSHA = %q, want %q", ev.CommitSHA, wantSHA)
	}
	for _, f := range []struct {
		name string
		got  string
		want string
	}{
		{"RunID", ev.RunID, "run-1"},
		{"WorkItemID", ev.WorkItemID, "wi-1"},
		{"Slot", ev.Slot, "coder"},
		{"ActorRole", ev.ActorRole, "reviewer"},
		{"OriginMode", ev.OriginMode, "swarm"},
		{"Target", ev.Target, "spec"},
		{"Summary", ev.Summary, "missing scenario"},
		{"PaneID", ev.PaneID, ""},
		{"Workflow", ev.Workflow, ""},
		{"AttemptID", ev.AttemptID, ""},
	} {
		if f.got != f.want {
			t.Fatalf("%s = %q, want %q", f.name, f.got, f.want)
		}
	}
	if ev.SchemaVersion != LedgerSchemaVersion || ev.EventID == "" {
		t.Fatalf("event missing schema_version/event_id: %+v", ev)
	}
	if _, err := time.Parse(time.RFC3339Nano, ev.Timestamp); err != nil {
		t.Fatalf("Timestamp %q does not parse: %v", ev.Timestamp, err)
	}
	if filepath.Dir(path) != ledgerEventsDir(t, ledgerDir, verdictRepoKey(t, repo), "run-1") {
		t.Fatalf("event path %q is not inside the run events dir", path)
	}

	events, err := ListVerdicts(ctx, VerdictListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: repo})
	if err != nil {
		t.Fatalf("ListVerdicts failed: %v", err)
	}
	if len(events) != 1 || !ledgerSameEvent(events[0], ev) {
		t.Fatalf("ListVerdicts = %+v, want single recorded event %+v", events, ev)
	}
}

func TestRecordVerdictAssertedDefaults(t *testing.T) {
	t.Setenv("HERDR_ENV", "0")
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()

	// --role is not identifier-validated for asserted provenance, and empty
	// --mode/--target normalize to fleet/wi.
	ev, _, err := RecordVerdict(context.Background(), VerdictRecordRequest{
		SHA: "HEAD", Result: "fail", RunID: "run-1", Role: "Senior Reviewer!",
		LedgerDir: ledgerDir, CWD: repo,
	}, failFetch(t))
	if err != nil {
		t.Fatalf("RecordVerdict failed: %v", err)
	}
	if ev.OriginMode != "fleet" || ev.Target != "wi" {
		t.Fatalf("OriginMode/Target = %q/%q, want fleet/wi", ev.OriginMode, ev.Target)
	}
	if ev.ActorRole != "Senior Reviewer!" {
		t.Fatalf("ActorRole = %q, want verbatim asserted role", ev.ActorRole)
	}
	if ev.Provenance != "asserted" || ev.Verdict != "fail" {
		t.Fatalf("Provenance/Verdict = %q/%q", ev.Provenance, ev.Verdict)
	}
}

func TestRecordVerdictInputValidation(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()
	base := VerdictRecordRequest{
		SHA: "HEAD", Result: "pass", RunID: "run-1", Role: "reviewer",
		LedgerDir: t.TempDir(), CWD: repo,
	}

	tests := []struct {
		name string
		mut  func(*VerdictRecordRequest)
	}{
		{"missing sha", func(r *VerdictRecordRequest) { r.SHA = "" }},
		{"option-like sha", func(r *VerdictRecordRequest) { r.SHA = "--all" }},
		{"missing result", func(r *VerdictRecordRequest) { r.Result = "" }},
		{"invalid result", func(r *VerdictRecordRequest) { r.Result = "maybe" }},
		{"invalid target", func(r *VerdictRecordRequest) { r.Target = "bogus" }},
		{"invalid mode", func(r *VerdictRecordRequest) { r.Mode = "bogus" }},
		{"missing run", func(r *VerdictRecordRequest) { r.RunID = "" }},
		{"invalid run", func(r *VerdictRecordRequest) { r.RunID = "Bad Run" }},
		{"invalid wi", func(r *VerdictRecordRequest) { r.WorkItemID = "wi 1" }},
		{"invalid slot", func(r *VerdictRecordRequest) { r.Slot = "../escape" }},
		{"missing role", func(r *VerdictRecordRequest) { r.Role = "" }},
		{"ref name sha", func(r *VerdictRecordRequest) { r.SHA = "no-such-ref" }},
		{"ref expression sha", func(r *VerdictRecordRequest) { r.SHA = "HEAD~1" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := base
			req.LedgerDir = t.TempDir()
			tt.mut(&req)
			_, _, err := RecordVerdict(ctx, req, failFetch(t))
			if err == nil {
				t.Fatalf("RecordVerdict(%s) succeeded, want ErrInvalidInput", tt.name)
			}
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("RecordVerdict(%s) error %v is not ErrInvalidInput", tt.name, err)
			}
			verdictAssertNoEvents(t, req.LedgerDir, verdictRepoKey(t, repo), "run-1")
		})
	}
}

func TestRecordVerdictGitResolutionErrors(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()
	base := VerdictRecordRequest{
		SHA: "HEAD", Result: "pass", RunID: "run-1", Role: "reviewer",
		LedgerDir: t.TempDir(), CWD: repo,
	}
	treeSHA := gitRun(t, repo, "rev-parse", "HEAD^{tree}")

	for _, tt := range []struct {
		name string
		mut  func(*VerdictRecordRequest)
	}{
		{"unresolvable sha", func(r *VerdictRecordRequest) { r.SHA = strings.Repeat("0", 40) }},
		{"non-commit sha", func(r *VerdictRecordRequest) { r.SHA = treeSHA }},
		{"non-git cwd", func(r *VerdictRecordRequest) { r.CWD = t.TempDir() }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := base
			req.LedgerDir = t.TempDir()
			tt.mut(&req)
			_, _, err := RecordVerdict(ctx, req, failFetch(t))
			if err == nil {
				t.Fatalf("RecordVerdict(%s) succeeded, want git resolution error", tt.name)
			}
			if errors.Is(err, ErrInvalidInput) {
				t.Fatalf("RecordVerdict(%s) error %v must not be ErrInvalidInput (exit 1)", tt.name, err)
			}
		})
	}
}

func TestRecordVerdictLedgerDirPrecedence(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	t.Setenv("PADDOCK_LEDGER_DIR", t.TempDir())
	repo := initTestGitRepo(t, "sha1")
	flagDir := t.TempDir()

	ev, _, err := RecordVerdict(context.Background(), VerdictRecordRequest{
		SHA: "HEAD", Result: "pass", RunID: "run-1", Role: "reviewer",
		LedgerDir: flagDir, CWD: repo,
	}, failFetch(t))
	if err != nil {
		t.Fatalf("RecordVerdict failed: %v", err)
	}
	events, err := LoadRunEvents(flagDir, verdictRepoKey(t, repo), ev.RunID)
	if err != nil || len(events) != 1 {
		t.Fatalf("--ledger-dir events = %+v, err %v; want the recorded event", events, err)
	}
	envEvents, err := LoadRunEvents(os.Getenv("PADDOCK_LEDGER_DIR"), verdictRepoKey(t, repo), ev.RunID)
	if err != nil {
		t.Fatalf("LoadRunEvents on env dir: %v", err)
	}
	if len(envEvents) != 0 {
		t.Fatalf("PADDOCK_LEDGER_DIR received %d events despite --ledger-dir override", len(envEvents))
	}
}

// verdictVerifiedState returns a state.json body for pane w1:p1 anchored to
// term-live-1 with the given identity fields.
func verdictVerifiedState(fields string) string {
	return `{"by_pane_id": {"w1:p1": {` + fields + `}}}`
}

func TestRecordVerdictVerified(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	ctx := context.Background()
	wantSHA := gitRun(t, repo, "rev-parse", "HEAD")

	stateFile := writeContextState(t, verdictVerifiedState(
		`"role": "reviewer", "workflow": "issue-to-pr", "slot": "reviewer", `+
			`"run_id": "run-1", "wi_id": "wi-1", "attempt_id": "att-1", `+
			`"mode": "fleet", "terminal_id": "term-live-1"`))

	// No explicit identity flags: everything comes from the verified context.
	ev, _, err := RecordVerdict(ctx, VerdictRecordRequest{
		SHA: "HEAD", Result: "fail", Target: "final", Summary: "ship it",
		StateFile: stateFile, PaneID: "w1:p1",
		LedgerDir: ledgerDir, CWD: repo,
	}, verdictOKFetch("w1:p1", "term-live-1"))
	if err != nil {
		t.Fatalf("RecordVerdict failed: %v", err)
	}
	for _, f := range []struct {
		name string
		got  string
		want string
	}{
		{"Kind", ev.Kind, "verdict"},
		{"Provenance", ev.Provenance, "verified"},
		{"Verdict", ev.Verdict, "fail"},
		{"CommitSHA", ev.CommitSHA, wantSHA},
		{"RunID", ev.RunID, "run-1"},
		{"WorkItemID", ev.WorkItemID, "wi-1"},
		{"AttemptID", ev.AttemptID, "att-1"},
		{"Workflow", ev.Workflow, "issue-to-pr"},
		{"Slot", ev.Slot, "reviewer"},
		{"ActorRole", ev.ActorRole, "reviewer"},
		{"OriginMode", ev.OriginMode, "fleet"},
		{"PaneID", ev.PaneID, "w1:p1"},
		{"Target", ev.Target, "final"},
		{"Summary", ev.Summary, "ship it"},
	} {
		if f.got != f.want {
			t.Fatalf("%s = %q, want %q", f.name, f.got, f.want)
		}
	}
}

func TestRecordVerdictVerifiedMatchingFlagsAllowed(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	stateFile := writeContextState(t, verdictVerifiedState(
		`"role": "reviewer", "slot": "reviewer", "run_id": "run-1", "wi_id": "wi-1", `+
			`"mode": "swarm", "terminal_id": "term-live-1"`))

	ev, _, err := RecordVerdict(context.Background(), VerdictRecordRequest{
		SHA: "HEAD", Result: "pass",
		RunID: "run-1", WorkItemID: "wi-1", Role: "reviewer", Slot: "reviewer", Mode: "swarm",
		StateFile: stateFile, PaneID: "w1:p1",
		LedgerDir: ledgerDir, CWD: repo,
	}, verdictOKFetch("w1:p1", "term-live-1"))
	if err != nil {
		t.Fatalf("RecordVerdict with matching explicit flags failed: %v", err)
	}
	if ev.OriginMode != "swarm" || ev.Provenance != "verified" {
		t.Fatalf("OriginMode/Provenance = %q/%q, want swarm/verified", ev.OriginMode, ev.Provenance)
	}
}

func TestRecordVerdictVerifiedEmptyFields(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()

	t.Run("empty mode normalizes to fleet", func(t *testing.T) {
		stateFile := writeContextState(t, verdictVerifiedState(
			`"role": "reviewer", "run_id": "run-1", "terminal_id": "term-live-1"`))
		ev, _, err := RecordVerdict(ctx, VerdictRecordRequest{
			SHA: "HEAD", Result: "pass",
			StateFile: stateFile, PaneID: "w1:p1",
			LedgerDir: t.TempDir(), CWD: repo,
		}, verdictOKFetch("w1:p1", "term-live-1"))
		if err != nil {
			t.Fatalf("RecordVerdict failed: %v", err)
		}
		if ev.OriginMode != "fleet" {
			t.Fatalf("OriginMode = %q, want fleet", ev.OriginMode)
		}
		if ev.Workflow != "" || ev.Slot != "" || ev.AttemptID != "" {
			t.Fatalf("unrecorded identity fields must stay empty: %+v", ev)
		}
	})

	t.Run("wi and mode fill empty verified fields", func(t *testing.T) {
		stateFile := writeContextState(t, verdictVerifiedState(
			`"role": "reviewer", "run_id": "run-1", "terminal_id": "term-live-1"`))
		ev, _, err := RecordVerdict(ctx, VerdictRecordRequest{
			SHA: "HEAD", Result: "pass", WorkItemID: "wi-9", Mode: "swarm",
			StateFile: stateFile, PaneID: "w1:p1",
			LedgerDir: t.TempDir(), CWD: repo,
		}, verdictOKFetch("w1:p1", "term-live-1"))
		if err != nil {
			t.Fatalf("RecordVerdict failed: %v", err)
		}
		if ev.WorkItemID != "wi-9" || ev.OriginMode != "swarm" {
			t.Fatalf("WorkItemID/OriginMode = %q/%q, want wi-9/swarm", ev.WorkItemID, ev.OriginMode)
		}
	})
}

func TestRecordVerdictVerifiedContradictions(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()
	stateFile := writeContextState(t, verdictVerifiedState(
		`"role": "reviewer", "slot": "reviewer", "run_id": "run-1", "wi_id": "wi-1", `+
			`"mode": "fleet", "terminal_id": "term-live-1"`))
	fetch := verdictOKFetch("w1:p1", "term-live-1")

	tests := []struct {
		name string
		mut  func(*VerdictRecordRequest)
	}{
		{"run contradiction", func(r *VerdictRecordRequest) { r.RunID = "run-2" }},
		{"role contradiction", func(r *VerdictRecordRequest) { r.Role = "coder" }},
		{"wi contradiction", func(r *VerdictRecordRequest) { r.WorkItemID = "wi-2" }},
		{"mode contradiction", func(r *VerdictRecordRequest) { r.Mode = "swarm" }},
		{"slot contradiction", func(r *VerdictRecordRequest) { r.Slot = "other" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := VerdictRecordRequest{
				SHA: "HEAD", Result: "pass",
				StateFile: stateFile, PaneID: "w1:p1",
				LedgerDir: t.TempDir(), CWD: repo,
			}
			tt.mut(&req)
			_, _, err := RecordVerdict(ctx, req, fetch)
			if err == nil {
				t.Fatalf("RecordVerdict(%s) succeeded, want contradiction error", tt.name)
			}
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("RecordVerdict(%s) error %v is not ErrInvalidInput", tt.name, err)
			}
			verdictAssertNoEvents(t, req.LedgerDir, verdictRepoKey(t, repo), "run-1")
		})
	}
}

func TestRecordVerdictVerifiedSlotBackfill(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	repo := initTestGitRepo(t, "sha1")
	stateFile := writeContextState(t, verdictVerifiedState(
		`"role": "reviewer", "run_id": "run-1", "terminal_id": "term-live-1"`))

	_, _, err := RecordVerdict(context.Background(), VerdictRecordRequest{
		SHA: "HEAD", Result: "pass", Slot: "reviewer",
		StateFile: stateFile, PaneID: "w1:p1",
		LedgerDir: t.TempDir(), CWD: repo,
	}, verdictOKFetch("w1:p1", "term-live-1"))
	if err == nil {
		t.Fatal("RecordVerdict with --slot on slot-less pane succeeded, want backfill rejection")
	}
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error %v is not ErrInvalidInput", err)
	}
}

func TestRecordVerdictVerifiedFailClosed(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()
	fetch := verdictOKFetch("w1:p1", "term-live-1")
	wantHint := "pdk spawn --workflow <name> --slot reviewer --run"

	tests := []struct {
		name      string
		stateJSON string
		paneID    string
		fetch     func(context.Context) (Snapshot, error)
	}{
		{"untracked pane", `{}`, "w1:p1", fetch},
		{"empty pane id", verdictVerifiedState(`"role": "reviewer", "run_id": "run-1", "terminal_id": "term-live-1"`), "", fetch},
		{"stale terminal anchor", verdictVerifiedState(`"role": "reviewer", "run_id": "run-1", "terminal_id": "term-old"`), "w1:p1", fetch},
		{"missing terminal anchor", verdictVerifiedState(`"role": "reviewer", "run_id": "run-1"`), "w1:p1", fetch},
		{"missing run_id", verdictVerifiedState(`"role": "reviewer", "terminal_id": "term-live-1"`), "w1:p1", fetch},
		{"missing role", verdictVerifiedState(`"run_id": "run-1", "terminal_id": "term-live-1"`), "w1:p1", fetch},
		{"snapshot fetch error", verdictVerifiedState(`"role": "reviewer", "run_id": "run-1", "terminal_id": "term-live-1"`), "w1:p1",
			func(context.Context) (Snapshot, error) { return Snapshot{}, errors.New("herdr boom") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stateFile := writeContextState(t, tt.stateJSON)
			_, _, err := RecordVerdict(ctx, VerdictRecordRequest{
				SHA: "HEAD", Result: "pass",
				StateFile: stateFile, PaneID: tt.paneID,
				LedgerDir: t.TempDir(), CWD: repo,
			}, tt.fetch)
			if err == nil {
				t.Fatalf("RecordVerdict(%s) succeeded, want fail-closed error", tt.name)
			}
			if errors.Is(err, ErrInvalidInput) {
				t.Fatalf("RecordVerdict(%s) fail-closed error %v must not be ErrInvalidInput (exit 1)", tt.name, err)
			}
			if !strings.Contains(err.Error(), wantHint) {
				t.Fatalf("error %q must direct the caller to %s", err, wantHint)
			}
		})
	}
}

func TestListVerdicts(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	ctx := context.Background()
	repoKey := verdictRepoKey(t, repo)
	fullSHA := gitRun(t, repo, "rev-parse", "HEAD")

	write := func(runID, kind, wiID, sha, verdict string) Event {
		t.Helper()
		ev, _, err := WriteEvent(ledgerDir, repoKey, Event{
			RunID: runID, Kind: kind, WorkItemID: wiID,
			Provenance: "asserted", Verdict: verdict, CommitSHA: sha, Target: "wi",
		})
		if err != nil {
			t.Fatalf("WriteEvent failed: %v", err)
		}
		return ev
	}

	v1 := write("run-1", "verdict", "wi-1", fullSHA, "pass")
	v2 := write("run-1", "verdict", "wi-2", strings.Repeat("b", 40), "fail")
	write("run-1", "memory", "", fullSHA, "")
	write("run-2", "verdict", "wi-1", fullSHA, "pass")

	t.Run("filters kind and orders deterministically", func(t *testing.T) {
		events, err := ListVerdicts(ctx, VerdictListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListVerdicts failed: %v", err)
		}
		if len(events) != 2 {
			t.Fatalf("ListVerdicts returned %d events, want 2 verdicts (memory excluded): %+v", len(events), events)
		}
		if events[0].EventID != v1.EventID || events[1].EventID != v2.EventID {
			t.Fatalf("event order = %q, %q; want write order %q, %q", events[0].EventID, events[1].EventID, v1.EventID, v2.EventID)
		}
	})

	t.Run("wi filter", func(t *testing.T) {
		events, err := ListVerdicts(ctx, VerdictListRequest{RunID: "run-1", WorkItemID: "wi-2", LedgerDir: ledgerDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListVerdicts failed: %v", err)
		}
		if len(events) != 1 || events[0].EventID != v2.EventID {
			t.Fatalf("wi filter = %+v, want only %q", events, v2.EventID)
		}
	})

	t.Run("sha filter normalizes HEAD", func(t *testing.T) {
		events, err := ListVerdicts(ctx, VerdictListRequest{RunID: "run-1", SHA: "HEAD", LedgerDir: ledgerDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListVerdicts failed: %v", err)
		}
		if len(events) != 1 || events[0].EventID != v1.EventID {
			t.Fatalf("sha filter = %+v, want only %q (full SHA %s)", events, v1.EventID, fullSHA)
		}
	})

	t.Run("empty result is non-nil", func(t *testing.T) {
		events, err := ListVerdicts(ctx, VerdictListRequest{RunID: "run-9", LedgerDir: ledgerDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListVerdicts failed: %v", err)
		}
		if events == nil || len(events) != 0 {
			t.Fatalf("ListVerdicts empty run = %#v, want non-nil empty slice", events)
		}
	})
}

func TestListVerdictsInputValidation(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()
	base := VerdictListRequest{RunID: "run-1", LedgerDir: t.TempDir(), CWD: repo}

	tests := []struct {
		name string
		mut  func(*VerdictListRequest)
	}{
		{"missing run", func(r *VerdictListRequest) { r.RunID = "" }},
		{"invalid run", func(r *VerdictListRequest) { r.RunID = "Bad Run" }},
		{"invalid wi", func(r *VerdictListRequest) { r.WorkItemID = "wi 1" }},
		{"option-like sha", func(r *VerdictListRequest) { r.SHA = "--all" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := base
			req.LedgerDir = t.TempDir()
			tt.mut(&req)
			_, err := ListVerdicts(ctx, req)
			if err == nil {
				t.Fatalf("ListVerdicts(%s) succeeded, want ErrInvalidInput", tt.name)
			}
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("ListVerdicts(%s) error %v is not ErrInvalidInput", tt.name, err)
			}
		})
	}
}

func TestListVerdictsErrors(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	repoKey := verdictRepoKey(t, repo)
	ctx := context.Background()

	t.Run("non-git cwd", func(t *testing.T) {
		_, err := ListVerdicts(ctx, VerdictListRequest{
			RunID: "run-1", LedgerDir: ledgerDir, CWD: t.TempDir(),
		})
		if err == nil {
			t.Fatal("ListVerdicts succeeded outside a git repository")
		}
		if errors.Is(err, ErrInvalidInput) {
			t.Fatalf("non-git error %v must not be ErrInvalidInput", err)
		}
	})

	t.Run("unresolvable sha", func(t *testing.T) {
		_, err := ListVerdicts(ctx, VerdictListRequest{
			RunID: "run-1", SHA: strings.Repeat("0", 40), LedgerDir: ledgerDir, CWD: repo,
		})
		if err == nil {
			t.Fatal("ListVerdicts with bad --sha succeeded")
		}
		if errors.Is(err, ErrInvalidInput) {
			t.Fatalf("sha resolution error %v must not be ErrInvalidInput", err)
		}
	})

	t.Run("ref name sha", func(t *testing.T) {
		_, err := ListVerdicts(ctx, VerdictListRequest{
			RunID: "run-1", SHA: "no-such-ref", LedgerDir: ledgerDir, CWD: repo,
		})
		if err == nil {
			t.Fatal("ListVerdicts with ref-name --sha succeeded")
		}
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("ref-name sha error %v must be ErrInvalidInput", err)
		}
	})

	t.Run("corrupt json", func(t *testing.T) {
		dir, err := RunEventsDir(ledgerDir, repoKey, "run-1")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte(`{"schema_version": 1,`), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err = ListVerdicts(ctx, VerdictListRequest{RunID: "run-1", LedgerDir: ledgerDir, CWD: repo})
		if err == nil {
			t.Fatal("ListVerdicts succeeded with corrupt event JSON")
		}
		if errors.Is(err, ErrInvalidInput) {
			t.Fatalf("corrupt JSON error %v must not be ErrInvalidInput (exit 1)", err)
		}
	})
}

func TestListVerdictsLedgerDirPrecedence(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	repo := initTestGitRepo(t, "sha1")
	repoKey := verdictRepoKey(t, repo)
	ctx := context.Background()

	t.Run("flag dir beats env dir", func(t *testing.T) {
		envDir := t.TempDir()
		flagDir := t.TempDir()
		t.Setenv("PADDOCK_LEDGER_DIR", envDir)
		if _, _, err := WriteEvent(flagDir, repoKey, Event{RunID: "run-1", Kind: "verdict", Verdict: "pass"}); err != nil {
			t.Fatal(err)
		}
		events, err := ListVerdicts(ctx, VerdictListRequest{RunID: "run-1", LedgerDir: flagDir, CWD: repo})
		if err != nil {
			t.Fatalf("ListVerdicts failed: %v", err)
		}
		if len(events) != 1 {
			t.Fatalf("got %d events from --ledger-dir, want 1", len(events))
		}
	})

	t.Run("env dir used when flag empty", func(t *testing.T) {
		envDir := t.TempDir()
		t.Setenv("PADDOCK_LEDGER_DIR", envDir)
		if _, _, err := WriteEvent(envDir, repoKey, Event{RunID: "run-1", Kind: "verdict", Verdict: "fail"}); err != nil {
			t.Fatal(err)
		}
		events, err := ListVerdicts(ctx, VerdictListRequest{RunID: "run-1", CWD: repo})
		if err != nil {
			t.Fatalf("ListVerdicts failed: %v", err)
		}
		if len(events) != 1 || events[0].Verdict != "fail" {
			t.Fatalf("got %+v from PADDOCK_LEDGER_DIR, want the fail verdict", events)
		}
	})
}
