package paddock

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hookRunTestEnv isolates every environment variable the hook run path can
// read: HERDR_*/PADDOCK_* are cleared and XDG_*/HOME point into t.TempDir(),
// so DefaultStatePath/DefaultLedgerRoot/DefaultWorkflowSources can never
// touch the developer's real state. It returns the isolated root.
func hookRunTestEnv(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HERDR_PANE_ID", "")
	t.Setenv("PADDOCK_RUN_ID", "")
	t.Setenv("PADDOCK_STATE_FILE", filepath.Join(tmp, "state.json"))
	t.Setenv("PADDOCK_LEDGER_DIR", filepath.Join(tmp, "ledger"))
	t.Setenv("PADDOCK_WORKFLOWS_DIR", filepath.Join(tmp, "workflows"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "xdg-state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "xdg-config"))
	t.Setenv("HOME", filepath.Join(tmp, "home"))
	for _, dir := range []string{"ledger", "workflows", "xdg-state", "xdg-config", "home"} {
		if err := os.MkdirAll(filepath.Join(tmp, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return tmp
}

// hookRunTestWriteState marshals byPane entries into a state.json fixture.
func hookRunTestWriteState(t *testing.T, byPane map[string]RoleMeta) string {
	t.Helper()
	data, err := json.Marshal(State{ByPaneID: byPane})
	if err != nil {
		t.Fatal(err)
	}
	return writeContextState(t, string(data))
}

// hookRunTestFetch returns a FetchSnapshot stub resolving paneID to terminalID.
func hookRunTestFetch(paneID, terminalID string) func(context.Context) (Snapshot, error) {
	return func(context.Context) (Snapshot, error) {
		return contextSnapshot(paneID, terminalID), nil
	}
}

// hookRunTestNoFetch returns a FetchSnapshot stub that fails the test when
// called, for paths that must classify before any snapshot fetch.
func hookRunTestNoFetch(t *testing.T) func(context.Context) (Snapshot, error) {
	t.Helper()
	return func(context.Context) (Snapshot, error) {
		t.Error("FetchSnapshot called unexpectedly")
		return Snapshot{}, errors.New("unexpected FetchSnapshot call")
	}
}

// hookRunTestWriteVerdict records a fleet pass verdict for runID on sha in
// repo's ledger dir. provenance is "verified" or "asserted".
func hookRunTestWriteVerdict(t *testing.T, repo, ledgerDir, runID, eventID, role, sha, provenance string) {
	t.Helper()
	repoKey := gateCheckTestRepoKey(t, repo)
	ev := gateCheckTestVerdict(eventID, gateTestTS1, role, "pass", "", sha)
	ev.RunID = runID
	ev.Provenance = provenance
	gateCheckTestWriteEvent(t, ledgerDir, repoKey, runID, ev)
}

// hookRunTestStdin renders pre-push stdin lines.
func hookRunTestStdin(lines ...string) io.Reader {
	return strings.NewReader(strings.Join(lines, "\n") + "\n")
}

// hookRunTestRefLine renders one non-deletion pre-push stdin line pushing
// localSHA to refs/heads/topic.
func hookRunTestRefLine(localSHA string) string {
	return "refs/heads/topic " + localSHA + " refs/heads/topic 0000000000000000000000000000000000000000"
}

// hookRunTestFailReader fails if Read is ever called, proving pass-through
// paths never touch stdin.
type hookRunTestFailReader struct{}

func (hookRunTestFailReader) Read([]byte) (int, error) {
	return 0, errors.New("stdin must not be read on pass-through")
}

func TestHookRunParsePrePushRefs(t *testing.T) {
	t.Run("empty input", func(t *testing.T) {
		refs, err := ParsePrePushRefs(strings.NewReader(""))
		if err != nil {
			t.Fatalf("ParsePrePushRefs failed: %v", err)
		}
		if len(refs) != 0 {
			t.Fatalf("refs = %v, want none", refs)
		}
	})
	t.Run("nil reader", func(t *testing.T) {
		refs, err := ParsePrePushRefs(nil)
		if err != nil {
			t.Fatalf("ParsePrePushRefs failed: %v", err)
		}
		if len(refs) != 0 {
			t.Fatalf("refs = %v, want none", refs)
		}
	})
	t.Run("blank lines skipped", func(t *testing.T) {
		refs, err := ParsePrePushRefs(strings.NewReader("\n   \n\t\n"))
		if err != nil {
			t.Fatalf("ParsePrePushRefs failed: %v", err)
		}
		if len(refs) != 0 {
			t.Fatalf("refs = %v, want none", refs)
		}
	})
	t.Run("valid lines", func(t *testing.T) {
		in := "refs/heads/a " + strings.Repeat("a", 40) + " refs/heads/a " + strings.Repeat("0", 40) + "\n" +
			"refs/heads/b " + strings.Repeat("b", 64) + " refs/heads/b " + strings.Repeat("0", 64) + "\n"
		refs, err := ParsePrePushRefs(strings.NewReader(in))
		if err != nil {
			t.Fatalf("ParsePrePushRefs failed: %v", err)
		}
		if len(refs) != 2 {
			t.Fatalf("refs = %v, want 2", refs)
		}
		want := HookPushRef{
			LocalRef:  "refs/heads/a",
			LocalSHA:  strings.Repeat("a", 40),
			RemoteRef: "refs/heads/a",
			RemoteSHA: strings.Repeat("0", 40),
		}
		if refs[0] != want {
			t.Fatalf("refs[0] = %+v, want %+v", refs[0], want)
		}
	})
	t.Run("reflog-style local ref preserved", func(t *testing.T) {
		sha := strings.Repeat("a", 40)
		zero := strings.Repeat("0", 40)
		refs, err := ParsePrePushRefs(strings.NewReader("HEAD@{1 day ago} " + sha + " refs/heads/a " + zero + "\n"))
		if err != nil {
			t.Fatalf("ParsePrePushRefs failed: %v", err)
		}
		if len(refs) != 1 {
			t.Fatalf("refs = %+v, want 1", refs)
		}
		if refs[0].LocalRef != "HEAD@{1 day ago}" {
			t.Fatalf("LocalRef = %q, want reflog-style name preserved verbatim", refs[0].LocalRef)
		}
		if refs[0].LocalSHA != sha || refs[0].RemoteRef != "refs/heads/a" || refs[0].RemoteSHA != zero {
			t.Fatalf("refs[0] = %+v, want sha/ref fields peeled from the right", refs[0])
		}
	})
	t.Run("unicode whitespace inside local ref preserved", func(t *testing.T) {
		sha := strings.Repeat("a", 40)
		zero := strings.Repeat("0", 40)
		// U+00A0 is a Unicode space that strings.Fields would split on; the
		// ASCII-space right-peel must keep it inside LocalRef.
		localRef := "refs/heads/a\u00a0b"
		refs, err := ParsePrePushRefs(strings.NewReader(localRef + " " + sha + " refs/heads/a " + zero + "\n"))
		if err != nil {
			t.Fatalf("ParsePrePushRefs failed: %v", err)
		}
		if len(refs) != 1 || refs[0].LocalRef != localRef {
			t.Fatalf("refs = %+v, want LocalRef %q preserved", refs, localRef)
		}
	})
	t.Run("extra ASCII spaces fold into local ref", func(t *testing.T) {
		sha := strings.Repeat("a", 40)
		zero := strings.Repeat("0", 40)
		// Everything left of the last three space-separated tokens is the
		// local ref, preserved verbatim (including extra/leading spaces).
		for _, tc := range []struct{ line, want string }{
			{"refs/heads/a  " + sha + " refs/heads/a " + zero, "refs/heads/a "},
			{"  refs/heads/a " + sha + " refs/heads/a " + zero, "  refs/heads/a"},
			{"a b c d e", "a b"},
		} {
			refs, err := ParsePrePushRefs(strings.NewReader(tc.line + "\n"))
			if err != nil {
				t.Fatalf("ParsePrePushRefs(%q) failed: %v", tc.line, err)
			}
			if len(refs) != 1 || refs[0].LocalRef != tc.want {
				t.Fatalf("ParsePrePushRefs(%q) = %+v, want LocalRef %q", tc.line, refs, tc.want)
			}
		}
	})
	t.Run("malformed lines fail closed", func(t *testing.T) {
		sha := strings.Repeat("a", 40)
		zero := strings.Repeat("0", 40)
		for _, in := range []string{
			"refs/heads/a " + sha + "\n",                             // 2 fields
			"refs/heads/a " + sha + " refs/heads/a\n",                // 3 fields
			"a\tb\tc\td\n",                                            // tabs are not separators
			"refs/heads/a\t" + sha + " refs/heads/a " + zero + "\n",   // tab inside local ref
			"refs/heads/a " + sha + " refs/heads/a " + zero + " \n",   // trailing space -> empty remote sha
			" " + sha + " refs/heads/a " + zero + "\n",                // empty local ref
			"   " + sha + " refs/heads/a " + zero + "\n",              // whitespace-only local ref
		} {
			if _, err := ParsePrePushRefs(strings.NewReader(in)); err == nil {
				t.Fatalf("ParsePrePushRefs(%q) expected error", in)
			}
		}
	})
	t.Run("error names line number", func(t *testing.T) {
		good := "refs/heads/a " + strings.Repeat("a", 40) + " refs/heads/a " + strings.Repeat("0", 40) + "\n"
		_, err := ParsePrePushRefs(strings.NewReader(good + "bad line\n"))
		if err == nil || !strings.Contains(err.Error(), "line 2") {
			t.Fatalf("error %v must name line 2", err)
		}
	})
}

func TestHookRunResolveContextOutsideHerdr(t *testing.T) {
	hookRunTestEnv(t)
	statePath := hookRunTestWriteState(t, map[string]RoleMeta{
		"w1:p1": {Role: "coder", RunID: "run-1", TerminalID: "term-1"},
	})
	for _, tc := range []struct {
		name     string
		herdrEnv string
		paneID   string
		envRunID string
		want     HookRunContext
	}{
		{"no env, no pane, no run", "", "", "", HookRunContext{}},
		{"HERDR_ENV=0", "0", "w1:p1", "", HookRunContext{}},
		{"env run only", "", "", "run-9", HookRunContext{Active: true, RunID: "run-9"}},
		{"env run with pane id", "", "w1:p1", "run-9", HookRunContext{Active: true, RunID: "run-9"}},
		{"HERDR_ENV=1 empty pane no run", "1", "", "", HookRunContext{}},
		{"HERDR_ENV=1 empty pane env run", "1", "", "run-9", HookRunContext{Active: true, RunID: "run-9"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
				HerdrEnv:      tc.herdrEnv,
				PaneID:        tc.paneID,
				EnvRunID:      tc.envRunID,
				StatePath:     statePath,
				FetchSnapshot: hookRunTestNoFetch(t),
			})
			if err != nil {
				t.Fatalf("ResolveHookRunContext failed: %v", err)
			}
			if got != tc.want {
				t.Fatalf("HookRunContext = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestHookRunResolveContextUntrackedPane(t *testing.T) {
	hookRunTestEnv(t)
	t.Run("missing state file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.json")
		for _, envRun := range []string{"", "run-9"} {
			got, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
				HerdrEnv:      "1",
				PaneID:        "w1:p1",
				EnvRunID:      envRun,
				StatePath:     path,
				FetchSnapshot: hookRunTestNoFetch(t),
			})
			if err != nil {
				t.Fatalf("envRunID %q: unexpected error: %v", envRun, err)
			}
			want := HookRunContext{}
			if envRun != "" {
				want = HookRunContext{Active: true, RunID: envRun}
			}
			if got != want {
				t.Fatalf("envRunID %q: HookRunContext = %+v, want %+v", envRun, got, want)
			}
		}
	})
	t.Run("agent-name entry ignored", func(t *testing.T) {
		path := writeContextState(t, `{"by_agent_name": {"w1:p1": {"role": "coder", "run_id": "run-1", "terminal_id": "term-1"}}}`)
		got, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv:      "1",
			PaneID:        "w1:p1",
			EnvRunID:      "",
			StatePath:     path,
			FetchSnapshot: hookRunTestNoFetch(t),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Active {
			t.Fatalf("HookRunContext = %+v, want pass-through", got)
		}
	})
	t.Run("different pane tracked", func(t *testing.T) {
		path := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p9": {Role: "coder", RunID: "run-1", TerminalID: "term-9"},
		})
		got, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv:      "1",
			PaneID:        "w1:p1",
			EnvRunID:      "run-9",
			StatePath:     path,
			FetchSnapshot: hookRunTestNoFetch(t),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := (HookRunContext{Active: true, RunID: "run-9"}); got != want {
			t.Fatalf("HookRunContext = %+v, want %+v", got, want)
		}
	})
	t.Run("state path falls back to PADDOCK_STATE_FILE", func(t *testing.T) {
		tmp := hookRunTestEnv(t)
		envPath := filepath.Join(tmp, "env-state.json")
		if err := os.WriteFile(envPath, []byte(`{"by_pane_id": {"w1:p1": {"role": "coder", "run_id": "run-1", "terminal_id": "term-1"}}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PADDOCK_STATE_FILE", envPath)
		t.Setenv("HERDR_ENV", "1")
		got, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv:      "1",
			PaneID:        "w1:p1",
			EnvRunID:      "",
			FetchSnapshot: hookRunTestFetch("w1:p1", "term-1"),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := (HookRunContext{Active: true, RunID: "run-1"}); got != want {
			t.Fatalf("HookRunContext = %+v, want %+v", got, want)
		}
	})
}

func TestHookRunResolveContextEmptyStatePath(t *testing.T) {
	hookRunTestEnv(t)
	// With HERDR_ENV=1 and a pane id, every state-path source must be
	// unresolvable for this test: PADDOCK_STATE_FILE and XDG_STATE_HOME are
	// emptied and HOME is cleared so os.UserHomeDir fails. LoadState("")
	// would silently pass through, so resolution must fail closed instead.
	t.Setenv("PADDOCK_STATE_FILE", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "")
	if got := DefaultStatePath(); got != "" {
		t.Fatalf("DefaultStatePath() = %q, want empty for this fixture", got)
	}
	for _, envRun := range []string{"", "run-9"} {
		_, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv:      "1",
			PaneID:        "w1:p1",
			EnvRunID:      envRun,
			StatePath:     "",
			FetchSnapshot: hookRunTestNoFetch(t),
		})
		if err == nil {
			t.Fatalf("envRunID %q: expected fail-closed error for unresolvable state path", envRun)
		}
	}
}

func TestHookRunResolveContextEmptyRecordedRunID(t *testing.T) {
	hookRunTestEnv(t)
	// A human pane labelled only via `pdk role set` has an empty recorded
	// run_id; the empty run_id must be classified BEFORE anchor verification
	// or any snapshot fetch, even when a valid terminal_id anchor exists.
	for _, tc := range []struct {
		name string
		meta RoleMeta
	}{
		{"role only, no anchor", RoleMeta{Role: "reviewer"}},
		{"role with anchor, no run_id", RoleMeta{Role: "reviewer", TerminalID: "term-1"}},
		{"identity fields, no run_id", RoleMeta{Role: "coder", WorkItemID: "wi-1", TerminalID: "term-1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := hookRunTestWriteState(t, map[string]RoleMeta{"w1:p1": tc.meta})
			for _, envRun := range []string{"", "run-9"} {
				got, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
					HerdrEnv:      "1",
					PaneID:        "w1:p1",
					EnvRunID:      envRun,
					StatePath:     path,
					FetchSnapshot: hookRunTestNoFetch(t),
				})
				if err != nil {
					t.Fatalf("envRunID %q: unexpected error: %v", envRun, err)
				}
				want := HookRunContext{}
				if envRun != "" {
					want = HookRunContext{Active: true, RunID: envRun}
				}
				if got != want {
					t.Fatalf("envRunID %q: HookRunContext = %+v, want %+v", envRun, got, want)
				}
			}
		})
	}
}

func TestHookRunResolveContextSetRoleClearedAnchor(t *testing.T) {
	hookRunTestEnv(t)
	t.Setenv("HERDR_ENV", "1")
	// Reproduce `pdk role set` changing a run pane's role: SetRole clears the
	// terminal_id anchor while preserving run_id, so the pane fails closed.
	st := State{}
	SetRoleMeta(&st, "w1:p1", RoleMeta{
		Role: "coder", Purpose: "impl", RunID: "run-1",
		WorkItemID: "wi-1", AttemptID: "att-1", TerminalID: "term-1",
	})
	SetRole(&st, "w1:p1", RoleMeta{Role: "reviewer", Purpose: "review"})
	meta := st.ByPaneID["w1:p1"]
	if meta.RunID != "run-1" || meta.TerminalID != "" {
		t.Fatalf("SetRole fixture = %+v, want run_id preserved and terminal_id cleared", meta)
	}
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	path := writeContextState(t, string(data))
	for _, envRun := range []string{"", "run-1", "run-9"} {
		_, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv:      "1",
			PaneID:        "w1:p1",
			EnvRunID:      envRun,
			StatePath:     path,
			FetchSnapshot: hookRunTestFetch("w1:p1", "term-1"),
		})
		if err == nil {
			t.Fatalf("envRunID %q: expected fail-closed error for cleared anchor", envRun)
		}
		if !errors.Is(err, ErrPaneStale) {
			t.Fatalf("envRunID %q: error %v must wrap ErrPaneStale", envRun, err)
		}
	}
}

func TestHookRunResolveContextAnchorFailures(t *testing.T) {
	hookRunTestEnv(t)
	t.Setenv("HERDR_ENV", "1")
	t.Run("missing recorded terminal_id", func(t *testing.T) {
		path := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1"},
		})
		_, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv: "1", PaneID: "w1:p1", StatePath: path,
			FetchSnapshot: hookRunTestFetch("w1:p1", "term-live"),
		})
		if !errors.Is(err, ErrPaneStale) {
			t.Fatalf("error %v must wrap ErrPaneStale", err)
		}
	})
	t.Run("terminal_id mismatch", func(t *testing.T) {
		path := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", TerminalID: "term-old"},
		})
		_, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv: "1", PaneID: "w1:p1", StatePath: path,
			FetchSnapshot: hookRunTestFetch("w1:p1", "term-live"),
		})
		if !errors.Is(err, ErrPaneStale) {
			t.Fatalf("error %v must wrap ErrPaneStale", err)
		}
	})
	t.Run("pane absent from snapshot", func(t *testing.T) {
		path := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", TerminalID: "term-1"},
		})
		_, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv: "1", PaneID: "w1:p1", StatePath: path,
			FetchSnapshot: hookRunTestFetch("w1:p9", "term-9"),
		})
		if !errors.Is(err, ErrPaneStale) {
			t.Fatalf("error %v must wrap ErrPaneStale", err)
		}
	})
	t.Run("snapshot failure", func(t *testing.T) {
		path := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", TerminalID: "term-1"},
		})
		_, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv: "1", PaneID: "w1:p1", EnvRunID: "run-1", StatePath: path,
			FetchSnapshot: func(context.Context) (Snapshot, error) {
				return Snapshot{}, errors.New("herdr api snapshot: boom")
			},
		})
		if !errors.Is(err, ErrSnapshotFailed) {
			t.Fatalf("error %v must wrap ErrSnapshotFailed", err)
		}
	})
	t.Run("corrupt state file", func(t *testing.T) {
		path := writeContextState(t, `{not json`)
		_, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv: "1", PaneID: "w1:p1", StatePath: path,
			FetchSnapshot: hookRunTestNoFetch(t),
		})
		if err == nil {
			t.Fatal("expected corrupt-state error")
		}
	})
	t.Run("env run id does not bypass stale anchor", func(t *testing.T) {
		path := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", TerminalID: "term-old"},
		})
		_, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv: "1", PaneID: "w1:p1", EnvRunID: "run-1", StatePath: path,
			FetchSnapshot: hookRunTestFetch("w1:p1", "term-live"),
		})
		if !errors.Is(err, ErrPaneStale) {
			t.Fatalf("error %v must wrap ErrPaneStale", err)
		}
	})
}

func TestHookRunResolveContextVerified(t *testing.T) {
	hookRunTestEnv(t)
	t.Setenv("HERDR_ENV", "1")
	t.Run("run pane verifies and propagates workflow", func(t *testing.T) {
		path := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", Workflow: "issue-to-pr", TerminalID: "term-1"},
		})
		got, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv: "1", PaneID: "w1:p1", StatePath: path,
			FetchSnapshot: hookRunTestFetch("w1:p1", "term-1"),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := (HookRunContext{Active: true, RunID: "run-1", Workflow: "issue-to-pr"}); got != want {
			t.Fatalf("HookRunContext = %+v, want %+v", got, want)
		}
	})
	t.Run("PADDOCK_RUN_ID match accepted", func(t *testing.T) {
		path := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", TerminalID: "term-1"},
		})
		got, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv: "1", PaneID: "w1:p1", EnvRunID: "run-1", StatePath: path,
			FetchSnapshot: hookRunTestFetch("w1:p1", "term-1"),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := (HookRunContext{Active: true, RunID: "run-1"}); got != want {
			t.Fatalf("HookRunContext = %+v, want %+v", got, want)
		}
	})
	t.Run("PADDOCK_RUN_ID mismatch fails closed", func(t *testing.T) {
		path := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", TerminalID: "term-1"},
		})
		_, err := ResolveHookRunContext(context.Background(), HookRunContextOptions{
			HerdrEnv: "1", PaneID: "w1:p1", EnvRunID: "run-2", StatePath: path,
			FetchSnapshot: hookRunTestFetch("w1:p1", "term-1"),
		})
		if err == nil {
			t.Fatal("expected run_id mismatch error")
		}
	})
}

// hookRunTestRepoAndSHA returns a fresh git repo (objectFormat) and its HEAD SHA.
func hookRunTestRepoAndSHA(t *testing.T, objectFormat string) (string, string) {
	t.Helper()
	repo := initTestGitRepo(t, objectFormat)
	return repo, gateCheckTestHeadSHA(t, repo)
}

func TestHookRunPassThrough(t *testing.T) {
	t.Run("outside Herdr ignores stdin and cwd", func(t *testing.T) {
		hookRunTestEnv(t)
		// CWD is not a git repo and stdin is malformed: pass-through must
		// return before parsing refs, resolving the object format, or gating.
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context: HookRunContextOptions{},
			CWD:     t.TempDir(),
			Stdin:   hookRunTestFailReader{},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Active || len(res.Failed) != 0 {
			t.Fatalf("result = %+v, want pass-through", res)
		}
	})
	t.Run("untracked pane under Herdr", func(t *testing.T) {
		tmp := hookRunTestEnv(t)
		t.Setenv("HERDR_ENV", "1")
		t.Setenv("HERDR_PANE_ID", "w1:p1")
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context: HookRunContextOptions{
				HerdrEnv:  "1",
				PaneID:    "w1:p1",
				StatePath: filepath.Join(tmp, "state.json"),
			},
			CWD:   t.TempDir(),
			Stdin: hookRunTestFailReader{},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Active {
			t.Fatalf("result = %+v, want pass-through", res)
		}
	})
	t.Run("tracked pane with empty run_id under Herdr", func(t *testing.T) {
		hookRunTestEnv(t)
		t.Setenv("HERDR_ENV", "1")
		t.Setenv("HERDR_PANE_ID", "w1:p1")
		// `pdk role set` only: role recorded, no run_id, no terminal_id.
		statePath := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "reviewer", Purpose: "review"},
		})
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context: HookRunContextOptions{
				HerdrEnv:      "1",
				PaneID:        "w1:p1",
				StatePath:     statePath,
				FetchSnapshot: hookRunTestNoFetch(t),
			},
			CWD:   t.TempDir(),
			Stdin: hookRunTestFailReader{},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Active {
			t.Fatalf("result = %+v, want pass-through", res)
		}
	})
}

func TestHookRunEnvRunID(t *testing.T) {
	repo, sha := hookRunTestRepoAndSHA(t, "sha1")
	ledgerDir := t.TempDir()
	hookRunTestWriteVerdict(t, repo, ledgerDir, "run-1", "evt-1-aaaa", "reviewer", sha, "verified")

	t.Run("active run passes with verified verdict", func(t *testing.T) {
		hookRunTestEnv(t)
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: ledgerDir,
			CWD:       repo,
			Stdin:     hookRunTestStdin(hookRunTestRefLine(sha)),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.Active || res.RunID != "run-1" {
			t.Fatalf("result = %+v, want active run-1", res)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("Failed = %+v, want none", res.Failed)
		}
	})
	t.Run("empty stdin exits clean", func(t *testing.T) {
		hookRunTestEnv(t)
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: ledgerDir,
			CWD:       repo,
			Stdin:     strings.NewReader(""),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.Active || len(res.Failed) != 0 {
			t.Fatalf("result = %+v, want active pass", res)
		}
	})
	t.Run("nil stdin treated as empty", func(t *testing.T) {
		hookRunTestEnv(t)
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: ledgerDir,
			CWD:       repo,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("Failed = %+v, want none", res.Failed)
		}
	})
	t.Run("missing verdict fails gate", func(t *testing.T) {
		hookRunTestEnv(t)
		other := initTestGitRepo(t, "sha1")
		otherSHA := gateCheckTestHeadSHA(t, other)
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: ledgerDir,
			CWD:       other,
			Stdin:     hookRunTestStdin(hookRunTestRefLine(otherSHA)),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(res.Failed) != 1 || res.Failed[0].Ref.LocalSHA != otherSHA {
			t.Fatalf("Failed = %+v, want one failure for %s", res.Failed, otherSHA)
		}
		if res.Failed[0].Result.Passed {
			t.Fatal("gate result should not pass")
		}
	})
	t.Run("asserted-only verdict rejected", func(t *testing.T) {
		assertedRepo, assertedSHA := hookRunTestRepoAndSHA(t, "sha1")
		assertedLedger := t.TempDir()
		hookRunTestWriteVerdict(t, assertedRepo, assertedLedger, "run-1", "evt-1-aaaa", "reviewer", assertedSHA, "asserted")
		hookRunTestEnv(t)
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: assertedLedger,
			CWD:       assertedRepo,
			Stdin:     hookRunTestStdin(hookRunTestRefLine(assertedSHA)),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(res.Failed) != 1 {
			t.Fatalf("Failed = %+v, want asserted-only rejection", res.Failed)
		}
		if !strings.Contains(res.Failed[0].Result.Failures[0].Reason, "asserted") {
			t.Fatalf("failure reason = %q, want asserted exclusion noted", res.Failed[0].Result.Failures[0].Reason)
		}
	})
	t.Run("invalid PADDOCK_RUN_ID is ErrInvalidInput", func(t *testing.T) {
		hookRunTestEnv(t)
		_, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "not a run!"},
			LedgerDir: ledgerDir,
			CWD:       repo,
			Stdin:     hookRunTestStdin(hookRunTestRefLine(sha)),
		})
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("error %v must wrap ErrInvalidInput (exit 2 class)", err)
		}
	})
	t.Run("malformed stdin fails closed", func(t *testing.T) {
		hookRunTestEnv(t)
		_, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: ledgerDir,
			CWD:       repo,
			Stdin:     hookRunTestStdin("refs/heads/topic " + sha),
		})
		if err == nil {
			t.Fatal("expected malformed-stdin error")
		}
	})
}

func TestHookRunVerifiedPane(t *testing.T) {
	repo, sha := hookRunTestRepoAndSHA(t, "sha1")
	ledgerDir := t.TempDir()
	hookRunTestWriteVerdict(t, repo, ledgerDir, "run-1", "evt-1-aaaa", "reviewer", sha, "verified")

	newOpts := func(t *testing.T, statePath, envRunID string) HookRunOptions {
		t.Helper()
		t.Setenv("HERDR_ENV", "1")
		t.Setenv("HERDR_PANE_ID", "w1:p1")
		return HookRunOptions{
			Context: HookRunContextOptions{
				HerdrEnv:      "1",
				PaneID:        "w1:p1",
				EnvRunID:      envRunID,
				StatePath:     statePath,
				FetchSnapshot: hookRunTestFetch("w1:p1", "term-1"),
			},
			LedgerDir: ledgerDir,
			CWD:       repo,
			Stdin:     hookRunTestStdin(hookRunTestRefLine(sha)),
		}
	}

	t.Run("verified pane run passes", func(t *testing.T) {
		tmp := hookRunTestEnv(t)
		statePath := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", Workflow: "issue-to-pr", TerminalID: "term-1"},
		})
		// The isolated workflows dir exists but is empty, so the unknown
		// workflow "issue-to-pr" falls back to the reviewer:pass gate.
		opts := newOpts(t, statePath, "")
		opts.WorkflowsDir = filepath.Join(tmp, "workflows")
		res, err := RunPrePushHook(context.Background(), opts)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.Active || res.RunID != "run-1" {
			t.Fatalf("result = %+v, want active run-1", res)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("Failed = %+v, want none", res.Failed)
		}
	})
	t.Run("matching PADDOCK_RUN_ID accepted", func(t *testing.T) {
		hookRunTestEnv(t)
		statePath := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", TerminalID: "term-1"},
		})
		res, err := RunPrePushHook(context.Background(), newOpts(t, statePath, "run-1"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("Failed = %+v, want none", res.Failed)
		}
	})
	t.Run("mismatched PADDOCK_RUN_ID fails closed", func(t *testing.T) {
		hookRunTestEnv(t)
		statePath := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", TerminalID: "term-1"},
		})
		_, err := RunPrePushHook(context.Background(), newOpts(t, statePath, "run-2"))
		if err == nil {
			t.Fatal("expected run_id mismatch error")
		}
	})
	t.Run("SetRole-cleared anchor fails closed", func(t *testing.T) {
		hookRunTestEnv(t)
		st := State{}
		SetRoleMeta(&st, "w1:p1", RoleMeta{Role: "coder", RunID: "run-1", TerminalID: "term-1"})
		SetRole(&st, "w1:p1", RoleMeta{Role: "reviewer"})
		data, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		statePath := writeContextState(t, string(data))
		_, err = RunPrePushHook(context.Background(), newOpts(t, statePath, ""))
		if !errors.Is(err, ErrPaneStale) {
			t.Fatalf("error %v must wrap ErrPaneStale", err)
		}
	})
	t.Run("snapshot failure fails closed", func(t *testing.T) {
		hookRunTestEnv(t)
		statePath := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", TerminalID: "term-1"},
		})
		opts := newOpts(t, statePath, "")
		opts.Context.FetchSnapshot = func(context.Context) (Snapshot, error) {
			return Snapshot{}, errors.New("herdr api snapshot: boom")
		}
		_, err := RunPrePushHook(context.Background(), opts)
		if !errors.Is(err, ErrSnapshotFailed) {
			t.Fatalf("error %v must wrap ErrSnapshotFailed", err)
		}
	})
	t.Run("corrupt state fails closed", func(t *testing.T) {
		hookRunTestEnv(t)
		statePath := writeContextState(t, `{not json`)
		_, err := RunPrePushHook(context.Background(), newOpts(t, statePath, ""))
		if err == nil {
			t.Fatal("expected corrupt-state error")
		}
	})
}

func TestHookRunDeletions(t *testing.T) {
	t.Run("sha1 zero sha skipped", func(t *testing.T) {
		repo, sha := hookRunTestRepoAndSHA(t, "sha1")
		ledgerDir := t.TempDir()
		hookRunTestWriteVerdict(t, repo, ledgerDir, "run-1", "evt-1-aaaa", "reviewer", sha, "verified")
		hookRunTestEnv(t)
		zero := strings.Repeat("0", 40)
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: ledgerDir,
			CWD:       repo,
			Stdin: hookRunTestStdin(
				"refs/heads/old "+zero+" refs/heads/old "+sha,
				hookRunTestRefLine(sha),
			),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("Failed = %+v, want deletion skipped and tip passed", res.Failed)
		}
	})
	t.Run("sha256 zero sha skipped", func(t *testing.T) {
		repo, sha := hookRunTestRepoAndSHA(t, "sha256")
		if len(sha) != 64 {
			t.Fatalf("sha256 repo HEAD = %q, want 64 hex chars", sha)
		}
		ledgerDir := t.TempDir()
		hookRunTestWriteVerdict(t, repo, ledgerDir, "run-1", "evt-1-aaaa", "reviewer", sha, "verified")
		hookRunTestEnv(t)
		zero := strings.Repeat("0", 64)
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: ledgerDir,
			CWD:       repo,
			Stdin: hookRunTestStdin(
				"refs/heads/old "+zero+" refs/heads/old "+sha,
				hookRunTestRefLine(sha),
			),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("Failed = %+v, want deletion skipped and tip passed", res.Failed)
		}
	})
	t.Run("deletion-only push passes without ledger", func(t *testing.T) {
		repo, _ := hookRunTestRepoAndSHA(t, "sha1")
		hookRunTestEnv(t)
		zero := strings.Repeat("0", 40)
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: filepath.Join(t.TempDir(), "empty-ledger"),
			CWD:       repo,
			Stdin:     hookRunTestStdin("refs/heads/old " + zero + " refs/heads/old " + strings.Repeat("1", 40)),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.Active || len(res.Failed) != 0 {
			t.Fatalf("result = %+v, want active pass with no gate eval", res)
		}
	})
}

func TestHookRunWorkflowGate(t *testing.T) {
	repo, sha := hookRunTestRepoAndSHA(t, "sha1")
	ledgerDir := t.TempDir()

	verifiedOpts := func(t *testing.T, statePath, workflowsDir string) HookRunOptions {
		t.Helper()
		t.Setenv("HERDR_ENV", "1")
		t.Setenv("HERDR_PANE_ID", "w1:p1")
		return HookRunOptions{
			Context: HookRunContextOptions{
				HerdrEnv:      "1",
				PaneID:        "w1:p1",
				StatePath:     statePath,
				FetchSnapshot: hookRunTestFetch("w1:p1", "term-1"),
			},
			LedgerDir:    ledgerDir,
			WorkflowsDir: workflowsDir,
			CWD:          repo,
			Stdin:        hookRunTestStdin(hookRunTestRefLine(sha)),
		}
	}

	t.Run("declared gate_push enforced", func(t *testing.T) {
		hookRunTestWriteVerdict(t, repo, ledgerDir, "run-1", "evt-1-aaaa", "reviewer", sha, "verified")
		workflowsDir := t.TempDir()
		gateCheckTestWriteWorkflow(t, workflowsDir, "gated", `gate_push = ["reviewer:pass", "tech-lead:pass"]`)
		hookRunTestEnv(t)
		statePath := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", Workflow: "gated", TerminalID: "term-1"},
		})
		res, err := RunPrePushHook(context.Background(), verifiedOpts(t, statePath, workflowsDir))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Workflow != "gated" || res.Gate != "push" {
			t.Fatalf("result workflow/gate = %q/%q, want gated/push", res.Workflow, res.Gate)
		}
		// reviewer:pass alone is not enough: tech-lead:pass is also required.
		if len(res.Failed) != 1 {
			t.Fatalf("Failed = %+v, want gate_push failure", res.Failed)
		}
	})
	t.Run("gate_push satisfied passes", func(t *testing.T) {
		// Fresh ledger dir so this subtest is independent of the previous one.
		localLedger := t.TempDir()
		hookRunTestWriteVerdict(t, repo, localLedger, "run-1", "evt-1-aaaa", "reviewer", sha, "verified")
		hookRunTestWriteVerdict(t, repo, localLedger, "run-1", "evt-2-bbbb", "tech-lead", sha, "verified")
		workflowsDir := t.TempDir()
		gateCheckTestWriteWorkflow(t, workflowsDir, "gated", `gate_push = ["reviewer:pass", "tech-lead:pass"]`)
		hookRunTestEnv(t)
		statePath := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", Workflow: "gated", TerminalID: "term-1"},
		})
		opts := verifiedOpts(t, statePath, workflowsDir)
		opts.LedgerDir = localLedger
		res, err := RunPrePushHook(context.Background(), opts)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Workflow != "gated" || res.Gate != "push" {
			t.Fatalf("result workflow/gate = %q/%q, want gated/push", res.Workflow, res.Gate)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("Failed = %+v, want none", res.Failed)
		}
	})
	t.Run("workflow without gate_push falls back to reviewer:pass", func(t *testing.T) {
		localLedger := t.TempDir()
		hookRunTestWriteVerdict(t, repo, localLedger, "run-1", "evt-1-aaaa", "reviewer", sha, "verified")
		workflowsDir := t.TempDir()
		gateCheckTestWriteWorkflow(t, workflowsDir, "ungated")
		hookRunTestEnv(t)
		statePath := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", Workflow: "ungated", TerminalID: "term-1"},
		})
		opts := verifiedOpts(t, statePath, workflowsDir)
		opts.LedgerDir = localLedger
		res, err := RunPrePushHook(context.Background(), opts)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Workflow != "" || res.Gate != "" {
			t.Fatalf("result workflow/gate = %q/%q, want fallback", res.Workflow, res.Gate)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("Failed = %+v, want reviewer:pass fallback pass", res.Failed)
		}
	})
	t.Run("unknown workflow falls back to reviewer:pass", func(t *testing.T) {
		localLedger := t.TempDir()
		hookRunTestWriteVerdict(t, repo, localLedger, "run-1", "evt-1-aaaa", "reviewer", sha, "verified")
		workflowsDir := t.TempDir()
		hookRunTestEnv(t)
		statePath := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", Workflow: "ghost", TerminalID: "term-1"},
		})
		opts := verifiedOpts(t, statePath, workflowsDir)
		opts.LedgerDir = localLedger
		res, err := RunPrePushHook(context.Background(), opts)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Workflow != "" || res.Gate != "" {
			t.Fatalf("result workflow/gate = %q/%q, want fallback", res.Workflow, res.Gate)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("Failed = %+v, want reviewer:pass fallback pass", res.Failed)
		}
	})
	t.Run("corrupt workflows dir fails closed", func(t *testing.T) {
		localLedger := t.TempDir()
		hookRunTestWriteVerdict(t, repo, localLedger, "run-1", "evt-1-aaaa", "reviewer", sha, "verified")
		workflowsDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(workflowsDir, "bad.md"), []byte("+++\nname = \"bad\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		hookRunTestEnv(t)
		statePath := hookRunTestWriteState(t, map[string]RoleMeta{
			"w1:p1": {Role: "coder", RunID: "run-1", Workflow: "gated", TerminalID: "term-1"},
		})
		opts := verifiedOpts(t, statePath, workflowsDir)
		opts.LedgerDir = localLedger
		_, err := RunPrePushHook(context.Background(), opts)
		if err == nil {
			t.Fatal("expected workflow parse error")
		}
	})
}

func TestHookRunMultiRef(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	gitRun(t, repo, "commit", "--allow-empty", "-m", "second")
	shaOld := gateCheckTestHeadSHA(t, repo)
	gitRun(t, repo, "commit", "--allow-empty", "-m", "third")
	shaNew := gateCheckTestHeadSHA(t, repo)
	if shaOld == shaNew {
		t.Fatal("expected distinct commit SHAs")
	}
	ledgerDir := t.TempDir()
	// Only the older commit holds a verified pass; the newer tip does not.
	hookRunTestWriteVerdict(t, repo, ledgerDir, "run-1", "evt-1-aaaa", "reviewer", shaOld, "verified")
	hookRunTestEnv(t)

	res, err := RunPrePushHook(context.Background(), HookRunOptions{
		Context:   HookRunContextOptions{EnvRunID: "run-1"},
		LedgerDir: ledgerDir,
		CWD:       repo,
		Stdin: hookRunTestStdin(
			"refs/heads/old "+shaOld+" refs/heads/old "+strings.Repeat("0", 40),
			"refs/heads/new "+shaNew+" refs/heads/new "+strings.Repeat("0", 40),
		),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Failed) != 1 {
		t.Fatalf("Failed = %+v, want exactly one failing ref", res.Failed)
	}
	if res.Failed[0].Ref.LocalSHA != shaNew {
		t.Fatalf("Failed[0] sha = %s, want unreviewed tip %s", res.Failed[0].Ref.LocalSHA, shaNew)
	}
}

func TestHookRunIntermediateCommitUnreviewed(t *testing.T) {
	// The gate evaluates only each pushed ref's tip SHA: ancestor commits
	// without verdicts never enter the decision.
	repo := initTestGitRepo(t, "sha1")
	gitRun(t, repo, "commit", "--allow-empty", "-m", "wip")
	tip := gateCheckTestHeadSHA(t, repo)
	ancestor := gitRun(t, repo, "rev-parse", "HEAD^")
	if ancestor == tip {
		t.Fatal("expected distinct tip and ancestor SHAs")
	}
	ledgerDir := t.TempDir()
	hookRunTestWriteVerdict(t, repo, ledgerDir, "run-1", "evt-1-aaaa", "reviewer", tip, "verified")
	hookRunTestEnv(t)

	res, err := RunPrePushHook(context.Background(), HookRunOptions{
		Context:   HookRunContextOptions{EnvRunID: "run-1"},
		LedgerDir: ledgerDir,
		CWD:       repo,
		Stdin:     hookRunTestStdin(hookRunTestRefLine(tip)),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Failed) != 0 {
		t.Fatalf("Failed = %+v, want pass on reviewed tip despite unreviewed ancestor", res.Failed)
	}
}

func TestHookRunAnnotatedTag(t *testing.T) {
	// git reports the local SHA of an annotated tag push as the tag object
	// ID, not a commit; RunPrePushHook must peel it via <sha>^{commit}
	// before CheckGate or the prefix match fails spuriously.
	newTag := func(t *testing.T, repo, name, target string) string {
		t.Helper()
		gitRun(t, repo, "tag", "-a", name, "-m", "release "+name, target)
		return gitRun(t, repo, "rev-parse", "refs/tags/"+name+"^{tag}")
	}
	tagLine := func(localRef, tagSHA string) string {
		zero := strings.Repeat("0", 40)
		return localRef + " " + tagSHA + " " + localRef + " " + zero
	}

	t.Run("reviewed commit tag passes", func(t *testing.T) {
		repo, sha := hookRunTestRepoAndSHA(t, "sha1")
		tagSHA := newTag(t, repo, "v-good", sha)
		if tagSHA == sha {
			t.Fatal("annotated tag object SHA equals commit SHA; fixture is not annotated")
		}
		ledgerDir := t.TempDir()
		hookRunTestWriteVerdict(t, repo, ledgerDir, "run-1", "evt-1-aaaa", "reviewer", sha, "verified")
		hookRunTestEnv(t)
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: ledgerDir,
			CWD:       repo,
			Stdin:     hookRunTestStdin(tagLine("refs/tags/v-good", tagSHA)),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("Failed = %+v, want annotated tag on reviewed commit to pass", res.Failed)
		}
	})
	t.Run("unreviewed commit tag blocks", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		sha := gateCheckTestHeadSHA(t, repo)
		gitRun(t, repo, "commit", "--allow-empty", "-m", "unreviewed")
		unreviewed := gateCheckTestHeadSHA(t, repo)
		tagSHA := newTag(t, repo, "v-bad", unreviewed)
		ledgerDir := t.TempDir()
		// Only the older commit holds a verdict; the tag peels to the tip.
		hookRunTestWriteVerdict(t, repo, ledgerDir, "run-1", "evt-1-aaaa", "reviewer", sha, "verified")
		hookRunTestEnv(t)
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: ledgerDir,
			CWD:       repo,
			Stdin:     hookRunTestStdin(tagLine("refs/tags/v-bad", tagSHA)),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(res.Failed) != 1 {
			t.Fatalf("Failed = %+v, want one failure for unreviewed tag target", res.Failed)
		}
		f := res.Failed[0]
		if f.Ref.LocalSHA != tagSHA {
			t.Fatalf("Failed[0].Ref.LocalSHA = %s, want pushed tag object %s", f.Ref.LocalSHA, tagSHA)
		}
		if f.Result.CommitSHA != unreviewed {
			t.Fatalf("Failed[0].Result.CommitSHA = %s, want peeled commit %s", f.Result.CommitSHA, unreviewed)
		}
	})
	t.Run("sha256 annotated tag passes", func(t *testing.T) {
		repo, sha := hookRunTestRepoAndSHA(t, "sha256")
		if len(sha) != 64 {
			t.Fatalf("sha256 repo HEAD = %q, want 64 hex chars", sha)
		}
		tagSHA := newTag(t, repo, "v256", sha)
		ledgerDir := t.TempDir()
		hookRunTestWriteVerdict(t, repo, ledgerDir, "run-1", "evt-1-aaaa", "reviewer", sha, "verified")
		hookRunTestEnv(t)
		zero := strings.Repeat("0", 64)
		res, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: ledgerDir,
			CWD:       repo,
			Stdin:     hookRunTestStdin("refs/tags/v256 " + tagSHA + " refs/tags/v256 " + zero),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("Failed = %+v, want sha256 annotated tag to pass", res.Failed)
		}
	})
	t.Run("non-commit object fails closed", func(t *testing.T) {
		repo, _ := hookRunTestRepoAndSHA(t, "sha1")
		// A blob has no commit to peel to; rev-parse <sha>^{commit} fails.
		if err := os.WriteFile(filepath.Join(repo, "blob.txt"), []byte("not a commit\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		blob := gitRun(t, repo, "hash-object", "-w", "blob.txt")
		hookRunTestEnv(t)
		_, err := RunPrePushHook(context.Background(), HookRunOptions{
			Context:   HookRunContextOptions{EnvRunID: "run-1"},
			LedgerDir: t.TempDir(),
			CWD:       repo,
			Stdin:     hookRunTestStdin(tagLine("refs/heads/blob", blob)),
		})
		if err == nil {
			t.Fatal("expected error peeling non-commit object")
		}
	})
}
