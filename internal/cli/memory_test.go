package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/paddock"
)

func runMemoryCapture(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run("pdk", append([]string{"memory"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// memoryGitCeiling confines git's upward repository discovery to dir's
// parent so non-git fixtures can never resolve a repo key from an ancestor
// repository of the test environment.
func memoryGitCeiling(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
}

func memoryDecodeEvent(t *testing.T, stdout string) map[string]any {
	t.Helper()
	var ev map[string]any
	if err := json.Unmarshal([]byte(stdout), &ev); err != nil {
		t.Fatalf("stdout is not a JSON event: %v\n%s", err, stdout)
	}
	return ev
}

func TestMemoryCLIAddJSON(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	code, stdout, stderr := runMemoryCapture(t,
		"add",
		"--type", "nit", "--body", "extract shared helper",
		"--ref", "internal/paddock/state.go:42",
		"--ref", "docs/design/2026-12-13-shared-ledger-and-join-gates.md",
		"--run", "run-1", "--wi", "wi-1", "--role", "reviewer",
		"--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
	}
	ev := memoryDecodeEvent(t, stdout)
	for k, want := range map[string]any{
		"schema_version": float64(1),
		"kind":           "memory",
		"memory_type":    "nit",
		"body":           "extract shared helper",
		"run_id":         "run-1",
		"wi_id":          "wi-1",
		"actor_role":     "reviewer",
		"origin_mode":    "fleet",
	} {
		if ev[k] != want {
			t.Fatalf("event[%q] = %v, want %v\n%s", k, ev[k], want, stdout)
		}
	}
	refs, ok := ev["refs"].([]any)
	if !ok || len(refs) != 2 || refs[0] != "internal/paddock/state.go:42" || refs[1] != "docs/design/2026-12-13-shared-ledger-and-join-gates.md" {
		t.Fatalf("event[\"refs\"] = %v, want two refs\n%s", ev["refs"], stdout)
	}
	for _, absent := range []string{"provenance", "verdict", "commit_sha", "pane_id", "workflow", "slot", "attempt_id"} {
		if _, ok := ev[absent]; ok {
			t.Fatalf("memory event must not contain %q:\n%s", absent, stdout)
		}
	}
	if ev["event_id"] == "" || ev["ts"] == "" {
		t.Fatalf("event missing event_id/ts:\n%s", stdout)
	}
}

func TestMemoryCLIAddTextAndList(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	code, stdout, stderr := runMemoryCapture(t,
		"add", "--type", "decision", "--body", "keep schema_version 1",
		"--run", "run-1", "--role", "tech-lead", "--mode", "swarm",
		"--ref", "openspec/changes/37-derived-project-memory/design.md",
		"--ledger-dir", ledgerDir)
	if code != 0 {
		t.Fatalf("add exit code = %d, stderr:\n%s", code, stderr)
	}
	for _, want := range []string{"recorded", "memory_type=decision", "run_id=run-1", "file="} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("add output missing %q:\n%s", want, stdout)
		}
	}

	code, stdout, stderr = runMemoryCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir)
	if code != 0 {
		t.Fatalf("list exit code = %d, stderr:\n%s", code, stderr)
	}
	for _, want := range []string{"TS", "TYPE", "RUN", "WI", "ROLE", "BODY", "REFS", "EVENT", "decision", "run-1", "tech-lead", "keep schema_version 1"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("list text output missing %q:\n%s", want, stdout)
		}
	}

	code, stdout, stderr = runMemoryCapture(t, "list", "--run", "run-1", "--type", "nit", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("filtered list exit code = %d, stderr:\n%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != "[]" {
		t.Fatalf("filtered empty list JSON = %q, want []", strings.TrimSpace(stdout))
	}
}

func TestMemoryCLIInputErrors(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	tests := []struct {
		name string
		args []string
	}{
		{"add missing type", []string{"add", "--body", "note", "--run", "run-1", "--ledger-dir", ledgerDir}},
		{"add invalid type", []string{"add", "--type", "bug", "--body", "note", "--run", "run-1", "--ledger-dir", ledgerDir}},
		{"add missing body", []string{"add", "--type", "nit", "--run", "run-1", "--ledger-dir", ledgerDir}},
		{"add whitespace body", []string{"add", "--type", "nit", "--body", "   ", "--run", "run-1", "--ledger-dir", ledgerDir}},
		{"add non-utf8 body", []string{"add", "--type", "nit", "--body", "bad\xffbody", "--run", "run-1", "--ledger-dir", ledgerDir}},
		{"add invalid run", []string{"add", "--type", "nit", "--body", "note", "--run", "Bad Run", "--ledger-dir", ledgerDir}},
		{"add invalid wi", []string{"add", "--type", "nit", "--body", "note", "--run", "run-1", "--wi", "wi 1", "--ledger-dir", ledgerDir}},
		{"add invalid mode", []string{"add", "--type", "nit", "--body", "note", "--run", "run-1", "--mode", "bogus", "--ledger-dir", ledgerDir}},
		{"add non-utf8 role", []string{"add", "--type", "nit", "--body", "note", "--run", "run-1", "--role", "bad\xffrole", "--ledger-dir", ledgerDir}},
		{"add empty ref", []string{"add", "--type", "nit", "--body", "note", "--run", "run-1", "--ref", "", "--ledger-dir", ledgerDir}},
		{"add non-utf8 ref", []string{"add", "--type", "nit", "--body", "note", "--run", "run-1", "--ref", "bad\xffref", "--ledger-dir", ledgerDir}},
		{"add missing run", []string{"add", "--type", "nit", "--body", "note", "--ledger-dir", ledgerDir}},
		{"add extra arg", []string{"add", "--type", "nit", "--body", "note", "--run", "run-1", "--ledger-dir", ledgerDir, "extra"}},
		{"list invalid type", []string{"list", "--type", "bug", "--ledger-dir", ledgerDir}},
		{"list invalid run", []string{"list", "--run", "Bad Run", "--ledger-dir", ledgerDir}},
		{"list invalid wi", []string{"list", "--wi", "wi 1", "--ledger-dir", ledgerDir}},
		{"list extra arg", []string{"list", "--run", "run-1", "--ledger-dir", ledgerDir, "extra"}},
		{"unknown subcommand", []string{"bogus"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runMemoryCapture(t, tt.args...)
			if code != 2 {
				t.Fatalf("args %v: exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", tt.args, code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("args %v: expected empty stdout, got:\n%s", tt.args, stdout)
			}
		})
	}
}

func TestMemoryCLIListEscapesActorRole(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	code, stdout, stderr := runMemoryCapture(t,
		"add", "--type", "nit", "--body", "note",
		"--run", "run-1", "--role", "bad\x01role\x7f",
		"--ledger-dir", ledgerDir)
	if code != 0 {
		t.Fatalf("add exit code = %d, stderr:\n%s", code, stderr)
	}

	code, stdout, stderr = runMemoryCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir)
	if code != 0 {
		t.Fatalf("list exit code = %d, stderr:\n%s", code, stderr)
	}
	if strings.Contains(stdout, "\x01") || strings.Contains(stdout, "\x7f") {
		t.Fatalf("text output leaked raw control characters:\n%q", stdout)
	}
	if !strings.Contains(stdout, `bad\x01role\x7f`) {
		t.Fatalf("text output missing escaped actor role:\n%q", stdout)
	}
}

func TestMemoryCLIListEmptyJSON(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")

	code, stdout, stderr := runMemoryCapture(t, "list", "--run", "run-9", "--ledger-dir", t.TempDir(), "--json")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != "[]" {
		t.Fatalf("empty list JSON = %q, want []", strings.TrimSpace(stdout))
	}
}

func TestMemoryCLIAddVerified(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	installFakeHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateFile := writeContextStateFile(t, `{
	"by_pane_id": {
		"w1:p1": {"role": "reviewer", "workflow": "issue-to-pr", "slot": "reviewer", "run_id": "run-1", "wi_id": "wi-1", "attempt_id": "att-1", "mode": "fleet", "terminal_id": "term-live-1"}
	}
}`)
	ledgerDir := t.TempDir()

	code, stdout, stderr := runMemoryCapture(t,
		"add", "--type", "handoff", "--body", "WI-2 ready for integration",
		"--state-file", stateFile, "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
	}
	ev := memoryDecodeEvent(t, stdout)
	for k, want := range map[string]any{
		"kind":        "memory",
		"memory_type": "handoff",
		"body":        "WI-2 ready for integration",
		"run_id":      "run-1",
		"wi_id":       "wi-1",
		"attempt_id":  "att-1",
		"workflow":    "issue-to-pr",
		"slot":        "reviewer",
		"actor_role":  "reviewer",
		"origin_mode": "fleet",
		"pane_id":     "w1:p1",
	} {
		if ev[k] != want {
			t.Fatalf("event[%q] = %v, want %v\n%s", k, ev[k], want, stdout)
		}
	}
	if _, ok := ev["provenance"]; ok {
		t.Fatalf("verified memory event must not contain provenance:\n%s", stdout)
	}

	// A --role override on the same run clears slot but keeps pane identity.
	code, stdout, stderr = runMemoryCapture(t,
		"add", "--type", "decision", "--body", "defer refactor",
		"--wi", "wi-2", "--role", "tech-lead", "--mode", "swarm",
		"--state-file", stateFile, "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("override exit code = %d, stderr:\n%s", code, stderr)
	}
	ev = memoryDecodeEvent(t, stdout)
	for k, want := range map[string]any{
		"run_id":      "run-1",
		"wi_id":       "wi-2",
		"actor_role":  "tech-lead",
		"origin_mode": "swarm",
		"attempt_id":  "att-1",
		"workflow":    "issue-to-pr",
		"pane_id":     "w1:p1",
	} {
		if ev[k] != want {
			t.Fatalf("override event[%q] = %v, want %v\n%s", k, ev[k], want, stdout)
		}
	}
	if _, ok := ev["slot"]; ok {
		t.Fatalf("role override must clear slot:\n%s", stdout)
	}

	// A --run naming a different run clears every pane-derived attribute.
	code, stdout, stderr = runMemoryCapture(t,
		"add", "--type", "handoff", "--body", "cross-run note",
		"--run", "run-2", "--role", "tech-lead",
		"--state-file", stateFile, "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("cross-run exit code = %d, stderr:\n%s", code, stderr)
	}
	ev = memoryDecodeEvent(t, stdout)
	for k, want := range map[string]any{
		"run_id":     "run-2",
		"actor_role": "tech-lead",
		"origin_mode": "fleet",
	} {
		if ev[k] != want {
			t.Fatalf("cross-run event[%q] = %v, want %v\n%s", k, ev[k], want, stdout)
		}
	}
	for _, absent := range []string{"wi_id", "attempt_id", "workflow", "slot", "pane_id"} {
		if _, ok := ev[absent]; ok {
			t.Fatalf("cross-run event must not contain %q:\n%s", absent, stdout)
		}
	}
}

func TestMemoryCLIUntrackedAndStaleFallback(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	ledgerDir := t.TempDir()

	t.Run("untracked pane falls back to explicit flags", func(t *testing.T) {
		t.Setenv("HERDR_ENV", "1")
		t.Setenv("HERDR_PANE_ID", "w1:p1")
		stateFile := writeContextStateFile(t, `{}`)
		code, stdout, stderr := runMemoryCapture(t,
			"add", "--type", "nit", "--body", "minor typo",
			"--run", "run-1", "--role", "reviewer",
			"--state-file", stateFile, "--ledger-dir", ledgerDir, "--json")
		if code != 0 {
			t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
		}
		ev := memoryDecodeEvent(t, stdout)
		if ev["run_id"] != "run-1" || ev["actor_role"] != "reviewer" || ev["origin_mode"] != "fleet" {
			t.Fatalf("fallback event = %v, want explicit flags + fleet", ev)
		}
		for _, absent := range []string{"pane_id", "workflow", "slot", "attempt_id", "wi_id"} {
			if _, ok := ev[absent]; ok {
				t.Fatalf("fallback event must not contain %q:\n%s", absent, stdout)
			}
		}
	})

	t.Run("stale pane falls back to explicit flags", func(t *testing.T) {
		installFakeHerdr(t, contextSnapshotJSON)
		t.Setenv("HERDR_PANE_ID", "w1:p1")
		stateFile := writeContextStateFile(t, `{
	"by_pane_id": {
		"w1:p1": {"role": "reviewer", "run_id": "run-1", "terminal_id": "term-old"}
	}
}`)
		code, stdout, stderr := runMemoryCapture(t,
			"add", "--type", "nit", "--body", "minor typo",
			"--run", "run-1", "--role", "reviewer",
			"--state-file", stateFile, "--ledger-dir", ledgerDir, "--json")
		if code != 0 {
			t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
		}
		ev := memoryDecodeEvent(t, stdout)
		if ev["run_id"] != "run-1" || ev["actor_role"] != "reviewer" {
			t.Fatalf("stale fallback event = %v, want explicit flags", ev)
		}
		if _, ok := ev["pane_id"]; ok {
			t.Fatalf("stale fallback event must not contain pane_id:\n%s", stdout)
		}
	})

	t.Run("untracked pane without --run exits 2", func(t *testing.T) {
		t.Setenv("HERDR_ENV", "1")
		t.Setenv("HERDR_PANE_ID", "w1:p1")
		stateFile := writeContextStateFile(t, `{}`)
		code, stdout, stderr := runMemoryCapture(t,
			"add", "--type", "nit", "--body", "minor typo",
			"--state-file", stateFile, "--ledger-dir", ledgerDir)
		if code != 2 {
			t.Fatalf("exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
	})
}

func TestMemoryCLINonGitCWD(t *testing.T) {
	dir := t.TempDir()
	memoryGitCeiling(t, dir)
	t.Chdir(dir)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	code, stdout, stderr := runMemoryCapture(t,
		"add", "--type", "decision", "--body", "standalone note",
		"--run", "run-1", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("add exit code = %d, stderr:\n%s", code, stderr)
	}
	ev := memoryDecodeEvent(t, stdout)
	if ev["kind"] != "memory" || ev["run_id"] != "run-1" {
		t.Fatalf("unexpected add event:\n%s", stdout)
	}

	code, stdout, stderr = runMemoryCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("list exit code = %d, stderr:\n%s", code, stderr)
	}
	events := verdictDecodeEvents(t, stdout)
	if len(events) != 1 || events[0]["body"] != "standalone note" {
		t.Fatalf("non-git list returned:\n%s", stdout)
	}
}

func TestMemoryCLICorruptJSON(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	repoKey, err := paddock.ResolveRepoKeyOrCWD(context.Background(), repo)
	if err != nil {
		t.Fatalf("ResolveRepoKeyOrCWD: %v", err)
	}
	dir, err := paddock.RunEventsDir(ledgerDir, repoKey, "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte(`{"schema_version": 1,`), 0o600); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runMemoryCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (corrupt JSON is not ErrInvalidInput)\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got:\n%s", stdout)
	}
}

func TestMemoryCLIListExcludesVerdictAndViceVersa(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	record := func(args ...string) {
		t.Helper()
		code, stdout, stderr := runMemoryCapture(t, args...)
		if code != 0 {
			t.Fatalf("memory %v exit code = %d, stderr:\n%s\nstdout:\n%s", args, code, stderr, stdout)
		}
	}
	record("add", "--type", "nit", "--body", "a note", "--run", "run-1", "--wi", "wi-1", "--ledger-dir", ledgerDir)
	record("add", "--type", "decision", "--body", "another", "--run", "run-1", "--wi", "wi-2", "--ledger-dir", ledgerDir)

	code, stdout, stderr := runVerdictCapture(t,
		"record", "--sha", "HEAD", "--result", "pass",
		"--run", "run-1", "--role", "reviewer", "--ledger-dir", ledgerDir)
	if code != 0 {
		t.Fatalf("verdict record exit code = %d, stderr:\n%s", code, stderr)
	}

	code, stdout, stderr = runMemoryCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("memory list exit code = %d, stderr:\n%s", code, stderr)
	}
	events := verdictDecodeEvents(t, stdout)
	if len(events) != 2 {
		t.Fatalf("memory list got %d events, want 2 memories (verdict excluded):\n%s", len(events), stdout)
	}
	for _, ev := range events {
		if ev["kind"] != "memory" {
			t.Fatalf("memory list returned non-memory event:\n%s", stdout)
		}
	}

	code, stdout, stderr = runVerdictCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("verdict list exit code = %d, stderr:\n%s", code, stderr)
	}
	events = verdictDecodeEvents(t, stdout)
	if len(events) != 1 || events[0]["kind"] != "verdict" {
		t.Fatalf("verdict list must return only the verdict, got:\n%s", stdout)
	}
}

func TestMemoryCLIListWithoutRunScansAllRuns(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	for _, runID := range []string{"run-1", "run-2"} {
		code, stdout, stderr := runMemoryCapture(t,
			"add", "--type", "nit", "--body", "note for "+runID,
			"--run", runID, "--ledger-dir", ledgerDir, "--json")
		if code != 0 {
			t.Fatalf("add %s exit code = %d, stderr:\n%s", runID, code, stderr)
		}
		_ = stdout
	}

	code, stdout, stderr := runMemoryCapture(t, "list", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("list exit code = %d, stderr:\n%s", code, stderr)
	}
	events := verdictDecodeEvents(t, stdout)
	if len(events) != 2 {
		t.Fatalf("cross-run list got %d events, want 2:\n%s", len(events), stdout)
	}
	for _, ev := range events {
		if ev["kind"] != "memory" {
			t.Fatalf("cross-run list returned non-memory event:\n%s", stdout)
		}
	}
}
