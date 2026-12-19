package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"paddock/internal/paddock"
)

var (
	approvalCLITestEventIDRe = regexp.MustCompile(`^apv-[0-9]{1,19}-[0-9a-f]{16}$`)
	approvalCLITestRepoKeyRe = regexp.MustCompile(`^rc1-[0-9a-f]{32}$`)
)

// approvalCLITestCapture invokes runApproval in-process with injected stdin
// so tests can exercise `pdk approval record` without a real stdin payload.
// args carry the approval subcommand and its flags (everything after
// "approval" on a real command line).
func approvalCLITestCapture(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	return approvalCLITestCaptureReader(t, strings.NewReader(stdin), args...)
}

func approvalCLITestCaptureReader(t *testing.T, stdin io.Reader, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := runApproval("pdk", args, stdin, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// approvalCLITestPayloadMap returns the design's Git example as a mutable
// map: the canonical valid payload every CLI case derives from.
func approvalCLITestPayloadMap() map[string]any {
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

// approvalCLITestPayload marshals the Git example payload after applying
// mutate (nil mutate yields the unmodified example).
func approvalCLITestPayload(t *testing.T, mutate func(map[string]any)) string {
	t.Helper()
	m := approvalCLITestPayloadMap()
	if mutate != nil {
		mutate(m)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal test payload: %v", err)
	}
	return string(data)
}

// approvalCLITestRecord runs `pdk approval record --ledger-dir <dir>` with
// the given stdin payload and extra record flags.
func approvalCLITestRecord(t *testing.T, ledgerDir, stdin string, args ...string) (int, string, string) {
	t.Helper()
	argv := append([]string{"record", "--ledger-dir", ledgerDir}, args...)
	return approvalCLITestCapture(t, stdin, argv...)
}

// approvalCLITestListJSON runs `pdk approval list --ledger-dir <dir> --json`.
func approvalCLITestListJSON(t *testing.T, ledgerDir string) (int, string, string) {
	t.Helper()
	return approvalCLITestCapture(t, "", "list", "--ledger-dir", ledgerDir, "--json")
}

func approvalCLITestDecodeEvent(t *testing.T, stdout string) map[string]any {
	t.Helper()
	return memoryDecodeEvent(t, stdout)
}

func approvalCLITestDecodeEvents(t *testing.T, stdout string) []map[string]any {
	t.Helper()
	return verdictDecodeEvents(t, stdout)
}

// approvalCLITestInitRepo creates a hermetic git repository at dir with one
// commit, for fixtures that need a distinctive repository name.
func approvalCLITestInitRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	verdictGitRun(t, dir, "init")
	verdictGitRun(t, dir, "config", "user.name", "Paddock Test")
	verdictGitRun(t, dir, "config", "user.email", "paddock-test@example.com")
	verdictGitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	verdictGitRun(t, dir, "add", "a.txt")
	verdictGitRun(t, dir, "commit", "-m", "initial")
}

// approvalCLITestEventsDir returns <ledgerDir>/approvals/events.
func approvalCLITestEventsDir(t *testing.T, ledgerDir string) string {
	t.Helper()
	dir, err := paddock.ApprovalEventsDir(ledgerDir)
	if err != nil {
		t.Fatalf("ApprovalEventsDir: %v", err)
	}
	return dir
}

// approvalCLITestEventFiles returns the .json file paths under the approval
// events dir, or nil when the directory does not exist.
func approvalCLITestEventFiles(t *testing.T, ledgerDir string) []string {
	t.Helper()
	dir := approvalCLITestEventsDir(t, ledgerDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatalf("read approval events dir: %v", err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	return files
}

// approvalCLITestAssertNoApprovalsDir fails when <ledgerDir>/approvals exists
// at all: rejected input must leave no directory, key file, or event behind.
func approvalCLITestAssertNoApprovalsDir(t *testing.T, ledgerDir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(ledgerDir, "approvals")); !os.IsNotExist(err) {
		t.Fatalf("expected no approvals dir under %s, stat err = %v", ledgerDir, err)
	}
}

// approvalCLITestAssertGitExampleEvent verifies the design's Git example as
// decoded from --json output: stamped fields present and well-formed, every
// payload field preserved, and no observer or repository context attached.
func approvalCLITestAssertGitExampleEvent(t *testing.T, ev map[string]any) {
	t.Helper()
	for k, want := range map[string]any{
		"schema_version": float64(2),
		"kind":           "approval",
		"harness":        "agy",
		"request_kind":   "command",
		"operation":      "git",
		"recommendation": "once",
		"choice":         "unknown",
		"choice_source":  "unknown",
	} {
		if ev[k] != want {
			t.Fatalf("event[%q] = %v, want %v", k, ev[k], want)
		}
	}
	eventID, _ := ev["event_id"].(string)
	if !approvalCLITestEventIDRe.MatchString(eventID) {
		t.Fatalf("event_id %q does not match %s", eventID, approvalCLITestEventIDRe)
	}
	ts, _ := ev["ts"].(string)
	if _, err := time.Parse(time.RFC3339Nano, ts); err != nil || !strings.HasSuffix(ts, "Z") {
		t.Fatalf("ts %q is not an RFC3339Nano UTC timestamp", ts)
	}
	scope, ok := ev["effective_scope"].(map[string]any)
	if !ok {
		t.Fatalf("effective_scope is not an object: %v", ev["effective_scope"])
	}
	for _, k := range []string{"duration", "match", "target"} {
		if scope[k] != "unknown" {
			t.Fatalf("effective_scope[%q] = %v, want unknown", k, scope[k])
		}
	}
	offered, ok := ev["offered"].([]any)
	if !ok || len(offered) != 4 {
		t.Fatalf("offered = %v, want 4 options", ev["offered"])
	}
	for i, want := range []string{"once", "session", "persistent", "deny"} {
		choice, _ := approvalCLITestOfferedOption(t, offered[i])
		if choice != want {
			t.Fatalf("offered[%d] choice = %q, want %q (offered=%v)", i, choice, want, offered)
		}
	}
	for _, absent := range []string{"subject", "repository", "pane_id"} {
		if _, ok := ev[absent]; ok {
			t.Fatalf("event must not contain %q: %v", absent, ev)
		}
	}
}

// approvalCLITestOfferedOption extracts the choice of one decoded offered
// element for order assertions.
func approvalCLITestOfferedOption(t *testing.T, v any) (string, string) {
	t.Helper()
	opt, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("offered element is not an object: %v", v)
	}
	choice, _ := opt["choice"].(string)
	match, _ := opt["match"].(string)
	return choice, match
}

// approvalCLITestFindEvent returns the listed event whose harness matches,
// so assertions never depend on (ts, event_id) ordering across fixtures.
func approvalCLITestFindEvent(t *testing.T, events []map[string]any, harness string) map[string]any {
	t.Helper()
	for _, ev := range events {
		if ev["harness"] == harness {
			return ev
		}
	}
	t.Fatalf("no listed event with harness %q: %v", harness, events)
	return nil
}

// TestApprovalCLIRecordListJSON covers the first Done-when: an empty list is
// [], the Git example records from a non-Git directory with HERDR_ENV unset,
// and two unrelated Git repositories list the identical single event.
func TestApprovalCLIRecordListJSON(t *testing.T) {
	nonGit := t.TempDir()
	memoryGitCeiling(t, nonGit)
	t.Chdir(nonGit)
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HERDR_PANE_ID", "")
	t.Setenv("PADDOCK_RUN_ID", "")
	ledgerDir := t.TempDir()

	code, stdout, stderr := approvalCLITestListJSON(t, ledgerDir)
	if code != 0 {
		t.Fatalf("empty list exit code = %d, stderr:\n%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != "[]" {
		t.Fatalf("empty list JSON = %q, want []", strings.TrimSpace(stdout))
	}

	payload := approvalCLITestPayload(t, nil)
	code, stdout, stderr = approvalCLITestRecord(t, ledgerDir, payload, "--json")
	if code != 0 {
		t.Fatalf("record exit code = %d, stderr:\n%s", code, stderr)
	}
	approvalCLITestAssertGitExampleEvent(t, approvalCLITestDecodeEvent(t, stdout))

	// The same list must come back byte-for-byte identical from two
	// unrelated Git repositories: listing never depends on cwd.
	repoA := verdictInitRepo(t)
	repoB := verdictInitRepo(t)

	t.Chdir(repoA)
	codeA, outA, errA := approvalCLITestListJSON(t, ledgerDir)
	t.Chdir(repoB)
	codeB, outB, errB := approvalCLITestListJSON(t, ledgerDir)
	if codeA != 0 || codeB != 0 {
		t.Fatalf("list exit codes = %d/%d, stderr:\n%s\n%s", codeA, codeB, errA, errB)
	}
	if outA != outB {
		t.Fatalf("list output differs between unrelated repos:\n%s\n---\n%s", outA, outB)
	}
	events := approvalCLITestDecodeEvents(t, outA)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1:\n%s", len(events), outA)
	}
	approvalCLITestAssertGitExampleEvent(t, events[0])
}

// TestApprovalCLIObserverContextNotLeaked covers the second Done-when: a
// fully configured observer (HERDR_ENV, pane ID, run ID, anchored state.json)
// contributes nothing to a payload that omits subject and --repo-context.
func TestApprovalCLIObserverContextNotLeaked(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	herdrDir := installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	t.Setenv("PADDOCK_RUN_ID", "run-1")
	stateFile := writeContextStateFile(t, contextStateJSON)
	t.Setenv("PADDOCK_STATE_FILE", stateFile)
	ledgerDir := t.TempDir()

	payload := approvalCLITestPayload(t, nil)
	code, stdout, stderr := approvalCLITestRecord(t, ledgerDir, payload, "--json")
	if code != 0 {
		t.Fatalf("record exit code = %d, stderr:\n%s", code, stderr)
	}
	// The observer pane is fully anchored (state terminal_id matches the
	// snapshot), so any pane-context lookup would succeed and could leak.
	// Approval record must never call Herdr at all.
	if log := fakeHerdrLog(t, herdrDir); strings.Contains(log, "api snapshot") {
		t.Fatalf("approval record invoked herdr api snapshot:\n%s", log)
	}
	ev := approvalCLITestDecodeEvent(t, stdout)
	for _, absent := range []string{"subject", "repository", "pane_id"} {
		if _, ok := ev[absent]; ok {
			t.Fatalf("event must not contain %q: %v", absent, ev)
		}
	}

	leaks := []string{"run-1", "w1:p1", "term-live-1", "subject", "repository", "pane_id", "coder"}
	for _, leak := range leaks {
		if strings.Contains(stdout, leak) {
			t.Fatalf("record --json output leaked %q:\n%s", leak, stdout)
		}
	}
	files := approvalCLITestEventFiles(t, ledgerDir)
	if len(files) != 1 {
		t.Fatalf("got %d stored event files, want 1", len(files))
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range leaks {
		if strings.Contains(string(data), leak) {
			t.Fatalf("stored event file leaked %q:\n%s", leak, data)
		}
	}

	code, stdout, stderr = approvalCLITestListJSON(t, ledgerDir)
	if code != 0 {
		t.Fatalf("list exit code = %d, stderr:\n%s", code, stderr)
	}
	for _, leak := range leaks {
		if strings.Contains(stdout, leak) {
			t.Fatalf("list --json output leaked %q:\n%s", leak, stdout)
		}
	}
}

// TestApprovalCLIRepoContext covers the third Done-when: --repo-context
// produces an identical opaque key across linked worktrees without disclosing
// name or path, omits repository when unset, fails closed outside Git, and
// scopes the key to the ledger root.
func TestApprovalCLIRepoContext(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "secretproj-zz9")
	approvalCLITestInitRepo(t, repo)
	ledgerDir := t.TempDir()
	payload := approvalCLITestPayload(t, nil)
	t.Setenv("HERDR_ENV", "")

	// Without --repo-context no repository key is stored even inside Git.
	t.Chdir(repo)
	code, stdout, stderr := approvalCLITestRecord(t, ledgerDir, payload, "--json")
	if code != 0 {
		t.Fatalf("record exit code = %d, stderr:\n%s", code, stderr)
	}
	if _, ok := approvalCLITestDecodeEvent(t, stdout)["repository"]; ok {
		t.Fatalf("record without --repo-context must omit repository:\n%s", stdout)
	}

	// The primary checkout records an opaque rc1- key.
	code, stdout, stderr = approvalCLITestRecord(t, ledgerDir, payload, "--repo-context", "--json")
	if code != 0 {
		t.Fatalf("--repo-context record exit code = %d, stderr:\n%s", code, stderr)
	}
	primary := approvalCLITestDecodeEvent(t, stdout)
	repoKey1, _ := primary["repository"].(string)
	if !approvalCLITestRepoKeyRe.MatchString(repoKey1) {
		t.Fatalf("repository %q does not match %s", repoKey1, approvalCLITestRepoKeyRe)
	}

	// A linked worktree of the same repository yields the identical key.
	wt := filepath.Join(t.TempDir(), "linked-wt")
	verdictGitRun(t, repo, "worktree", "add", "--detach", wt)
	t.Chdir(wt)
	code, stdout, stderr = approvalCLITestCapture(t, payload, "record", "--repo-context", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("worktree record exit code = %d, stderr:\n%s", code, stderr)
	}
	worktree := approvalCLITestDecodeEvent(t, stdout)
	if repoKey2, _ := worktree["repository"].(string); repoKey2 != repoKey1 {
		t.Fatalf("linked worktree repository %q != primary %q", repoKey2, repoKey1)
	}

	// A different ledger root derives a different key for the same repo.
	otherLedger := t.TempDir()
	t.Chdir(repo)
	code, stdout, stderr = approvalCLITestRecord(t, otherLedger, payload, "--repo-context", "--json")
	if code != 0 {
		t.Fatalf("other-root record exit code = %d, stderr:\n%s", code, stderr)
	}
	repoKey3, _ := approvalCLITestDecodeEvent(t, stdout)["repository"].(string)
	if repoKey3 == "" || !approvalCLITestRepoKeyRe.MatchString(repoKey3) {
		t.Fatalf("other-root repository %q does not match %s", repoKey3, approvalCLITestRepoKeyRe)
	}
	if repoKey3 == repoKey1 {
		t.Fatalf("different ledger root produced the same key %q", repoKey3)
	}

	// Neither stored files nor list output disclose the repository name,
	// any path, or the Phase 2a name-bearing <repo-key>.
	repoKey, err := paddock.ResolveRepoKey(context.Background(), repo)
	if err != nil {
		t.Fatalf("ResolveRepoKey: %v", err)
	}
	leaks := []string{"secretproj-zz9", repo, wt, ".git", repoKey}
	for _, file := range approvalCLITestEventFiles(t, ledgerDir) {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, leak := range leaks {
			if strings.Contains(string(data), leak) {
				t.Fatalf("stored event file %s leaked %q:\n%s", file, leak, data)
			}
		}
	}
	code, stdout, stderr = approvalCLITestListJSON(t, ledgerDir)
	if code != 0 {
		t.Fatalf("list exit code = %d, stderr:\n%s", code, stderr)
	}
	events := approvalCLITestDecodeEvents(t, stdout)
	if len(events) != 3 {
		t.Fatalf("got %d events, want 3:\n%s", len(events), stdout)
	}
	var withRepo, withoutRepo int
	for _, ev := range events {
		v, ok := ev["repository"]
		if !ok {
			withoutRepo++
			continue
		}
		if v != repoKey1 {
			t.Fatalf("unexpected repository value %v", v)
		}
		withRepo++
	}
	if withRepo != 2 || withoutRepo != 1 {
		t.Fatalf("repository counts = %d opt-in / %d plain, want 2/1:\n%s", withRepo, withoutRepo, stdout)
	}
	for _, leak := range leaks {
		if strings.Contains(stdout, leak) {
			t.Fatalf("list --json output leaked %q:\n%s", leak, stdout)
		}
	}

	// --repo-context outside Git fails closed: exit 1, a fixed diagnostic,
	// and no event file, approvals dir, or correlation key is created.
	nonGit := t.TempDir()
	memoryGitCeiling(t, nonGit)
	t.Chdir(nonGit)
	freshLedger := t.TempDir()
	code, stdout, stderr = approvalCLITestRecord(t, freshLedger, payload, "--repo-context")
	if code != 1 {
		t.Fatalf("non-git --repo-context exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got:\n%s", stdout)
	}
	wantErr := "pdk approval record: --repo-context: cannot resolve repository correlation key\n"
	if stderr != wantErr {
		t.Fatalf("stderr = %q, want fixed %q", stderr, wantErr)
	}
	approvalCLITestAssertNoApprovalsDir(t, freshLedger)
}

// TestApprovalCLIRepoContextInvalidPayload verifies payload validation runs
// before any --repo-context side effect: from a Git cwd an invalid payload
// exits 2, never echoes the rejected value, and creates no approvals
// directory or correlation key.
func TestApprovalCLIRepoContextInvalidPayload(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()
	canary := "ghp_CANARY0123456789abcdefABCDEF"
	payload := approvalCLITestPayload(t, func(m map[string]any) {
		m["operation"] = canary
	})

	code, stdout, stderr := approvalCLITestRecord(t, ledgerDir, payload, "--repo-context")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got:\n%s", stdout)
	}
	for _, out := range []string{stdout, stderr} {
		if strings.Contains(out, canary) {
			t.Fatalf("output leaked canary %q:\n%s", canary, out)
		}
	}
	approvalCLITestAssertNoApprovalsDir(t, ledgerDir)
}

// TestApprovalCLIOfferedStatesRoundTrip covers the three-state offered
// requirement end to end: null, [], and a nonempty list submitted out of
// order all round-trip, the nonempty list comes back in canonical order with
// per-option match preserved, and a known choice is accepted when offered is
// null or [].
func TestApprovalCLIOfferedStatesRoundTrip(t *testing.T) {
	nonGit := t.TempDir()
	memoryGitCeiling(t, nonGit)
	t.Chdir(nonGit)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	record := func(name string, mutate func(map[string]any)) {
		t.Helper()
		payload := approvalCLITestPayload(t, mutate)
		code, stdout, stderr := approvalCLITestRecord(t, ledgerDir, payload)
		if code != 0 {
			t.Fatalf("%s record exit code = %d, stderr:\n%s", name, code, stderr)
		}
		_ = stdout
	}

	// offered: null with a human-reported choice (allowed: offered null
	// accepts any valid choice).
	record("null offered", func(m map[string]any) {
		m["harness"] = "claude"
		m["operation"] = "gh"
		m["offered"] = nil
		m["choice"] = "session"
		m["choice_source"] = "human_report"
	})
	// offered: [] with an observed choice.
	record("empty offered", func(m map[string]any) {
		m["harness"] = "devin"
		m["operation"] = "go"
		m["offered"] = []any{}
		m["choice"] = "once"
		m["choice_source"] = "observed"
	})
	// offered: nonempty submitted out of canonical order.
	record("nonempty offered", func(m map[string]any) {
		m["harness"] = "droid"
		m["operation"] = "mise"
		m["offered"] = []any{
			map[string]any{"choice": "deny"},
			map[string]any{"choice": "persistent", "match": "any"},
			map[string]any{"choice": "session", "match": "prefix"},
			map[string]any{"choice": "once"},
		}
		m["choice"] = "once"
		m["choice_source"] = "observed"
	})

	code, stdout, stderr := approvalCLITestListJSON(t, ledgerDir)
	if code != 0 {
		t.Fatalf("list exit code = %d, stderr:\n%s", code, stderr)
	}
	events := approvalCLITestDecodeEvents(t, stdout)
	if len(events) != 3 {
		t.Fatalf("got %d events, want 3:\n%s", len(events), stdout)
	}

	nullOffered := approvalCLITestFindEvent(t, events, "claude")
	if v, ok := nullOffered["offered"]; !ok || v != nil {
		t.Fatalf("offered:null round-trip = %v (key present=%v)", v, ok)
	}
	if nullOffered["choice"] != "session" || nullOffered["choice_source"] != "human_report" {
		t.Fatalf("null-offered event fields = %v", nullOffered)
	}

	emptyOffered := approvalCLITestFindEvent(t, events, "devin")
	offered, ok := emptyOffered["offered"].([]any)
	if !ok || len(offered) != 0 {
		t.Fatalf("offered:[] round-trip = %v", emptyOffered["offered"])
	}
	if emptyOffered["choice"] != "once" || emptyOffered["choice_source"] != "observed" {
		t.Fatalf("empty-offered event fields = %v", emptyOffered)
	}

	nonEmpty := approvalCLITestFindEvent(t, events, "droid")
	offered, ok = nonEmpty["offered"].([]any)
	if !ok || len(offered) != 4 {
		t.Fatalf("nonempty offered round-trip = %v", nonEmpty["offered"])
	}
	want := []struct{ choice, match string }{
		{"once", ""},
		{"session", "prefix"},
		{"persistent", "any"},
		{"deny", ""},
	}
	for i, w := range want {
		choice, match := approvalCLITestOfferedOption(t, offered[i])
		if choice != w.choice || match != w.match {
			t.Fatalf("offered[%d] = (%q,%q), want (%q,%q); full=%v", i, choice, match, w.choice, w.match, offered)
		}
	}
}

// TestApprovalCLIIndependentFieldsRoundTrip covers the closed-enumeration
// Done-when: recommendation, choice, choice_source, and each effective_scope
// dimension round-trip independently, recommendation "none" stays distinct
// from "unknown", and an explicit subject survives verbatim.
func TestApprovalCLIIndependentFieldsRoundTrip(t *testing.T) {
	nonGit := t.TempDir()
	memoryGitCeiling(t, nonGit)
	t.Chdir(nonGit)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	record := func(harness string, mutate func(map[string]any)) {
		t.Helper()
		payload := approvalCLITestPayload(t, func(m map[string]any) {
			m["harness"] = harness
			m["offered"] = nil
			m["choice"] = "unknown"
			m["choice_source"] = "unknown"
			if mutate != nil {
				mutate(m)
			}
		})
		code, _, stderr := approvalCLITestRecord(t, ledgerDir, payload)
		if code != 0 {
			t.Fatalf("record %s exit code = %d, stderr:\n%s", harness, code, stderr)
		}
	}

	record("claude", func(m map[string]any) {
		m["recommendation"] = "once"
		m["choice"] = "session"
		m["choice_source"] = "human_report"
		m["effective_scope"] = map[string]any{"duration": "unknown", "match": "prefix", "target": "worktree"}
	})
	record("devin", func(m map[string]any) { m["recommendation"] = "none" })
	record("droid", func(m map[string]any) { m["recommendation"] = "unknown" })
	record("octet", func(m map[string]any) {
		m["subject"] = map[string]any{"run_id": "r-42", "role": "coder"}
	})

	code, stdout, stderr := approvalCLITestListJSON(t, ledgerDir)
	if code != 0 {
		t.Fatalf("list exit code = %d, stderr:\n%s", code, stderr)
	}
	events := approvalCLITestDecodeEvents(t, stdout)
	if len(events) != 4 {
		t.Fatalf("got %d events, want 4:\n%s", len(events), stdout)
	}

	// recommendation once + human_report session choice + partial scope.
	ev := approvalCLITestFindEvent(t, events, "claude")
	for k, want := range map[string]any{
		"recommendation": "once",
		"choice":         "session",
		"choice_source":  "human_report",
	} {
		if ev[k] != want {
			t.Fatalf("event[%q] = %v, want %v (%v)", k, ev[k], want, ev)
		}
	}
	scope := ev["effective_scope"].(map[string]any)
	for k, want := range map[string]any{"duration": "unknown", "match": "prefix", "target": "worktree"} {
		if scope[k] != want {
			t.Fatalf("effective_scope[%q] = %v, want %v (%v)", k, scope[k], want, scope)
		}
	}

	// "none" and "unknown" recommendations stay distinct.
	if got := approvalCLITestFindEvent(t, events, "devin")["recommendation"]; got != "none" {
		t.Fatalf("recommendation = %v, want none", got)
	}
	if got := approvalCLITestFindEvent(t, events, "droid")["recommendation"]; got != "unknown" {
		t.Fatalf("recommendation = %v, want unknown", got)
	}

	// Explicit subject round-trips verbatim.
	subject := approvalCLITestFindEvent(t, events, "octet")["subject"].(map[string]any)
	if subject["run_id"] != "r-42" || subject["role"] != "coder" {
		t.Fatalf("subject = %v, want run_id=r-42 role=coder", subject)
	}
}

// TestApprovalCLICanaryNoEcho is the full 12-case no-echo matrix: every
// rejected flag, positional argument, subcommand, and payload shape exits 2,
// writes nothing under the ledger root, and never prints the canary.
func TestApprovalCLICanaryNoEcho(t *testing.T) {
	canary := "ghp_CANARY0123456789abcdefABCDEF"
	validPayload := approvalCLITestPayload(t, nil)

	tests := []struct {
		name  string
		stdin string
		args  func(t *testing.T, ledgerDir string) []string
	}{
		{"unknown long flag", validPayload, func(_ *testing.T, d string) []string {
			return []string{"record", "--operation=" + canary, "--ledger-dir", d}
		}},
		{"unknown flag name", validPayload, func(_ *testing.T, d string) []string {
			return []string{"record", "--" + canary, "--ledger-dir", d}
		}},
		{"invalid bool flag value", validPayload, func(_ *testing.T, d string) []string {
			return []string{"record", "--json=" + canary, "--ledger-dir", d}
		}},
		{"invalid shorthand", validPayload, func(_ *testing.T, d string) []string {
			return []string{"record", "-" + canary + "=x", "--ledger-dir", d}
		}},
		{"positional argument", validPayload, func(_ *testing.T, d string) []string {
			return []string{"record", canary, "--ledger-dir", d}
		}},
		{"unknown subcommand", validPayload, func(t *testing.T, d string) []string {
			t.Setenv("PADDOCK_LEDGER_DIR", d)
			return []string{canary}
		}},
		{"payload raw command field", approvalCLITestPayload(t, func(m map[string]any) {
			m["command"] = canary
		}), func(_ *testing.T, d string) []string {
			return []string{"record", "--ledger-dir", d}
		}},
		{"payload unknown field", approvalCLITestPayload(t, func(m map[string]any) {
			m[canary] = "x"
		}), func(_ *testing.T, d string) []string {
			return []string{"record", "--ledger-dir", d}
		}},
		{"payload token-like operation", approvalCLITestPayload(t, func(m map[string]any) {
			m["operation"] = canary
		}), func(_ *testing.T, d string) []string {
			return []string{"record", "--ledger-dir", d}
		}},
		{"payload offered placeholder", approvalCLITestPayload(t, func(m map[string]any) {
			m["offered"] = []any{canary}
		}), func(_ *testing.T, d string) []string {
			return []string{"record", "--ledger-dir", d}
		}},
		{"payload subject run_id", approvalCLITestPayload(t, func(m map[string]any) {
			m["subject"] = map[string]any{"run_id": canary}
		}), func(_ *testing.T, d string) []string {
			return []string{"record", "--ledger-dir", d}
		}},
		{"malformed JSON payload", `{"kind":"approval","harness":"` + canary, func(_ *testing.T, d string) []string {
			return []string{"record", "--ledger-dir", d}
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ledgerDir := t.TempDir()
			code, stdout, stderr := approvalCLITestCapture(t, tt.stdin, tt.args(t, ledgerDir)...)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout, got:\n%s", stdout)
			}
			for _, out := range []string{stdout, stderr} {
				if strings.Contains(out, canary) {
					t.Fatalf("output leaked canary %q:\n%s", canary, out)
				}
			}
			approvalCLITestAssertNoApprovalsDir(t, ledgerDir)
		})
	}
}

// TestApprovalCLIMalformedRecordFailsList covers the isolation Done-when: a
// malformed stored approval record fails `pdk approval list` with exit 1
// without echoing file content, while memory, verdict, and gate reads of the
// same run ledger stay byte-identical.
func TestApprovalCLIMalformedRecordFailsList(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	// Seed the run ledger through the real CLI surface.
	code, _, stderr := runMemoryCapture(t,
		"add", "--type", "nit", "--body", "isolation note",
		"--run", "run-1", "--role", "coder", "--ledger-dir", ledgerDir)
	if code != 0 {
		t.Fatalf("memory add exit code = %d, stderr:\n%s", code, stderr)
	}
	code, _, stderr = runVerdictCapture(t,
		"record", "--sha", "HEAD", "--result", "pass",
		"--run", "run-1", "--role", "reviewer", "--ledger-dir", ledgerDir)
	if code != 0 {
		t.Fatalf("verdict record exit code = %d, stderr:\n%s", code, stderr)
	}
	payload := approvalCLITestPayload(t, nil)
	code, _, stderr = approvalCLITestRecord(t, ledgerDir, payload)
	if code != 0 {
		t.Fatalf("approval record exit code = %d, stderr:\n%s", code, stderr)
	}

	// Baseline run-ledger reads and a healthy approval list.
	memCode, memOut, memErr := runMemoryCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir, "--json")
	verCode, verOut, verErr := runVerdictCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir, "--json")
	gateCode, gateOut, gateErr := runGateCapture(t, append(gateCLICheckArgs(ledgerDir), "--allow-asserted", "--json")...)
	if memCode != 0 || verCode != 0 || gateCode != 0 {
		t.Fatalf("baseline exits = %d/%d/%d, stderr:\n%s\n%s\n%s", memCode, verCode, gateCode, memErr, verErr, gateErr)
	}
	apprCode, apprOut, _ := approvalCLITestListJSON(t, ledgerDir)
	if apprCode != 0 || len(approvalCLITestDecodeEvents(t, apprOut)) != 1 {
		t.Fatalf("baseline approval list exit = %d, events:\n%s", apprCode, apprOut)
	}

	// Plant a malformed approval record carrying a marker that must never
	// be echoed: stored-mode validation fails on the harness enum.
	eventsDir := approvalCLITestEventsDir(t, ledgerDir)
	malformed := "{\"schema_version\": 1, \"event_id\": \"apv-1767225600000000000-0123456789abcdef\", \"kind\": \"approval\", \"ts\": \"2026-01-01T00:00:00Z\", \"harness\": \"LEAKMARKER999\"}\n"
	if err := os.WriteFile(filepath.Join(eventsDir, "bad.json"), []byte(malformed), 0o600); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := approvalCLITestListJSON(t, ledgerDir)
	if code != 1 {
		t.Fatalf("malformed list exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout on exit 1, got:\n%s", stdout)
	}
	if !strings.Contains(stderr, "approval event file") {
		t.Fatalf("stderr %q must identify the failing approval event file", stderr)
	}
	if strings.Contains(stderr, "LEAKMARKER999") {
		t.Fatalf("stderr echoed stored file content:\n%s", stderr)
	}

	// The run ledger is untouched: identical exit codes and output bytes.
	if c, out, err := runMemoryCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir, "--json"); c != memCode || out != memOut {
		t.Fatalf("memory list changed: code %d->%d\nbefore:\n%s\nafter:\n%s\nstderr:\n%s", memCode, c, memOut, out, err)
	}
	if c, out, err := runVerdictCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir, "--json"); c != verCode || out != verOut {
		t.Fatalf("verdict list changed: code %d->%d\nbefore:\n%s\nafter:\n%s\nstderr:\n%s", verCode, c, verOut, out, err)
	}
	if c, out, err := runGateCapture(t, append(gateCLICheckArgs(ledgerDir), "--allow-asserted", "--json")...); c != gateCode || out != gateOut {
		t.Fatalf("gate check changed: code %d->%d\nbefore:\n%s\nafter:\n%s\nstderr:\n%s", gateCode, c, gateOut, out, err)
	}
}

// TestApprovalCLIListOrderingAndSkips covers deterministic (ts, event_id)
// ordering and the reader's skip rules for dotfiles, .tmp files, non-.json
// files, and subdirectories.
func TestApprovalCLIListOrderingAndSkips(t *testing.T) {
	nonGit := t.TempDir()
	memoryGitCeiling(t, nonGit)
	t.Chdir(nonGit)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()
	eventsDir := approvalCLITestEventsDir(t, ledgerDir)
	if err := os.MkdirAll(eventsDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Noise the reader must skip: dotfile, .tmp, non-.json, subdirectory.
	for name, data := range map[string]string{
		".approval-123.tmp": `{"not":"an event"}`,
		".DS_Store":         "junk",
		"notes.txt":         `{"kind":"approval"}`,
	} {
		if err := os.WriteFile(filepath.Join(eventsDir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	nested := filepath.Join(eventsDir, "nested")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "inner.json"), []byte(`{"kind":"approval"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Two valid stored events sharing one ts; filenames order oppositely to
	// event_id so only the (ts, event_id) sort can produce the output order.
	const ts = "2026-01-01T00:00:00Z"
	for name, eventID := range map[string]string{
		"01-bbbb.json": "apv-1-bbbbbbbbbbbbbbbb",
		"02-aaaa.json": "apv-1-aaaaaaaaaaaaaaaa",
	} {
		m := approvalCLITestPayloadMap()
		m["schema_version"] = 1
		m["event_id"] = eventID
		m["ts"] = ts
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(eventsDir, name), append(data, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	code, stdout, stderr := approvalCLITestListJSON(t, ledgerDir)
	if code != 0 {
		t.Fatalf("list exit code = %d, stderr:\n%s", code, stderr)
	}
	events := approvalCLITestDecodeEvents(t, stdout)
	if len(events) != 2 {
		t.Fatalf("got %d events, want 2 (noise skipped):\n%s", len(events), stdout)
	}
	if events[0]["event_id"] != "apv-1-aaaaaaaaaaaaaaaa" || events[1]["event_id"] != "apv-1-bbbbbbbbbbbbbbbb" {
		t.Fatalf("events out of (ts, event_id) order:\n%s", stdout)
	}
}

// TestApprovalCLIUsage covers the CLI contract surface: bare invocation,
// help, unknown subcommands, positional arguments, flag errors, payload
// errors, stdin read errors, and the empty-ledger-root failure — plus the
// top-level `pdk approval` dispatch in Run.
func TestApprovalCLIUsage(t *testing.T) {
	ledgerDir := t.TempDir()
	payload := approvalCLITestPayload(t, nil)

	t.Run("bare approval exits 2 with usage on stderr", func(t *testing.T) {
		code, stdout, stderr := approvalCLITestCapture(t, "")
		if code != 2 {
			t.Fatalf("exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
		if stdout != "" {
			t.Fatalf("expected empty stdout, got:\n%s", stdout)
		}
		for _, want := range []string{"Usage:", "approval record", "approval list"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr missing %q:\n%s", want, stderr)
			}
		}
	})

	for _, flag := range []string{"-h", "--help"} {
		t.Run("approval "+flag+" exits 0", func(t *testing.T) {
			code, stdout, stderr := approvalCLITestCapture(t, "", flag)
			if code != 0 {
				t.Fatalf("exit code = %d, want 0\nstderr:\n%s", code, stderr)
			}
			if !strings.Contains(stdout, "approval record") || !strings.Contains(stdout, "approval list") {
				t.Fatalf("usage output missing subcommands:\n%s", stdout)
			}
			if stderr != "" {
				t.Fatalf("expected empty stderr, got:\n%s", stderr)
			}
		})
	}

	t.Run("unknown subcommand exits 2 without echo", func(t *testing.T) {
		code, stdout, stderr := approvalCLITestCapture(t, "", "bogus-sub")
		if code != 2 {
			t.Fatalf("exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
		if stdout != "" {
			t.Fatalf("expected empty stdout, got:\n%s", stdout)
		}
		if !strings.Contains(stderr, "unknown subcommand") {
			t.Fatalf("stderr missing fixed diagnostic:\n%s", stderr)
		}
		if strings.Contains(stderr, "bogus-sub") {
			t.Fatalf("stderr echoed the unknown subcommand:\n%s", stderr)
		}
	})

	t.Run("record help exits 0", func(t *testing.T) {
		code, stdout, stderr := approvalCLITestCapture(t, "", "record", "-h")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0\nstderr:\n%s", code, stderr)
		}
		for _, want := range []string{"approval record", "--repo-context", "--ledger-dir", "--json"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("record usage missing %q:\n%s", want, stdout)
			}
		}
	})

	t.Run("list help exits 0", func(t *testing.T) {
		code, stdout, _ := approvalCLITestCapture(t, "", "list", "--help")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
		if !strings.Contains(stdout, "approval list") {
			t.Fatalf("list usage missing subcommand:\n%s", stdout)
		}
	})

	t.Run("positional args exit 2", func(t *testing.T) {
		for _, args := range [][]string{
			{"record", "--ledger-dir", ledgerDir, "extra"},
			{"list", "--ledger-dir", ledgerDir, "extra"},
		} {
			code, stdout, stderr := approvalCLITestCapture(t, payload, args...)
			if code != 2 {
				t.Fatalf("args %v: exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", args, code, stdout, stderr)
			}
			if !strings.Contains(stderr, "unexpected positional argument") {
				t.Fatalf("args %v: stderr %q must report the positional argument", args, stderr)
			}
			if strings.Contains(stderr, "extra") {
				t.Fatalf("args %v: stderr echoed the positional argument:\n%s", args, stderr)
			}
		}
	})

	t.Run("unknown and malformed flags exit 2", func(t *testing.T) {
		for _, args := range [][]string{
			{"record", "--bogus", "--ledger-dir", ledgerDir},
			{"record", "--json=maybe", "--ledger-dir", ledgerDir},
			{"list", "--bogus", "--ledger-dir", ledgerDir},
		} {
			code, stdout, stderr := approvalCLITestCapture(t, payload, args...)
			if code != 2 {
				t.Fatalf("args %v: exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", args, code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("args %v: expected empty stdout, got:\n%s", args, stdout)
			}
			if !strings.Contains(stderr, "invalid arguments") {
				t.Fatalf("args %v: stderr %q must use the fixed invalid-arguments diagnostic", args, stderr)
			}
		}
	})

	t.Run("invalid payload exits 2", func(t *testing.T) {
		code, stdout, stderr := approvalCLITestRecord(t, ledgerDir, "{}")
		if code != 2 {
			t.Fatalf("exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
		if !strings.Contains(stderr, "invalid payload") {
			t.Fatalf("stderr %q must carry the schema-constant payload diagnostic", stderr)
		}
		approvalCLITestAssertNoApprovalsDir(t, ledgerDir)
	})

	t.Run("empty stdin exits 2", func(t *testing.T) {
		code, _, stderr := approvalCLITestRecord(t, ledgerDir, "")
		if code != 2 {
			t.Fatalf("exit code = %d, want 2\nstderr:\n%s", code, stderr)
		}
	})

	t.Run("stdin read error exits 1", func(t *testing.T) {
		code, stdout, stderr := approvalCLITestCaptureReader(t,
			iotest.ErrReader(errors.New("read failure")), "record", "--ledger-dir", ledgerDir)
		if code != 1 {
			t.Fatalf("exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
	})

	t.Run("empty ledger root exits 1", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv("XDG_STATE_HOME", "")
		t.Setenv("PADDOCK_LEDGER_DIR", "")
		code, _, stderr := approvalCLITestCapture(t, payload, "record")
		if code != 1 {
			t.Fatalf("record exit code = %d, want 1\nstderr:\n%s", code, stderr)
		}
		if !strings.Contains(stderr, "ledger root is empty") {
			t.Fatalf("stderr %q must report the empty ledger root", stderr)
		}
		code, _, stderr = approvalCLITestCapture(t, "", "list")
		if code != 1 {
			t.Fatalf("list exit code = %d, want 1\nstderr:\n%s", code, stderr)
		}
	})

	t.Run("top-level dispatch", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := Run("pdk", []string{"approval", "list", "--ledger-dir", ledgerDir, "--json"}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("pdk approval list exit code = %d, want 0\nstderr:\n%s", code, stderr.String())
		}
		if strings.TrimSpace(stdout.String()) != "[]" {
			t.Fatalf("pdk approval list --json = %q, want []", strings.TrimSpace(stdout.String()))
		}

		stdout.Reset()
		stderr.Reset()
		code = Run("pdk", []string{"approval"}, &stdout, &stderr)
		if code != 2 {
			t.Fatalf("pdk approval exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
		}
		if !strings.Contains(stderr.String(), "Usage:") {
			t.Fatalf("pdk approval stderr missing usage:\n%s", stderr.String())
		}
	})
}

// TestApprovalCLITextOutputs covers the non-JSON surfaces: record prints the
// event id and timestamp, list prints the enum table, and an empty history
// prints only the header.
func TestApprovalCLITextOutputs(t *testing.T) {
	nonGit := t.TempDir()
	memoryGitCeiling(t, nonGit)
	t.Chdir(nonGit)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	// Empty list in text mode: header only, exit 0.
	code, stdout, stderr := approvalCLITestCapture(t, "", "list", "--ledger-dir", ledgerDir)
	if code != 0 {
		t.Fatalf("empty text list exit code = %d, stderr:\n%s", code, stderr)
	}
	for _, want := range []string{"TS", "HARNESS", "REQUEST", "OPERATION", "RECOMMENDATION", "CHOICE", "SOURCE", "EVENT"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("list header missing %q:\n%s", want, stdout)
		}
	}
	if lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n"); len(lines) != 1 {
		t.Fatalf("empty list has %d lines, want header only:\n%s", len(lines), stdout)
	}

	payload := approvalCLITestPayload(t, nil)
	code, stdout, stderr = approvalCLITestRecord(t, ledgerDir, payload)
	if code != 0 {
		t.Fatalf("record exit code = %d, stderr:\n%s", code, stderr)
	}
	for _, want := range []string{"recorded approval", "event_id=apv-", "ts=20"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("record output missing %q:\n%s", want, stdout)
		}
	}

	code, stdout, stderr = approvalCLITestCapture(t, "", "list", "--ledger-dir", ledgerDir)
	if code != 0 {
		t.Fatalf("text list exit code = %d, stderr:\n%s", code, stderr)
	}
	for _, want := range []string{"agy", "command", "git", "once", "unknown"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("list row missing %q:\n%s", want, stdout)
		}
	}
}
