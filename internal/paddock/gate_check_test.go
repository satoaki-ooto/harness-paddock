package paddock

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// gateCheckTestRepoKey resolves the canonical repo key for repo.
func gateCheckTestRepoKey(t *testing.T, repo string) string {
	t.Helper()
	key, err := ResolveRepoKey(context.Background(), repo)
	if err != nil {
		t.Fatalf("ResolveRepoKey(%q): %v", repo, err)
	}
	return key
}

// gateCheckTestHeadSHA returns the full commit SHA of repo's HEAD.
func gateCheckTestHeadSHA(t *testing.T, repo string) string {
	t.Helper()
	return gitRun(t, repo, "rev-parse", "HEAD")
}

// gateCheckTestRequest returns a baseline CheckGate request for run-1 on
// repo's HEAD against ledgerDir.
func gateCheckTestRequest(repo, ledgerDir string) GateCheckRequest {
	return GateCheckRequest{
		RunID:     "run-1",
		SHA:       "HEAD",
		LedgerDir: ledgerDir,
		CWD:       repo,
	}
}

// gateCheckTestVerdict builds a baseline verified fleet verdict event for
// run-1 on sha; tests mutate fields per case.
func gateCheckTestVerdict(eventID, ts, role, verdict, wiID, sha string) Event {
	return Event{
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

// gateCheckTestWriteEvent persists ev as one JSON file in the run's events
// dir so tests control ts/event_id deterministically.
func gateCheckTestWriteEvent(t *testing.T, ledgerDir, repoKey, runID string, ev Event) {
	t.Helper()
	dir, err := RunEventsDir(ledgerDir, repoKey, runID)
	if err != nil {
		t.Fatalf("RunEventsDir: %v", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ev.SchemaVersion = LedgerSchemaVersion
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

// gateCheckTestWriteWorkflow writes a minimal workflow file declaring the
// given gate_<name> frontmatter lines into dir.
func gateCheckTestWriteWorkflow(t *testing.T, dir, name string, gateLines ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("+++\nname = \"" + name + "\"\ndescription = \"gate check test\"\n")
	for _, line := range gateLines {
		b.WriteString(line + "\n")
	}
	b.WriteString("+++\n\nbody\n")
	if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckGatePassSHA1(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	sha := gateCheckTestHeadSHA(t, repo)
	repoKey := gateCheckTestRepoKey(t, repo)

	ev := gateCheckTestVerdict("evt-1-aaaa", gateTestTS1, "reviewer", "pass", "wi-1", sha)
	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1", ev)

	res, err := CheckGate(context.Background(), gateCheckTestRequest(repo, ledgerDir))
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if !res.Passed {
		t.Fatalf("Passed = false, failures = %+v", res.Failures)
	}
	if res.SchemaVersion != GateSchemaVersion || res.RunID != "run-1" {
		t.Fatalf("unexpected result identity: %+v", res)
	}
	if res.CommitSHA != sha || len(res.CommitSHA) != 40 {
		t.Fatalf("CommitSHA = %q, want normalized 40-hex %q", res.CommitSHA, sha)
	}
	if res.AllowAsserted {
		t.Fatal("AllowAsserted = true, want false")
	}
	if !slices.Equal(res.Requirements, []string{"reviewer:pass"}) {
		t.Fatalf("Requirements = %v, want default reviewer:pass", res.Requirements)
	}
	if len(res.Matched) != 1 {
		t.Fatalf("Matched = %+v, want exactly one entry", res.Matched)
	}
	m := res.Matched[0]
	if m.Role != "reviewer" || m.EventID != "evt-1-aaaa" || m.Verdict != "pass" ||
		m.Provenance != "verified" || m.OriginMode != "fleet" || m.CommitSHA != sha {
		t.Fatalf("unexpected matched event: %+v", m)
	}
	if len(res.Failures) != 0 {
		t.Fatalf("Failures = %+v, want none", res.Failures)
	}
}

func TestCheckGatePassSHA256(t *testing.T) {
	repo := initTestGitRepo(t, "sha256")
	ledgerDir := t.TempDir()
	sha := gateCheckTestHeadSHA(t, repo)
	repoKey := gateCheckTestRepoKey(t, repo)

	ev := gateCheckTestVerdict("evt-1-aaaa", gateTestTS1, "reviewer", "pass", "wi-1", sha)
	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1", ev)

	res, err := CheckGate(context.Background(), gateCheckTestRequest(repo, ledgerDir))
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if !res.Passed {
		t.Fatalf("Passed = false, failures = %+v", res.Failures)
	}
	if res.CommitSHA != sha || len(res.CommitSHA) != 64 {
		t.Fatalf("CommitSHA = %q, want normalized 64-hex %q", res.CommitSHA, sha)
	}
}

func TestCheckGateMissingVerdictFails(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	sha := gateCheckTestHeadSHA(t, repo)
	repoKey := gateCheckTestRepoKey(t, repo)

	// Non-candidate events must not satisfy the gate.
	swarm := gateCheckTestVerdict("evt-1-aaaa", gateTestTS1, "reviewer", "pass", "wi-1", sha)
	swarm.OriginMode = "swarm"
	memory := gateCheckTestVerdict("evt-2-bbbb", gateTestTS1, "reviewer", "pass", "wi-1", sha)
	memory.Kind = "memory"
	otherSHA := gateCheckTestVerdict("evt-3-cccc", gateTestTS1, "reviewer", "pass", "wi-1", strings.Repeat("b", 40))
	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1", swarm)
	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1", memory)
	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1", otherSHA)

	res, err := CheckGate(context.Background(), gateCheckTestRequest(repo, ledgerDir))
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if res.Passed {
		t.Fatal("Passed = true with no fleet verified verdict, want false")
	}
	if len(res.Failures) != 1 || res.Failures[0].Role != "reviewer" || res.Failures[0].Required != "pass" {
		t.Fatalf("Failures = %+v, want one reviewer:pass failure", res.Failures)
	}
}

func TestCheckGateSupersededByNewerFail(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	sha := gateCheckTestHeadSHA(t, repo)
	repoKey := gateCheckTestRepoKey(t, repo)

	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCheckTestVerdict("evt-1-aaaa", gateTestTS1, "reviewer", "pass", "wi-1", sha))
	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCheckTestVerdict("evt-2-bbbb", gateTestTS2, "reviewer", "fail", "wi-1", sha))

	res, err := CheckGate(context.Background(), gateCheckTestRequest(repo, ledgerDir))
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if res.Passed {
		t.Fatal("Passed = true, want false (newer fail supersedes pass)")
	}
	if len(res.Failures) != 1 || res.Failures[0].EventID != "evt-2-bbbb" || res.Failures[0].Verdict != "fail" {
		t.Fatalf("Failures = %+v, want the superseding fail event", res.Failures)
	}

	// A newer re-review pass supersedes the fail.
	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCheckTestVerdict("evt-3-cccc", gateTestTS3, "reviewer", "pass", "wi-1", sha))
	res, err = CheckGate(context.Background(), gateCheckTestRequest(repo, ledgerDir))
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if !res.Passed || res.Matched[0].EventID != "evt-3-cccc" {
		t.Fatalf("re-review pass not honored: %+v", res)
	}
}

func TestCheckGateWorkItemScoping(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	sha := gateCheckTestHeadSHA(t, repo)
	repoKey := gateCheckTestRepoKey(t, repo)

	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCheckTestVerdict("evt-1-aaaa", gateTestTS1, "reviewer", "pass", "wi-1", sha))
	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCheckTestVerdict("evt-2-bbbb", gateTestTS1, "reviewer", "pass", "wi-2", sha))

	// Omitting --wi evaluates across all WIs and echoes no wi_id.
	res, err := CheckGate(context.Background(), gateCheckTestRequest(repo, ledgerDir))
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if !res.Passed || res.WorkItemID != "" {
		t.Fatalf("unscoped check = %+v, want pass with empty wi_id", res)
	}

	// --wi scopes to that work item's verdicts only.
	req := gateCheckTestRequest(repo, ledgerDir)
	req.WorkItemID = "wi-2"
	res, err = CheckGate(context.Background(), req)
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if !res.Passed || res.WorkItemID != "wi-2" || res.Matched[0].WorkItemID != "wi-2" {
		t.Fatalf("wi-2 scoped check = %+v", res)
	}

	req.WorkItemID = "wi-9"
	res, err = CheckGate(context.Background(), req)
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if res.Passed {
		t.Fatal("Passed = true for --wi wi-9 with no matching verdicts")
	}
}

func TestCheckGateAssertedProvenance(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	sha := gateCheckTestHeadSHA(t, repo)
	repoKey := gateCheckTestRepoKey(t, repo)

	ev := gateCheckTestVerdict("evt-1-aaaa", gateTestTS1, "reviewer", "pass", "wi-1", sha)
	ev.Provenance = "asserted"
	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1", ev)

	res, err := CheckGate(context.Background(), gateCheckTestRequest(repo, ledgerDir))
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if res.Passed {
		t.Fatal("Passed = true with only an asserted verdict, want false")
	}
	if len(res.Failures) != 1 || !strings.Contains(res.Failures[0].Reason, "--allow-asserted") {
		t.Fatalf("Failures = %+v, want reason mentioning --allow-asserted", res.Failures)
	}

	req := gateCheckTestRequest(repo, ledgerDir)
	req.AllowAsserted = true
	res, err = CheckGate(context.Background(), req)
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if !res.Passed || !res.AllowAsserted || res.Matched[0].Provenance != "asserted" {
		t.Fatalf("--allow-asserted check = %+v, want pass on asserted verdict", res)
	}
}

func TestCheckGateRequirementPrecedence(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	sha := gateCheckTestHeadSHA(t, repo)
	repoKey := gateCheckTestRepoKey(t, repo)
	wfDir := t.TempDir()
	gateCheckTestWriteWorkflow(t, wfDir, "flow", `gate_push = ["security:pass"]`)

	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCheckTestVerdict("evt-1-aaaa", gateTestTS1, "reviewer", "pass", "wi-1", sha))
	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCheckTestVerdict("evt-2-bbbb", gateTestTS1, "security", "pass", "wi-1", sha))

	// Default: reviewer:pass.
	res, err := CheckGate(context.Background(), gateCheckTestRequest(repo, ledgerDir))
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if !slices.Equal(res.Requirements, []string{"reviewer:pass"}) {
		t.Fatalf("default Requirements = %v", res.Requirements)
	}

	// --workflow + --gate: the declared gate entries, echoed in the result.
	req := gateCheckTestRequest(repo, ledgerDir)
	req.Workflow = "flow"
	req.Gate = "push"
	req.WorkflowsDir = wfDir
	res, err = CheckGate(context.Background(), req)
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if !slices.Equal(res.Requirements, []string{"security:pass"}) {
		t.Fatalf("workflow Requirements = %v", res.Requirements)
	}
	if res.Workflow != "flow" || res.Gate != "push" {
		t.Fatalf("workflow/gate not echoed: %+v", res)
	}

	// --require overrides --workflow + --gate entirely: the workflow source
	// is never consulted (a missing workflows dir cannot fail the check).
	req.Require = []string{"coder:pass"}
	req.WorkflowsDir = filepath.Join(t.TempDir(), "missing")
	res, err = CheckGate(context.Background(), req)
	if err != nil {
		t.Fatalf("CheckGate with --require failed: %v", err)
	}
	if !slices.Equal(res.Requirements, []string{"coder:pass"}) {
		t.Fatalf("--require Requirements = %v", res.Requirements)
	}
}

func TestCheckGateWorkflowGateMultiRole(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	sha := gateCheckTestHeadSHA(t, repo)
	repoKey := gateCheckTestRepoKey(t, repo)
	wfDir := t.TempDir()
	gateCheckTestWriteWorkflow(t, wfDir, "flow",
		`gate_push = ["reviewer:pass", "security:pass"]`)

	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCheckTestVerdict("evt-1-aaaa", gateTestTS1, "reviewer", "pass", "wi-1", sha))

	req := gateCheckTestRequest(repo, ledgerDir)
	req.Workflow = "flow"
	req.Gate = "push"
	req.WorkflowsDir = wfDir

	// Only reviewer has a verdict: security is missing -> fail.
	res, err := CheckGate(context.Background(), req)
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if res.Passed {
		t.Fatal("Passed = true with only one of two required roles")
	}
	if !slices.Equal(res.Requirements, []string{"reviewer:pass", "security:pass"}) {
		t.Fatalf("Requirements = %v", res.Requirements)
	}
	if len(res.Matched) != 1 || res.Matched[0].Role != "reviewer" {
		t.Fatalf("Matched = %+v, want only reviewer", res.Matched)
	}
	if len(res.Failures) != 1 || res.Failures[0].Role != "security" {
		t.Fatalf("Failures = %+v, want only security", res.Failures)
	}

	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCheckTestVerdict("evt-2-bbbb", gateTestTS1, "security", "pass", "wi-1", sha))
	res, err = CheckGate(context.Background(), req)
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if !res.Passed || len(res.Matched) != 2 {
		t.Fatalf("two-role gate = %+v, want pass with two matched", res)
	}
}

func TestCheckGateRequireDedup(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	sha := gateCheckTestHeadSHA(t, repo)
	repoKey := gateCheckTestRepoKey(t, repo)

	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCheckTestVerdict("evt-1-aaaa", gateTestTS1, "reviewer", "pass", "wi-1", sha))

	req := gateCheckTestRequest(repo, ledgerDir)
	req.Require = []string{"reviewer:pass", "reviewer:pass", "security:pass", "security:pass"}
	res, err := CheckGate(context.Background(), req)
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if !slices.Equal(res.Requirements, []string{"reviewer:pass", "security:pass"}) {
		t.Fatalf("Requirements = %v, want deduplicated order-preserved list", res.Requirements)
	}
	if res.Passed {
		t.Fatal("Passed = true with security missing")
	}
	if len(res.Failures) != 1 || res.Failures[0].Role != "security" {
		t.Fatalf("Failures = %+v, want only the deduplicated security failure", res.Failures)
	}
}

func TestCheckGateWorkflowGateDedup(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	sha := gateCheckTestHeadSHA(t, repo)
	repoKey := gateCheckTestRepoKey(t, repo)
	wfDir := t.TempDir()
	gateCheckTestWriteWorkflow(t, wfDir, "flow",
		`gate_push = ["reviewer:pass", "reviewer:pass"]`)

	gateCheckTestWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCheckTestVerdict("evt-1-aaaa", gateTestTS1, "reviewer", "pass", "wi-1", sha))

	req := gateCheckTestRequest(repo, ledgerDir)
	req.Workflow = "flow"
	req.Gate = "push"
	req.WorkflowsDir = wfDir
	res, err := CheckGate(context.Background(), req)
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if !res.Passed || !slices.Equal(res.Requirements, []string{"reviewer:pass"}) {
		t.Fatalf("dedup gate = %+v, want single reviewer:pass requirement", res)
	}
}

func TestCheckGateUnknownWorkflow(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	wfDir := t.TempDir()

	req := gateCheckTestRequest(repo, ledgerDir)
	req.Workflow = "ghost"
	req.Gate = "push"
	req.WorkflowsDir = wfDir

	_, err := CheckGate(context.Background(), req)
	if err == nil {
		t.Fatal("CheckGate succeeded for unknown workflow, want ErrInvalidInput")
	}
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error %v is not ErrInvalidInput", err)
	}
}

func TestCheckGateUndefinedGate(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	wfDir := t.TempDir()
	gateCheckTestWriteWorkflow(t, wfDir, "flow",
		`gate_push = ["reviewer:pass"]`,
		`gate_empty = []`)

	for _, gate := range []string{"ghost", "empty"} {
		req := gateCheckTestRequest(repo, ledgerDir)
		req.Workflow = "flow"
		req.Gate = gate
		req.WorkflowsDir = wfDir
		_, err := CheckGate(context.Background(), req)
		if err == nil {
			t.Fatalf("gate %q: CheckGate succeeded, want ErrInvalidInput", gate)
		}
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("gate %q: error %v is not ErrInvalidInput", gate, err)
		}
	}
}

func TestCheckGateInvalidWorkflowGateEntry(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	wfDir := t.TempDir()
	gateCheckTestWriteWorkflow(t, wfDir, "flow",
		`gate_bad = ["reviewer:fail"]`)

	req := gateCheckTestRequest(repo, ledgerDir)
	req.Workflow = "flow"
	req.Gate = "bad"
	req.WorkflowsDir = wfDir

	_, err := CheckGate(context.Background(), req)
	if err == nil {
		t.Fatal("CheckGate succeeded for non-pass gate entry, want ErrInvalidInput")
	}
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error %v is not ErrInvalidInput", err)
	}
}

func TestCheckGateWorkflowsDirMissing(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()

	req := gateCheckTestRequest(repo, ledgerDir)
	req.Workflow = "flow"
	req.Gate = "push"
	req.WorkflowsDir = filepath.Join(t.TempDir(), "missing")

	_, err := CheckGate(context.Background(), req)
	if err == nil {
		t.Fatal("CheckGate succeeded with missing --workflows-dir, want error")
	}
	if errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing workflows dir error %v must not be ErrInvalidInput (exit 1)", err)
	}
}

func TestCheckGateInputValidation(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	base := gateCheckTestRequest(repo, ledgerDir)

	tests := []struct {
		name string
		mut  func(*GateCheckRequest)
	}{
		{"missing run", func(r *GateCheckRequest) { r.RunID = "" }},
		{"invalid run", func(r *GateCheckRequest) { r.RunID = "Bad Run" }},
		{"invalid wi", func(r *GateCheckRequest) { r.WorkItemID = "wi 1" }},
		{"missing sha", func(r *GateCheckRequest) { r.SHA = "" }},
		{"option-like sha", func(r *GateCheckRequest) { r.SHA = "--all" }},
		{"workflow without gate", func(r *GateCheckRequest) { r.Workflow = "flow" }},
		{"gate without workflow", func(r *GateCheckRequest) { r.Gate = "push" }},
		{"invalid workflow name", func(r *GateCheckRequest) { r.Workflow = "Bad Name"; r.Gate = "push" }},
		{"invalid gate name", func(r *GateCheckRequest) { r.Workflow = "flow"; r.Gate = "Bad Gate" }},
		{"require missing colon", func(r *GateCheckRequest) { r.Require = []string{"reviewer"} }},
		{"require non-pass", func(r *GateCheckRequest) { r.Require = []string{"reviewer:fail"} }},
		{"require empty", func(r *GateCheckRequest) { r.Require = []string{""} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := base
			tt.mut(&req)
			_, err := CheckGate(context.Background(), req)
			if err == nil {
				t.Fatalf("CheckGate(%s) succeeded, want ErrInvalidInput", tt.name)
			}
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("CheckGate(%s) error %v is not ErrInvalidInput", tt.name, err)
			}
		})
	}
}

func TestCheckGateSHAResolutionErrors(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	ctx := context.Background()

	t.Run("unresolvable sha", func(t *testing.T) {
		req := gateCheckTestRequest(repo, ledgerDir)
		req.SHA = strings.Repeat("0", 40)
		_, err := CheckGate(ctx, req)
		if err == nil {
			t.Fatal("CheckGate succeeded for nonexistent commit, want error")
		}
		if errors.Is(err, ErrInvalidInput) {
			t.Fatalf("unresolvable sha error %v must not be ErrInvalidInput (exit 1)", err)
		}
	})

	t.Run("non-commit sha", func(t *testing.T) {
		treeSHA := gitRun(t, repo, "rev-parse", "HEAD^{tree}")
		req := gateCheckTestRequest(repo, ledgerDir)
		req.SHA = treeSHA
		_, err := CheckGate(ctx, req)
		if err == nil {
			t.Fatal("CheckGate succeeded for non-commit object, want error")
		}
		if errors.Is(err, ErrInvalidInput) {
			t.Fatalf("non-commit sha error %v must not be ErrInvalidInput (exit 1)", err)
		}
	})

	t.Run("non-git cwd", func(t *testing.T) {
		req := gateCheckTestRequest(t.TempDir(), ledgerDir)
		_, err := CheckGate(ctx, req)
		if err == nil {
			t.Fatal("CheckGate succeeded outside a git repository, want error")
		}
		if errors.Is(err, ErrInvalidInput) {
			t.Fatalf("non-git error %v must not be ErrInvalidInput (exit 1)", err)
		}
	})

	t.Run("ref expression sha", func(t *testing.T) {
		req := gateCheckTestRequest(repo, ledgerDir)
		req.SHA = "HEAD~1"
		_, err := CheckGate(ctx, req)
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("ref-expression sha error %v is not ErrInvalidInput", err)
		}
	})
}

func TestCheckGateCorruptLedgerJSON(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()
	repoKey := gateCheckTestRepoKey(t, repo)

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

	_, err = CheckGate(context.Background(), gateCheckTestRequest(repo, ledgerDir))
	if err == nil {
		t.Fatal("CheckGate succeeded with corrupt ledger JSON, want error")
	}
	if errors.Is(err, ErrInvalidInput) {
		t.Fatalf("corrupt ledger error %v must not be ErrInvalidInput (exit 1)", err)
	}
}

func TestCheckGateReadOnly(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ledgerDir := t.TempDir()

	res, err := CheckGate(context.Background(), gateCheckTestRequest(repo, ledgerDir))
	if err != nil {
		t.Fatalf("CheckGate failed: %v", err)
	}
	if res.Passed {
		t.Fatal("Passed = true for a run with no events, want false")
	}

	// A missing run must leave the ledger root untouched: no directories
	// or files created anywhere under ledgerDir.
	entries, err := os.ReadDir(ledgerDir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", ledgerDir, err)
	}
	if len(entries) != 0 {
		t.Fatalf("ledger dir gained %d entries after read-only check: %+v", len(entries), entries)
	}
	if out := gitRun(t, repo, "status", "--porcelain"); out != "" {
		t.Fatalf("git status not clean after CheckGate:\n%s", out)
	}
}
