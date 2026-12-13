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

// gateCLIInitRepo creates a hermetic git repository with one commit inside
// t.TempDir() and returns its path. objectFormat is "sha1" or "sha256".
func gateCLIInitRepo(t *testing.T, objectFormat string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	args := []string{"init"}
	if objectFormat != "" && objectFormat != "sha1" {
		args = append(args, "--object-format="+objectFormat)
	}
	verdictGitRun(t, repo, args...)
	verdictGitRun(t, repo, "config", "user.name", "Paddock Test")
	verdictGitRun(t, repo, "config", "user.email", "paddock-test@example.com")
	verdictGitRun(t, repo, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	verdictGitRun(t, repo, "add", "README.md")
	verdictGitRun(t, repo, "commit", "-m", "initial commit")
	return repo
}

func gateCLIHeadSHA(t *testing.T, repo string) string {
	t.Helper()
	return verdictGitRun(t, repo, "rev-parse", "HEAD")
}

func gateCLIRepoKey(t *testing.T, repo string) string {
	t.Helper()
	key, err := paddock.ResolveRepoKey(context.Background(), repo)
	if err != nil {
		t.Fatalf("ResolveRepoKey(%q): %v", repo, err)
	}
	return key
}

func runGateCapture(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run("pdk", append([]string{"gate"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// gateCLIVerdict builds a baseline verified fleet verdict event for run-1.
func gateCLIVerdict(eventID, ts, role, verdict, wiID, sha string) paddock.Event {
	return paddock.Event{
		EventID:    eventID,
		Kind:       "verdict",
		Timestamp:  ts,
		RunID:      "run-1",
		WorkItemID: wiID,
		ActorRole:  role,
		OriginMode: "fleet",
		Provenance: "verified",
		Verdict:    verdict,
		CommitSHA:  sha,
		Target:     "wi",
	}
}

// gateCLIWriteEvent persists ev as one JSON file in the run's events dir so
// tests control ts/event_id deterministically.
func gateCLIWriteEvent(t *testing.T, ledgerDir, repoKey, runID string, ev paddock.Event) {
	t.Helper()
	dir, err := paddock.RunEventsDir(ledgerDir, repoKey, runID)
	if err != nil {
		t.Fatalf("RunEventsDir: %v", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ev.SchemaVersion = paddock.LedgerSchemaVersion
	data, err := json.MarshalIndent(ev, "", "  ")
	if err != nil {
		t.Fatalf("marshal event: %v", err)
	}
	data = append(data, '\n')
	name := ev.EventID
	if name == "" {
		name = "evt"
	}
	if err := os.WriteFile(filepath.Join(dir, name+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// gateCLIWriteWorkflow writes a minimal workflow file declaring the given
// gate_<name> frontmatter lines into dir.
func gateCLIWriteWorkflow(t *testing.T, dir, name string, gateLines ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("+++\nname = \"" + name + "\"\ndescription = \"gate cli test\"\n")
	for _, line := range gateLines {
		b.WriteString(line + "\n")
	}
	b.WriteString("+++\n\nbody\n")
	if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// gateCLICheckArgs returns the base `gate check` arguments for run-1 on
// repo's HEAD against ledgerDir.
func gateCLICheckArgs(ledgerDir string) []string {
	return []string{"check", "--run", "run-1", "--sha", "HEAD", "--ledger-dir", ledgerDir}
}

func gateCLIDecodeResult(t *testing.T, stdout string) map[string]any {
	t.Helper()
	var res map[string]any
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("stdout is not a JSON gate result: %v\n%s", err, stdout)
	}
	return res
}

func TestGateCLIPassJSON(t *testing.T) {
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()
	sha := gateCLIHeadSHA(t, repo)
	repoKey := gateCLIRepoKey(t, repo)

	gateCLIWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCLIVerdict("evt-1-aaaa", "2026-12-13T10:00:00Z", "reviewer", "pass", "wi-1", sha))

	args := append(gateCLICheckArgs(ledgerDir), "--wi", "wi-1", "--json")
	code, stdout, stderr := runGateCapture(t, args...)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	res := gateCLIDecodeResult(t, stdout)
	if res["schema_version"] != float64(1) {
		t.Fatalf("schema_version = %v", res["schema_version"])
	}
	if res["passed"] != true {
		t.Fatalf("passed = %v, want true\n%s", res["passed"], stdout)
	}
	if res["run_id"] != "run-1" || res["wi_id"] != "wi-1" {
		t.Fatalf("run_id/wi_id = %v/%v", res["run_id"], res["wi_id"])
	}
	if res["commit_sha"] != sha {
		t.Fatalf("commit_sha = %v, want normalized %s", res["commit_sha"], sha)
	}
	if res["allow_asserted"] != false {
		t.Fatalf("allow_asserted = %v, want explicit false", res["allow_asserted"])
	}
	reqs, ok := res["requirements"].([]any)
	if !ok || len(reqs) != 1 || reqs[0] != "reviewer:pass" {
		t.Fatalf("requirements = %v", res["requirements"])
	}
	matched, ok := res["matched"].([]any)
	if !ok || len(matched) != 1 {
		t.Fatalf("matched = %v", res["matched"])
	}
	m, ok := matched[0].(map[string]any)
	if !ok {
		t.Fatalf("matched[0] is not an object: %v", matched[0])
	}
	for k, want := range map[string]any{
		"role":        "reviewer",
		"event_id":    "evt-1-aaaa",
		"ts":          "2026-12-13T10:00:00Z",
		"verdict":     "pass",
		"provenance":  "verified",
		"wi_id":       "wi-1",
		"commit_sha":  sha,
		"origin_mode": "fleet",
	} {
		if m[k] != want {
			t.Fatalf("matched[0][%q] = %v, want %v\n%s", k, m[k], want, stdout)
		}
	}
	failures, ok := res["failures"].([]any)
	if !ok || len(failures) != 0 {
		t.Fatalf("failures = %v, want []", res["failures"])
	}
	for _, absent := range []string{"workflow", "gate"} {
		if _, ok := res[absent]; ok {
			t.Fatalf("%s must be omitted when unset:\n%s", absent, stdout)
		}
	}
}

func TestGateCLIFailJSON(t *testing.T) {
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	code, stdout, stderr := runGateCapture(t, append(gateCLICheckArgs(ledgerDir), "--json")...)
	if code != 3 {
		t.Fatalf("exit code = %d, want 3\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	res := gateCLIDecodeResult(t, stdout)
	if res["passed"] != false {
		t.Fatalf("passed = %v, want false", res["passed"])
	}
	failures, ok := res["failures"].([]any)
	if !ok || len(failures) != 1 {
		t.Fatalf("failures = %v, want one entry", res["failures"])
	}
	f, ok := failures[0].(map[string]any)
	if !ok || f["role"] != "reviewer" || f["required"] != "pass" {
		t.Fatalf("failure entry = %v", failures[0])
	}
	if f["reason"] == "" {
		t.Fatalf("failure reason is empty: %v", f)
	}
}

func TestGateCLITextOutput(t *testing.T) {
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()
	sha := gateCLIHeadSHA(t, repo)
	repoKey := gateCLIRepoKey(t, repo)

	gateCLIWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCLIVerdict("evt-1-aaaa", "2026-12-13T10:00:00Z", "reviewer", "pass", "wi-1", sha))

	code, stdout, stderr := runGateCapture(t, gateCLICheckArgs(ledgerDir)...)
	if code != 0 {
		t.Fatalf("pass exit code = %d, stderr:\n%s", code, stderr)
	}
	for _, want := range []string{"PASSED", "run=run-1", "commit_sha=" + sha, "reviewer", "evt-1-aaaa"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("text output missing %q:\n%s", want, stdout)
		}
	}

	code, stdout, stderr = runGateCapture(t,
		"check", "--run", "run-9", "--sha", "HEAD", "--ledger-dir", ledgerDir)
	if code != 3 {
		t.Fatalf("fail exit code = %d, want 3\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	for _, want := range []string{"FAILED", "run=run-9", "reviewer"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("fail text output missing %q:\n%s", want, stdout)
		}
	}
}

func TestGateCLIAllowAsserted(t *testing.T) {
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()
	sha := gateCLIHeadSHA(t, repo)
	repoKey := gateCLIRepoKey(t, repo)

	ev := gateCLIVerdict("evt-1-aaaa", "2026-12-13T10:00:00Z", "reviewer", "pass", "wi-1", sha)
	ev.Provenance = "asserted"
	gateCLIWriteEvent(t, ledgerDir, repoKey, "run-1", ev)

	code, stdout, stderr := runGateCapture(t, append(gateCLICheckArgs(ledgerDir), "--json")...)
	if code != 3 {
		t.Fatalf("asserted-only exit code = %d, want 3\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	res := gateCLIDecodeResult(t, stdout)
	if res["allow_asserted"] != false || res["passed"] != false {
		t.Fatalf("unexpected result: %v", res)
	}

	code, stdout, stderr = runGateCapture(t, append(gateCLICheckArgs(ledgerDir), "--allow-asserted", "--json")...)
	if code != 0 {
		t.Fatalf("--allow-asserted exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	res = gateCLIDecodeResult(t, stdout)
	if res["passed"] != true || res["allow_asserted"] != true {
		t.Fatalf("unexpected result: %v", res)
	}
	matched := res["matched"].([]any)[0].(map[string]any)
	if matched["provenance"] != "asserted" {
		t.Fatalf("matched provenance = %v, want asserted", matched["provenance"])
	}
}

func TestGateCLIWIScoping(t *testing.T) {
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()
	sha := gateCLIHeadSHA(t, repo)
	repoKey := gateCLIRepoKey(t, repo)

	gateCLIWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCLIVerdict("evt-1-aaaa", "2026-12-13T10:00:00Z", "reviewer", "pass", "wi-1", sha))
	gateCLIWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCLIVerdict("evt-2-bbbb", "2026-12-13T10:00:00Z", "reviewer", "pass", "wi-2", sha))

	// --wi omitted: verdicts across all WIs count.
	code, stdout, stderr := runGateCapture(t, append(gateCLICheckArgs(ledgerDir), "--json")...)
	if code != 0 {
		t.Fatalf("unscoped exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	res := gateCLIDecodeResult(t, stdout)
	if _, ok := res["wi_id"]; ok {
		t.Fatalf("wi_id must be omitted when --wi is unset:\n%s", stdout)
	}

	// --wi wi-2: only that work item's verdict counts.
	code, stdout, stderr = runGateCapture(t, append(gateCLICheckArgs(ledgerDir), "--wi", "wi-2", "--json")...)
	if code != 0 {
		t.Fatalf("wi-2 exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	res = gateCLIDecodeResult(t, stdout)
	if res["wi_id"] != "wi-2" {
		t.Fatalf("wi_id = %v, want wi-2", res["wi_id"])
	}
	matched := res["matched"].([]any)[0].(map[string]any)
	if matched["wi_id"] != "wi-2" || matched["event_id"] != "evt-2-bbbb" {
		t.Fatalf("matched = %v, want the wi-2 event", matched)
	}

	code, _, stderr = runGateCapture(t, append(gateCLICheckArgs(ledgerDir), "--wi", "wi-9", "--json")...)
	if code != 3 {
		t.Fatalf("wi-9 exit code = %d, want 3\nstderr:\n%s", code, stderr)
	}
}

func TestGateCLISHA256(t *testing.T) {
	repo := gateCLIInitRepo(t, "sha256")
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()
	sha := gateCLIHeadSHA(t, repo)
	repoKey := gateCLIRepoKey(t, repo)

	gateCLIWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCLIVerdict("evt-1-aaaa", "2026-12-13T10:00:00Z", "reviewer", "pass", "wi-1", sha))

	code, stdout, stderr := runGateCapture(t, append(gateCLICheckArgs(ledgerDir), "--json")...)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	res := gateCLIDecodeResult(t, stdout)
	if res["commit_sha"] != sha || len(sha) != 64 {
		t.Fatalf("commit_sha = %v, want 64-hex %s", res["commit_sha"], sha)
	}
}

func TestGateCLIRequirePrecedence(t *testing.T) {
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()
	sha := gateCLIHeadSHA(t, repo)
	repoKey := gateCLIRepoKey(t, repo)
	wfDir := t.TempDir()
	gateCLIWriteWorkflow(t, wfDir, "flow", `gate_push = ["security:pass"]`)

	gateCLIWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCLIVerdict("evt-1-aaaa", "2026-12-13T10:00:00Z", "reviewer", "pass", "wi-1", sha))
	gateCLIWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCLIVerdict("evt-2-bbbb", "2026-12-13T10:00:00Z", "security", "pass", "wi-1", sha))

	// --workflow + --gate resolves the declared gate entries.
	code, stdout, stderr := runGateCapture(t,
		"check", "--run", "run-1", "--sha", "HEAD", "--ledger-dir", ledgerDir,
		"--workflow", "flow", "--gate", "push", "--workflows-dir", wfDir, "--json")
	if code != 0 {
		t.Fatalf("workflow gate exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	res := gateCLIDecodeResult(t, stdout)
	if res["workflow"] != "flow" || res["gate"] != "push" {
		t.Fatalf("workflow/gate not echoed: %v", res)
	}
	reqs := res["requirements"].([]any)
	if len(reqs) != 1 || reqs[0] != "security:pass" {
		t.Fatalf("requirements = %v, want [security:pass]", res["requirements"])
	}

	// Explicit --require overrides --workflow + --gate (and dedupes).
	code, stdout, stderr = runGateCapture(t,
		"check", "--run", "run-1", "--sha", "HEAD", "--ledger-dir", ledgerDir,
		"--workflow", "flow", "--gate", "push", "--workflows-dir", wfDir,
		"--require", "reviewer:pass", "--require", "reviewer:pass",
		"--require", "security:pass", "--json")
	if code != 0 {
		t.Fatalf("--require exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	res = gateCLIDecodeResult(t, stdout)
	reqs = res["requirements"].([]any)
	if len(reqs) != 2 || reqs[0] != "reviewer:pass" || reqs[1] != "security:pass" {
		t.Fatalf("requirements = %v, want deduplicated [reviewer:pass security:pass]", res["requirements"])
	}

	// Default (no --require, no --workflow/--gate) is reviewer:pass.
	code, stdout, stderr = runGateCapture(t, append(gateCLICheckArgs(ledgerDir), "--json")...)
	if code != 0 {
		t.Fatalf("default exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	res = gateCLIDecodeResult(t, stdout)
	reqs = res["requirements"].([]any)
	if len(reqs) != 1 || reqs[0] != "reviewer:pass" {
		t.Fatalf("default requirements = %v, want [reviewer:pass]", res["requirements"])
	}
}

func TestGateCLIWorkflowGateErrors(t *testing.T) {
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()
	wfDir := t.TempDir()
	gateCLIWriteWorkflow(t, wfDir, "flow", `gate_push = ["reviewer:pass"]`)

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unpaired gate", []string{"--gate", "push"}, "--workflow"},
		{"unpaired workflow", []string{"--workflow", "flow"}, "--gate"},
		{"unknown workflow", []string{"--workflow", "ghost", "--gate", "push", "--workflows-dir", wfDir}, "workflow"},
		{"undefined gate", []string{"--workflow", "flow", "--gate", "ghost", "--workflows-dir", wfDir}, "gate"},
		{"missing workflows dir", []string{"--workflow", "flow", "--gate", "push", "--workflows-dir", filepath.Join(t.TempDir(), "missing")}, "workflows dir"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"check", "--run", "run-1", "--sha", "HEAD", "--ledger-dir", ledgerDir, "--json"}, tt.args...)
			code, stdout, stderr := runGateCapture(t, args...)
			wantCode := 2
			if tt.name == "missing workflows dir" {
				wantCode = 1
			}
			if code != wantCode {
				t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, wantCode, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout on exit %d, got:\n%s", wantCode, stdout)
			}
			if !strings.Contains(stderr, tt.want) {
				t.Fatalf("stderr %q must mention %q", stderr, tt.want)
			}
		})
	}
}

func TestGateCLIInputErrors(t *testing.T) {
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	tests := []struct {
		name string
		args []string
	}{
		{"missing run", []string{"check", "--sha", "HEAD", "--ledger-dir", ledgerDir}},
		{"invalid run", []string{"check", "--run", "Bad Run", "--sha", "HEAD", "--ledger-dir", ledgerDir}},
		{"invalid wi", []string{"check", "--run", "run-1", "--wi", "wi 1", "--sha", "HEAD", "--ledger-dir", ledgerDir}},
		{"missing sha", []string{"check", "--run", "run-1", "--ledger-dir", ledgerDir}},
		{"option-like sha", []string{"check", "--run", "run-1", "--sha", "--all", "--ledger-dir", ledgerDir}},
		{"require missing colon", []string{"check", "--run", "run-1", "--sha", "HEAD", "--ledger-dir", ledgerDir, "--require", "reviewer"}},
		{"require non-pass", []string{"check", "--run", "run-1", "--sha", "HEAD", "--ledger-dir", ledgerDir, "--require", "reviewer:fail"}},
		{"require empty", []string{"check", "--run", "run-1", "--sha", "HEAD", "--ledger-dir", ledgerDir, "--require", ""}},
		{"extra positional", []string{"check", "--run", "run-1", "--sha", "HEAD", "--ledger-dir", ledgerDir, "extra"}},
		{"unknown gate subcommand", []string{"bogus"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// --json goes right after the subcommand so flag parsing always
			// reaches it before any positional argument.
			args := append([]string{tt.args[0], "--json"}, tt.args[1:]...)
			code, stdout, stderr := runGateCapture(t, args...)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout on exit 2 with --json, got:\n%s", stdout)
			}
			if stderr == "" {
				t.Fatal("expected a stderr message")
			}
		})
	}
}

func TestGateCLIRuntimeErrors(t *testing.T) {
	repo := gateCLIInitRepo(t, "sha1")
	ledgerDir := t.TempDir()

	t.Run("non-git cwd", func(t *testing.T) {
		t.Chdir(t.TempDir())
		code, stdout, stderr := runGateCapture(t,
			"check", "--run", "run-1", "--sha", "HEAD", "--ledger-dir", ledgerDir, "--json")
		if code != 1 {
			t.Fatalf("exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
		if stdout != "" {
			t.Fatalf("expected empty stdout on exit 1 with --json, got:\n%s", stdout)
		}
	})

	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")

	t.Run("unresolvable sha", func(t *testing.T) {
		code, stdout, stderr := runGateCapture(t,
			"check", "--run", "run-1", "--sha", strings.Repeat("0", 40), "--ledger-dir", ledgerDir, "--json")
		if code != 1 {
			t.Fatalf("exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
		if stdout != "" {
			t.Fatalf("expected empty stdout on exit 1 with --json, got:\n%s", stdout)
		}
	})

	t.Run("non-commit sha", func(t *testing.T) {
		treeSHA := verdictGitRun(t, repo, "rev-parse", "HEAD^{tree}")
		code, stdout, stderr := runGateCapture(t,
			"check", "--run", "run-1", "--sha", treeSHA, "--ledger-dir", ledgerDir, "--json")
		if code != 1 {
			t.Fatalf("exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
		if stdout != "" {
			t.Fatalf("expected empty stdout on exit 1 with --json, got:\n%s", stdout)
		}
	})

	t.Run("corrupt ledger json", func(t *testing.T) {
		repoKey := gateCLIRepoKey(t, repo)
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
		code, stdout, stderr := runGateCapture(t,
			"check", "--run", "run-1", "--sha", "HEAD", "--ledger-dir", ledgerDir, "--json")
		if code != 1 {
			t.Fatalf("exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
		if stdout != "" {
			t.Fatalf("expected empty stdout on exit 1 with --json, got:\n%s", stdout)
		}
	})
}

func TestGateCLIReadOnly(t *testing.T) {
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")
	ledgerDir := t.TempDir()

	code, _, stderr := runGateCapture(t, gateCLICheckArgs(ledgerDir)...)
	if code != 3 {
		t.Fatalf("exit code = %d, want 3\nstderr:\n%s", code, stderr)
	}
	entries, err := os.ReadDir(ledgerDir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", ledgerDir, err)
	}
	if len(entries) != 0 {
		t.Fatalf("ledger dir gained %d entries after gate check: %+v", len(entries), entries)
	}
}
