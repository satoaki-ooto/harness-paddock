package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/paddock"
)

// verdictGitEnv mirrors the paddock package's hermetic git fixture env:
// global/system config disabled and ambient GIT_DIR/GIT_WORK_TREE/
// GIT_COMMON_DIR pointers removed.
func verdictGitEnv() []string {
	skip := map[string]bool{
		"GIT_CONFIG_GLOBAL":   true,
		"GIT_CONFIG_NOSYSTEM": true,
		"GIT_CONFIG_COUNT":    true,
		"GIT_DIR":             true,
		"GIT_WORK_TREE":       true,
		"GIT_COMMON_DIR":      true,
	}
	env := make([]string, 0, len(os.Environ())+2)
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if skip[key] || strings.HasPrefix(key, "GIT_CONFIG_KEY_") || strings.HasPrefix(key, "GIT_CONFIG_VALUE_") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
}

func verdictGitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = verdictGitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %s (dir %s): %v\nstderr: %s", strings.Join(args, " "), dir, err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String())
}

// verdictInitRepo creates a hermetic SHA-1 git repository with two commits
// and returns its path. Tests chdir into it so the CLI's os.Getwd() CWD
// resolves repo keys and commit SHAs against the fixture.
func verdictInitRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	verdictGitRun(t, repo, "init")
	verdictGitRun(t, repo, "config", "user.name", "Paddock Test")
	verdictGitRun(t, repo, "config", "user.email", "paddock-test@example.com")
	verdictGitRun(t, repo, "config", "commit.gpgsign", "false")
	for i, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(fmt.Sprintf("fixture %d\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		verdictGitRun(t, repo, "add", name)
		verdictGitRun(t, repo, "commit", "-m", fmt.Sprintf("commit %d", i))
	}
	return repo
}

func runVerdictCapture(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run("pdk", append([]string{"verdict"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func verdictDecodeEvents(t *testing.T, stdout string) []map[string]any {
	t.Helper()
	var events []map[string]any
	if err := json.Unmarshal([]byte(stdout), &events); err != nil {
		t.Fatalf("stdout is not a JSON event list: %v\n%s", err, stdout)
	}
	return events
}

func TestVerdictCLIRecordAssertedJSON(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()
	wantSHA := verdictGitRun(t, repo, "rev-parse", "HEAD")

	code, stdout, stderr := runVerdictCapture(t,
		"record",
		"--sha", "HEAD", "--result", "fail",
		"--run", "run-1", "--wi", "wi-2", "--role", "reviewer",
		"--slot", "coder", "--mode", "swarm",
		"--target", "spec", "--summary", "missing scenario",
		"--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
	}
	var ev map[string]any
	if err := json.Unmarshal([]byte(stdout), &ev); err != nil {
		t.Fatalf("stdout is not a JSON event: %v\n%s", err, stdout)
	}
	for k, want := range map[string]any{
		"schema_version": float64(1),
		"kind":           "verdict",
		"provenance":     "asserted",
		"verdict":        "fail",
		"commit_sha":     wantSHA,
		"run_id":         "run-1",
		"wi_id":          "wi-2",
		"slot":           "coder",
		"actor_role":     "reviewer",
		"origin_mode":    "swarm",
		"target":         "spec",
		"summary":        "missing scenario",
	} {
		if ev[k] != want {
			t.Fatalf("event[%q] = %v, want %v\n%s", k, ev[k], want, stdout)
		}
	}
	for _, absent := range []string{"pane_id", "workflow", "attempt_id"} {
		if _, ok := ev[absent]; ok {
			t.Fatalf("asserted event must not contain %q:\n%s", absent, stdout)
		}
	}
	if ev["event_id"] == "" || ev["ts"] == "" {
		t.Fatalf("event missing event_id/ts:\n%s", stdout)
	}
}

func TestVerdictCLIRecordTextAndList(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	code, stdout, stderr := runVerdictCapture(t,
		"record", "--sha", "HEAD", "--result", "pass",
		"--run", "run-1", "--role", "reviewer", "--wi", "wi-1",
		"--ledger-dir", ledgerDir)
	if code != 0 {
		t.Fatalf("record exit code = %d, stderr:\n%s", code, stderr)
	}
	for _, want := range []string{"recorded", "verdict=pass", "run_id=run-1", "target=wi", "file="} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("record output missing %q:\n%s", want, stdout)
		}
	}

	code, stdout, stderr = runVerdictCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("list exit code = %d, stderr:\n%s", code, stderr)
	}
	events := verdictDecodeEvents(t, stdout)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1:\n%s", len(events), stdout)
	}
	if events[0]["provenance"] != "asserted" || events[0]["verdict"] != "pass" {
		t.Fatalf("unexpected listed event:\n%s", stdout)
	}

	code, stdout, stderr = runVerdictCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir)
	if code != 0 {
		t.Fatalf("list text exit code = %d, stderr:\n%s", code, stderr)
	}
	for _, want := range []string{"VERDICT", "pass", "run-1", "wi-1"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("list text output missing %q:\n%s", want, stdout)
		}
	}
}

func TestVerdictCLILedgerDirOverridesEnv(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	envDir := t.TempDir()
	flagDir := t.TempDir()
	t.Setenv("PADDOCK_LEDGER_DIR", envDir)

	code, _, stderr := runVerdictCapture(t,
		"record", "--sha", "HEAD", "--result", "pass",
		"--run", "run-1", "--role", "reviewer",
		"--ledger-dir", flagDir)
	if code != 0 {
		t.Fatalf("record exit code = %d, stderr:\n%s", code, stderr)
	}

	code, stdout, stderr := runVerdictCapture(t, "list", "--run", "run-1", "--ledger-dir", flagDir, "--json")
	if code != 0 {
		t.Fatalf("list flag dir exit code = %d, stderr:\n%s", code, stderr)
	}
	if events := verdictDecodeEvents(t, stdout); len(events) != 1 {
		t.Fatalf("--ledger-dir list got %d events, want 1:\n%s", len(events), stdout)
	}

	code, stdout, stderr = runVerdictCapture(t, "list", "--run", "run-1", "--ledger-dir", envDir, "--json")
	if code != 0 {
		t.Fatalf("list env dir exit code = %d, stderr:\n%s", code, stderr)
	}
	if events := verdictDecodeEvents(t, stdout); len(events) != 0 {
		t.Fatalf("PADDOCK_LEDGER_DIR received %d events despite --ledger-dir record:\n%s", len(events), stdout)
	}

	// With no --ledger-dir, PADDOCK_LEDGER_DIR is honored.
	code, _, stderr = runVerdictCapture(t,
		"record", "--sha", "HEAD", "--result", "fail",
		"--run", "run-2", "--role", "reviewer")
	if code != 0 {
		t.Fatalf("env record exit code = %d, stderr:\n%s", code, stderr)
	}
	code, stdout, stderr = runVerdictCapture(t, "list", "--run", "run-2", "--json")
	if code != 0 {
		t.Fatalf("env list exit code = %d, stderr:\n%s", code, stderr)
	}
	if events := verdictDecodeEvents(t, stdout); len(events) != 1 {
		t.Fatalf("PADDOCK_LEDGER_DIR list got %d events, want 1:\n%s", len(events), stdout)
	}
}

func TestVerdictCLIWorkflowUndefined(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	for _, args := range [][]string{
		{"record", "--sha", "HEAD", "--result", "pass", "--run", "run-1", "--role", "reviewer", "--workflow", "flow", "--ledger-dir", ledgerDir},
		{"list", "--run", "run-1", "--workflow", "flow", "--ledger-dir", ledgerDir},
	} {
		code, stdout, stderr := runVerdictCapture(t, args...)
		if code != 2 {
			t.Fatalf("args %v: exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", args, code, stdout, stderr)
		}
		if !strings.Contains(stderr, "workflow") {
			t.Fatalf("args %v: stderr %q must mention the undefined --workflow flag", args, stderr)
		}
	}
}

func TestVerdictCLINonGitRecord(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HERDR_ENV", "")

	code, stdout, stderr := runVerdictCapture(t,
		"record", "--sha", "HEAD", "--result", "pass",
		"--run", "run-1", "--role", "reviewer",
		"--ledger-dir", t.TempDir())
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (non-git rejection is not ErrInvalidInput)\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got:\n%s", stdout)
	}
}

func TestVerdictCLICorruptJSONList(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	repoKey, err := paddock.ResolveRepoKey(context.Background(), repo)
	if err != nil {
		t.Fatalf("ResolveRepoKey: %v", err)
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

	code, stdout, stderr := runVerdictCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (corrupt JSON is not ErrInvalidInput)\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got:\n%s", stdout)
	}
}

func TestVerdictCLIRecordVerified(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	installFakeHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateFile := writeContextStateFile(t, `{
	"by_pane_id": {
		"w1:p1": {"role": "reviewer", "slot": "reviewer", "run_id": "run-1", "terminal_id": "term-live-1"}
	}
}`)
	ledgerDir := t.TempDir()

	code, stdout, stderr := runVerdictCapture(t,
		"record", "--sha", "HEAD", "--result", "fail",
		"--state-file", stateFile, "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
	}
	var ev map[string]any
	if err := json.Unmarshal([]byte(stdout), &ev); err != nil {
		t.Fatalf("stdout is not a JSON event: %v\n%s", err, stdout)
	}
	for k, want := range map[string]any{
		"kind":        "verdict",
		"provenance":  "verified",
		"verdict":     "fail",
		"run_id":      "run-1",
		"slot":        "reviewer",
		"actor_role":  "reviewer",
		"origin_mode": "fleet",
		"pane_id":     "w1:p1",
		"target":      "wi",
	} {
		if ev[k] != want {
			t.Fatalf("event[%q] = %v, want %v\n%s", k, ev[k], want, stdout)
		}
	}
	if ev["commit_sha"] != verdictGitRun(t, repo, "rev-parse", "HEAD") {
		t.Fatalf("commit_sha = %v, want HEAD\n%s", ev["commit_sha"], stdout)
	}
	for _, absent := range []string{"wi_id", "workflow", "attempt_id"} {
		if _, ok := ev[absent]; ok {
			t.Fatalf("verified event must not contain unrecorded %q:\n%s", absent, stdout)
		}
	}
}

func TestVerdictCLIInputErrors(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	tests := []struct {
		name string
		args []string
	}{
		{"record missing sha", []string{"record", "--result", "pass", "--run", "run-1", "--role", "reviewer", "--ledger-dir", ledgerDir}},
		{"record missing result", []string{"record", "--sha", "HEAD", "--run", "run-1", "--role", "reviewer", "--ledger-dir", ledgerDir}},
		{"record bad result", []string{"record", "--sha", "HEAD", "--result", "maybe", "--run", "run-1", "--role", "reviewer", "--ledger-dir", ledgerDir}},
		{"record bad target", []string{"record", "--sha", "HEAD", "--result", "pass", "--target", "bogus", "--run", "run-1", "--role", "reviewer", "--ledger-dir", ledgerDir}},
		{"record missing run", []string{"record", "--sha", "HEAD", "--result", "pass", "--role", "reviewer", "--ledger-dir", ledgerDir}},
		{"record missing role", []string{"record", "--sha", "HEAD", "--result", "pass", "--run", "run-1", "--ledger-dir", ledgerDir}},
		{"record option sha", []string{"record", "--sha", "--all", "--result", "pass", "--run", "run-1", "--role", "reviewer", "--ledger-dir", ledgerDir}},
		{"list missing run", []string{"list", "--ledger-dir", ledgerDir}},
		{"list invalid run", []string{"list", "--run", "Bad Run", "--ledger-dir", ledgerDir}},
		{"unknown verdict subcommand", []string{"bogus"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runVerdictCapture(t, tt.args...)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout, got:\n%s", stdout)
			}
		})
	}
}

func TestVerdictCLIExtraArgs(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	// Extra positional arguments must not be silently ignored: an unquoted
	// multi-word --summary leaves stray args that have to fail with exit 2.
	for _, args := range [][]string{
		{"record", "--sha", "HEAD", "--result", "pass", "--run", "run-1", "--role", "reviewer",
			"--summary", "two", "words", "stray", "--ledger-dir", ledgerDir},
		{"record", "--sha", "HEAD", "--result", "pass", "--run", "run-1", "--role", "reviewer",
			"--ledger-dir", ledgerDir, "extra"},
		{"list", "--run", "run-1", "--ledger-dir", ledgerDir, "extra"},
	} {
		code, stdout, stderr := runVerdictCapture(t, args...)
		if code != 2 {
			t.Fatalf("args %v: exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", args, code, stdout, stderr)
		}
		if !strings.Contains(stderr, "unexpected argument") {
			t.Fatalf("args %v: stderr %q must report the unexpected argument", args, stderr)
		}
	}
}

func TestVerdictCLIListDeterministic(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()
	sha1 := verdictGitRun(t, repo, "rev-parse", "HEAD~1")

	record := func(args ...string) {
		t.Helper()
		code, stdout, stderr := runVerdictCapture(t, args...)
		if code != 0 {
			t.Fatalf("record %v exit code = %d, stderr:\n%s\nstdout:\n%s", args, code, stderr, stdout)
		}
	}
	record("record", "--sha", sha1, "--result", "pass", "--run", "run-1", "--wi", "wi-1", "--role", "reviewer", "--ledger-dir", ledgerDir)
	// A non-verdict event interleaved between the two verdicts must be excluded.
	repoKey, err := paddock.ResolveRepoKey(context.Background(), repo)
	if err != nil {
		t.Fatalf("ResolveRepoKey: %v", err)
	}
	if _, _, err := paddock.WriteEvent(ledgerDir, repoKey, paddock.Event{RunID: "run-1", Kind: "memory", WorkItemID: "wi-1"}); err != nil {
		t.Fatalf("WriteEvent memory: %v", err)
	}
	record("record", "--sha", "HEAD", "--result", "fail", "--run", "run-1", "--wi", "wi-2", "--role", "reviewer", "--summary", "second", "--ledger-dir", ledgerDir)

	code, stdout, stderr := runVerdictCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("list exit code = %d, stderr:\n%s", code, stderr)
	}
	events := verdictDecodeEvents(t, stdout)
	if len(events) != 2 {
		t.Fatalf("got %d events, want 2 verdicts (memory excluded):\n%s", len(events), stdout)
	}
	if events[0]["wi_id"] != "wi-1" || events[1]["wi_id"] != "wi-2" {
		t.Fatalf("events out of deterministic order:\n%s", stdout)
	}
	if events[0]["commit_sha"] != sha1 {
		t.Fatalf("first event commit_sha = %v, want %s", events[0]["commit_sha"], sha1)
	}

	code, stdout, stderr = runVerdictCapture(t, "list", "--run", "run-1", "--wi", "wi-2", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("wi-filtered list exit code = %d, stderr:\n%s", code, stderr)
	}
	if events := verdictDecodeEvents(t, stdout); len(events) != 1 || events[0]["wi_id"] != "wi-2" {
		t.Fatalf("--wi wi-2 filter returned:\n%s", stdout)
	}

	code, stdout, stderr = runVerdictCapture(t, "list", "--run", "run-1", "--sha", sha1, "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("sha-filtered list exit code = %d, stderr:\n%s", code, stderr)
	}
	if events := verdictDecodeEvents(t, stdout); len(events) != 1 || events[0]["commit_sha"] != sha1 {
		t.Fatalf("--sha filter returned:\n%s", stdout)
	}

	// Text output is deterministic too: one row per event, same order.
	code, stdout, stderr = runVerdictCapture(t, "list", "--run", "run-1", "--ledger-dir", ledgerDir)
	if code != 0 {
		t.Fatalf("text list exit code = %d, stderr:\n%s", code, stderr)
	}
	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("text list has %d lines, want header + 2 events:\n%s", len(lines), stdout)
	}
}

func TestVerdictCLIListEmptyJSON(t *testing.T) {
	repo := verdictInitRepo(t)
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")

	code, stdout, stderr := runVerdictCapture(t, "list", "--run", "run-9", "--ledger-dir", t.TempDir(), "--json")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != "[]" {
		t.Fatalf("empty list JSON = %q, want []", strings.TrimSpace(stdout))
	}
}

func TestVerdictCLIHelp(t *testing.T) {
	code, stdout, _ := runVerdictCapture(t)
	if code != 0 {
		t.Fatalf("verdict usage exit code = %d, want 0", code)
	}
	for _, want := range []string{"verdict record", "verdict list", "--sha", "--result", "--ledger-dir"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("usage output missing %q:\n%s", want, stdout)
		}
	}
	code, _, stderr := runVerdictCapture(t, "record", "-h")
	if code == 0 {
		t.Fatal("verdict record -h exit code = 0, want non-zero")
	}
	for _, want := range []string{"-sha", "-result", "-ledger-dir"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("record help missing %q:\n%s", want, stderr)
		}
	}
}
