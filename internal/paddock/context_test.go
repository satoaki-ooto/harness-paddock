package paddock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeContextState(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func contextSnapshot(paneID, terminalID string) Snapshot {
	return Snapshot{Panes: []Pane{{PaneID: paneID, TerminalID: terminalID}}}
}

func failFetch(t *testing.T) func(context.Context) (Snapshot, error) {
	t.Helper()
	return func(context.Context) (Snapshot, error) {
		t.Error("fetchSnapshot called unexpectedly")
		return Snapshot{}, errors.New("unexpected fetchSnapshot call")
	}
}

func TestResolvePaneContextSuccess(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	stateJSON := `{"by_pane_id": {"w1:p1": {
		"role": "coder", "purpose": "impl", "workflow": "issue-to-pr", "slot": "coder",
		"run_id": "run-1", "wi_id": "wi-1", "attempt_id": "att-1",
		"parent_run": "run-0", "ref": "gh:o/r#1", "mode": "fleet",
		"terminal_id": "term-live-1"
	}}}`
	path := writeContextState(t, stateJSON)
	calls := 0
	fetch := func(context.Context) (Snapshot, error) {
		calls++
		return contextSnapshot("w1:p1", "term-live-1"), nil
	}
	pc, err := ResolvePaneContext(context.Background(), path, "w1:p1", fetch)
	if err != nil {
		t.Fatalf("ResolvePaneContext failed: %v", err)
	}
	if calls != 1 {
		t.Fatalf("fetchSnapshot called %d times, want 1", calls)
	}
	want := PaneContext{
		PaneID: "w1:p1", Role: "coder", Purpose: "impl",
		Workflow: "issue-to-pr", Slot: "coder",
		RunID: "run-1", WorkItemID: "wi-1", AttemptID: "att-1",
		ParentRun: "run-0", Ref: "gh:o/r#1", Mode: "fleet",
	}
	if pc != want {
		t.Fatalf("PaneContext = %+v, want %+v", pc, want)
	}
}

func TestResolvePaneContextMinimalEntry(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	path := writeContextState(t, `{"by_pane_id": {"w1:p2": {"role": "reviewer", "terminal_id": "term-2"}}}`)
	pc, err := ResolvePaneContext(context.Background(), path, "w1:p2",
		func(context.Context) (Snapshot, error) { return contextSnapshot("w1:p2", "term-2"), nil })
	if err != nil {
		t.Fatalf("ResolvePaneContext failed: %v", err)
	}
	if pc != (PaneContext{PaneID: "w1:p2", Role: "reviewer"}) {
		t.Fatalf("PaneContext = %+v, want pane_id+role only", pc)
	}
}

func TestResolvePaneContextOutsideHerdr(t *testing.T) {
	path := writeContextState(t, `{"by_pane_id": {"w1:p1": {"role": "coder", "terminal_id": "term-1"}}}`)
	for _, env := range []string{"", "0"} {
		t.Run("HERDR_ENV="+env, func(t *testing.T) {
			t.Setenv("HERDR_ENV", env)
			_, err := ResolvePaneContext(context.Background(), path, "w1:p1", failFetch(t))
			if err == nil {
				t.Fatal("expected error outside Herdr")
			}
			if !strings.Contains(err.Error(), "HERDR_ENV") {
				t.Fatalf("error %q must mention HERDR_ENV", err)
			}
			if !strings.Contains(err.Error(), path) {
				t.Fatalf("error %q must name consulted state path %s", err, path)
			}
			if !errors.Is(err, ErrOutsideHerdr) {
				t.Fatalf("error %q must wrap ErrOutsideHerdr", err)
			}
		})
	}
}

func TestResolvePaneContextEmptyPaneID(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	path := writeContextState(t, `{}`)
	_, err := ResolvePaneContext(context.Background(), path, "", failFetch(t))
	if err == nil {
		t.Fatal("expected error for empty pane ID")
	}
	if !strings.Contains(err.Error(), "HERDR_PANE_ID") {
		t.Fatalf("error %q must mention HERDR_PANE_ID", err)
	}
	if !strings.Contains(err.Error(), path) {
		t.Fatalf("error %q must name consulted state path %s", err, path)
	}
	if !errors.Is(err, ErrEmptyPaneID) {
		t.Fatalf("error %q must wrap ErrEmptyPaneID", err)
	}
}

func TestResolvePaneContextUntrackedPane(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	t.Run("missing state file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.json")
		_, err := ResolvePaneContext(context.Background(), path, "w1:p1", failFetch(t))
		if err == nil {
			t.Fatal("expected error for untracked pane")
		}
		if !strings.Contains(err.Error(), path) {
			t.Fatalf("error %q must name consulted state path %s", err, path)
		}
		if !errors.Is(err, ErrPaneUntracked) {
			t.Fatalf("error %q must wrap ErrPaneUntracked", err)
		}
	})
	t.Run("agent-name entry ignored", func(t *testing.T) {
		path := writeContextState(t, `{"by_agent_name": {"w1:p1": {"role": "coder", "terminal_id": "term-1"}}}`)
		_, err := ResolvePaneContext(context.Background(), path, "w1:p1", failFetch(t))
		if err == nil {
			t.Fatal("expected error: ByAgentName must be ignored")
		}
		if !strings.Contains(err.Error(), "pane ID only") {
			t.Fatalf("error %q should explain pane-ID-only lookup", err)
		}
		if !errors.Is(err, ErrPaneUntracked) {
			t.Fatalf("error %q must wrap ErrPaneUntracked", err)
		}
	})
	t.Run("different pane tracked", func(t *testing.T) {
		path := writeContextState(t, `{"by_pane_id": {"w1:p9": {"role": "coder", "terminal_id": "term-9"}}}`)
		_, err := ResolvePaneContext(context.Background(), path, "w1:p1", failFetch(t))
		if err == nil {
			t.Fatal("expected error for untracked pane")
		}
		if !strings.Contains(err.Error(), path) {
			t.Fatalf("error %q must name consulted state path %s", err, path)
		}
		if !errors.Is(err, ErrPaneUntracked) {
			t.Fatalf("error %q must wrap ErrPaneUntracked", err)
		}
	})
}

func TestResolvePaneContextMalformedState(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	path := writeContextState(t, `{not json`)
	_, err := ResolvePaneContext(context.Background(), path, "w1:p1", failFetch(t))
	if err == nil {
		t.Fatal("expected parse error")
	}
	if !strings.Contains(err.Error(), path) {
		t.Fatalf("error %q must name consulted state path %s", err, path)
	}
}

func TestResolvePaneContextSnapshotError(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	path := writeContextState(t, `{"by_pane_id": {"w1:p1": {"role": "coder", "terminal_id": "term-1"}}}`)
	fetch := func(context.Context) (Snapshot, error) {
		return Snapshot{}, errors.New("herdr api snapshot: boom")
	}
	_, err := ResolvePaneContext(context.Background(), path, "w1:p1", fetch)
	if err == nil {
		t.Fatal("expected snapshot error")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Fatalf("error %q must wrap snapshot failure", err)
	}
	if !strings.Contains(err.Error(), path) {
		t.Fatalf("error %q must name consulted state path %s", err, path)
	}
	if !errors.Is(err, ErrSnapshotFailed) {
		t.Fatalf("error %q must wrap ErrSnapshotFailed", err)
	}
}

func TestResolvePaneContextPaneAbsentFromSnapshot(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	path := writeContextState(t, `{"by_pane_id": {"w1:p1": {"role": "coder", "terminal_id": "term-1"}}}`)
	fetch := func(context.Context) (Snapshot, error) {
		return contextSnapshot("w1:p9", "term-9"), nil
	}
	_, err := ResolvePaneContext(context.Background(), path, "w1:p1", fetch)
	if err == nil {
		t.Fatal("expected error for pane absent from snapshot")
	}
	if !strings.Contains(err.Error(), path) {
		t.Fatalf("error %q must name consulted state path %s", err, path)
	}
	if !errors.Is(err, ErrPaneStale) {
		t.Fatalf("error %q must wrap ErrPaneStale", err)
	}
}

func TestResolvePaneContextMissingAnchor(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	t.Run("legacy role purpose entry", func(t *testing.T) {
		path := writeContextState(t, `{"by_pane_id": {"w1:p1": {"role": "coder", "purpose": "legacy"}}}`)
		fetch := func(context.Context) (Snapshot, error) { return contextSnapshot("w1:p1", "term-live-1"), nil }
		_, err := ResolvePaneContext(context.Background(), path, "w1:p1", fetch)
		if err == nil {
			t.Fatal("expected error for missing terminal_id anchor")
		}
		if !strings.Contains(err.Error(), "terminal_id") || !strings.Contains(err.Error(), path) {
			t.Fatalf("error %q must mention terminal_id and state path %s", err, path)
		}
		if !errors.Is(err, ErrPaneStale) {
			t.Fatalf("error %q must wrap ErrPaneStale", err)
		}
	})
	t.Run("identity fields without anchor", func(t *testing.T) {
		path := writeContextState(t, `{"by_pane_id": {"w1:p1": {"role": "coder", "run_id": "run-1", "attempt_id": "att-1"}}}`)
		fetch := func(context.Context) (Snapshot, error) { return contextSnapshot("w1:p1", "term-live-1"), nil }
		_, err := ResolvePaneContext(context.Background(), path, "w1:p1", fetch)
		if err == nil {
			t.Fatal("expected error for identity entry without anchor")
		}
		if !errors.Is(err, ErrPaneStale) {
			t.Fatalf("error %q must wrap ErrPaneStale", err)
		}
	})
}

func TestResolvePaneContextTerminalIDMismatch(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	path := writeContextState(t, `{"by_pane_id": {"w1:p1": {"role": "coder", "terminal_id": "term-old"}}}`)
	for _, live := range []string{"term-live-1", ""} {
		fetch := func(context.Context) (Snapshot, error) { return contextSnapshot("w1:p1", live), nil }
		_, err := ResolvePaneContext(context.Background(), path, "w1:p1", fetch)
		if err == nil {
			t.Fatalf("expected stale-identity error for live terminal_id %q", live)
		}
		if !strings.Contains(err.Error(), "stale identity") || !strings.Contains(err.Error(), path) {
			t.Fatalf("error %q must be a stale-identity error naming %s", err, path)
		}
		if !errors.Is(err, ErrPaneStale) {
			t.Fatalf("error %q must wrap ErrPaneStale", err)
		}
	}
}

func TestResolvePaneContextStatePathResolution(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	dir := t.TempDir()
	envPath := filepath.Join(dir, "env-state.json")
	if err := os.WriteFile(envPath, []byte(`{"by_pane_id": {"w1:p1": {"role": "coder", "terminal_id": "term-1"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PADDOCK_STATE_FILE", envPath)
	fetch := func(context.Context) (Snapshot, error) { return contextSnapshot("w1:p1", "term-1"), nil }

	t.Run("empty statePath honors PADDOCK_STATE_FILE", func(t *testing.T) {
		pc, err := ResolvePaneContext(context.Background(), "", "w1:p1", fetch)
		if err != nil {
			t.Fatalf("ResolvePaneContext failed: %v", err)
		}
		if pc.Role != "coder" {
			t.Fatalf("PaneContext = %+v, want role coder from %s", pc, envPath)
		}
	})
	t.Run("explicit statePath wins over PADDOCK_STATE_FILE", func(t *testing.T) {
		other := writeContextState(t, `{"by_pane_id": {"w1:p1": {"role": "reviewer", "terminal_id": "term-1"}}}`)
		pc, err := ResolvePaneContext(context.Background(), other, "w1:p1", fetch)
		if err != nil {
			t.Fatalf("ResolvePaneContext failed: %v", err)
		}
		if pc.Role != "reviewer" {
			t.Fatalf("PaneContext = %+v, want role reviewer from explicit path", pc)
		}
	})
}

func TestResolvePaneContextCheckOrder(t *testing.T) {
	t.Run("HERDR_ENV beats empty pane ID", func(t *testing.T) {
		t.Setenv("HERDR_ENV", "")
		path := writeContextState(t, `{bad`)
		_, err := ResolvePaneContext(context.Background(), path, "", failFetch(t))
		if err == nil || !strings.Contains(err.Error(), "HERDR_ENV") {
			t.Fatalf("expected HERDR_ENV error to win, got %v", err)
		}
		if !errors.Is(err, ErrOutsideHerdr) {
			t.Fatalf("error %q must wrap ErrOutsideHerdr", err)
		}
	})
	t.Run("untracked pane beats snapshot fetch", func(t *testing.T) {
		t.Setenv("HERDR_ENV", "1")
		path := writeContextState(t, `{}`)
		fetch := func(context.Context) (Snapshot, error) {
			return Snapshot{}, errors.New("snapshot must not be fetched")
		}
		_, err := ResolvePaneContext(context.Background(), path, "w1:p1", fetch)
		if err == nil || !strings.Contains(err.Error(), "not tracked") {
			t.Fatalf("expected untracked-pane error, got %v", err)
		}
		if !errors.Is(err, ErrPaneUntracked) {
			t.Fatalf("error %q must wrap ErrPaneUntracked", err)
		}
	})
}
