package cli

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Phase 2b approval-history walkthrough suite (openspec change
// 63-approval-history-workflow, WI-2). The tests drive the shipped
// `pdk approval record|list`, `pdk memory add|list`, and
// `pdk workflow validate` CLI surface in-process against hermetic fixtures:
// no Herdr, no network, no user-level config. Walkthrough 1 simulates an
// in-run Git prefix prompt inside a scratch repository; walkthrough 2
// simulates an out-of-run workspace trust prompt outside Git; both share one
// isolated ledger root so an external reader can inspect the pair.

// approvalWalkthroughCanaries returns the simulated raw prompt strings — a
// raw command with arguments, a filesystem path, dialog text, and a
// permission rule — that exist only in the fictional interactions. None may
// ever reach a CLI argument slice, a persisted ledger file, or CLI JSON
// output.
func approvalWalkthroughCanaries() []string {
	return []string{
		"wt-raw-cmd git push --force-with-lease origin HEAD:main",
		"wt-raw-path /srv/wt-secrets/prod-token.json",
		"wt-raw-dialog Allow command? [once] [session] [persistent] [deny]",
		`wt-raw-rule Bash(git push --force-with-lease:*)`,
	}
}

// approvalWalkthroughScanStrings fails when any canary appears in any of the
// given texts for the named surface.
func approvalWalkthroughScanStrings(t *testing.T, canaries []string, surface string, texts ...string) {
	t.Helper()
	for _, text := range texts {
		for _, canary := range canaries {
			if strings.Contains(text, canary) {
				t.Fatalf("%s contains simulated raw prompt canary %q", surface, canary)
			}
		}
	}
}

// approvalWalkthroughScanTree fails when any canary appears in any regular
// file under root. The isolated ledger root holds the approval events stream,
// the repo-correlation key, and the run ledger, so one walk covers every
// persisted surface the spec names.
func approvalWalkthroughScanTree(t *testing.T, root string, canaries []string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, canary := range canaries {
			if strings.Contains(string(data), canary) {
				t.Fatalf("persisted file %s contains simulated raw prompt canary %q", path, canary)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan ledger tree %s: %v", root, err)
	}
}

// approvalWalkthroughStringSlice decodes a JSON array-of-strings field such
// as a memory event's refs.
func approvalWalkthroughStringSlice(t *testing.T, v any) []string {
	t.Helper()
	arr, ok := v.([]any)
	if !ok {
		t.Fatalf("expected JSON string array, got %T: %v", v, v)
	}
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		s, ok := e.(string)
		if !ok {
			t.Fatalf("expected string array element, got %T: %v", e, e)
		}
		out = append(out, s)
	}
	return out
}

func approvalWalkthroughContains(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

// TestApprovalWalkthroughEndToEnd replays both Phase 2b reference
// walkthroughs against one isolated ledger root and verifies the external
// reader contract: one record per interaction, a cleanly partitioned known
// disagreement versus unknown outcome, optional Memory linkage by event ID,
// sensitive-content exclusion, and failure surfacing without append or echo.
func TestApprovalWalkthroughEndToEnd(t *testing.T) {
	const runID = "run-walkthrough-1"
	ledgerDir := t.TempDir()

	// Walkthrough 1 runs inside a scratch git checkout so --repo-context can
	// attach the opaque correlation key; walkthrough 2 runs outside Git.
	repo := filepath.Join(t.TempDir(), "walkthrough-repo")
	approvalCLITestInitRepo(t, repo)
	nonGit := t.TempDir()
	memoryGitCeiling(t, nonGit)

	t.Setenv("HERDR_ENV", "")
	t.Setenv("HERDR_PANE_ID", "")
	t.Setenv("PADDOCK_RUN_ID", "")
	t.Setenv("PADDOCK_LEDGER_DIR", "")

	canaries := approvalWalkthroughCanaries()

	// Every CLI invocation's argument slice and stdout is collected so the
	// sensitive-content scan covers exactly what an operator typed and what
	// the CLI printed.
	var argv [][]string
	var stdoutTexts []string
	recordApproval := func(stdin string, args ...string) (int, string, string) {
		t.Helper()
		argv = append(argv, append([]string{"approval"}, args...))
		code, stdout, stderr := approvalCLITestCapture(t, stdin, args...)
		stdoutTexts = append(stdoutTexts, stdout)
		return code, stdout, stderr
	}
	memoryCmd := func(args ...string) (int, string, string) {
		t.Helper()
		argv = append(argv, append([]string{"memory"}, args...))
		code, stdout, stderr := runMemoryCapture(t, args...)
		stdoutTexts = append(stdoutTexts, stdout)
		return code, stdout, stderr
	}

	// Walkthrough 1 — simulated in-run Git prefix prompt. The observer
	// recommends "once"; the human answers the prompt directly and reports
	// choosing "session" (human_report). The effective permission rule is
	// unconfirmed, so every effective_scope dimension stays "unknown".
	t.Chdir(repo)
	payloadGit := approvalCLITestPayload(t, func(m map[string]any) {
		m["choice"] = "session"
		m["choice_source"] = "human_report"
		m["subject"] = map[string]any{"run_id": runID, "role": "coder"}
	})
	code, stdout, stderr := recordApproval(payloadGit,
		"record", "--repo-context", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("walkthrough 1 record exit = %d, stderr:\n%s", code, stderr)
	}
	event1 := approvalCLITestDecodeEvent(t, stdout)
	w1EventID, _ := event1["event_id"].(string)
	if !approvalCLITestEventIDRe.MatchString(w1EventID) {
		t.Fatalf("event_id %q does not match %s", w1EventID, approvalCLITestEventIDRe)
	}
	if repoKey, _ := event1["repository"].(string); !approvalCLITestRepoKeyRe.MatchString(repoKey) {
		t.Fatalf("repository %q does not match %s", repoKey, approvalCLITestRepoKeyRe)
	}

	// Optional non-sensitive run memory note cross-referencing the approval
	// event by its exact event_id.
	memoryBody := "Human chose broader session approval than once recommendation; review git prefix rules in retrospective."
	code, stdout, stderr = memoryCmd("add",
		"--type", "decision", "--body", memoryBody,
		"--ref", w1EventID, "--run", runID,
		"--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("memory add exit = %d, stderr:\n%s", code, stderr)
	}
	addRefs := approvalWalkthroughStringSlice(t, memoryDecodeEvent(t, stdout)["refs"])
	if !approvalWalkthroughContains(addRefs, w1EventID) {
		t.Fatalf("memory add refs = %v, want event_id %s", addRefs, w1EventID)
	}

	// `pdk memory list --run <run_id> --json` returns the note with refs
	// containing the exact approval event_id. cwd stays inside the scratch
	// repo so the run-ledger repo key resolves identically to the add.
	code, stdout, stderr = memoryCmd("list", "--run", runID, "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("memory list exit = %d, stderr:\n%s", code, stderr)
	}
	memEvents := verdictDecodeEvents(t, stdout)
	if len(memEvents) != 1 {
		t.Fatalf("memory list got %d events, want 1:\n%s", len(memEvents), stdout)
	}
	memEv := memEvents[0]
	for k, want := range map[string]any{
		"kind":        "memory",
		"memory_type": "decision",
		"body":        memoryBody,
		"run_id":      runID,
	} {
		if memEv[k] != want {
			t.Fatalf("memory event[%q] = %v, want %v", k, memEv[k], want)
		}
	}
	memRefs := approvalWalkthroughStringSlice(t, memEv["refs"])
	if !approvalWalkthroughContains(memRefs, w1EventID) {
		t.Fatalf("memory list refs = %v, want event_id %s", memRefs, w1EventID)
	}

	// The note persisted under <ledger-root>/<repo-key>/runs/<run_id>/.
	runEventFiles, err := filepath.Glob(filepath.Join(ledgerDir, "*", "runs", runID, "events", "*.json"))
	if err != nil || len(runEventFiles) != 1 {
		t.Fatalf("run ledger event files = %v (err %v), want exactly 1 memory event file", runEventFiles, err)
	}

	// Walkthrough 2 — simulated out-of-run workspace trust prompt. Outside
	// Git with HERDR_ENV unset: no --repo-context, no subject, the observer
	// saw only resumed work and asks no follow-up questions; the unknown
	// outcome is recorded as-is.
	t.Chdir(nonGit)
	payloadTrust := approvalCLITestPayload(t, func(m map[string]any) {
		m["request_kind"] = "workspace_trust"
		m["operation"] = "unknown"
		m["offered"] = nil
		m["recommendation"] = "none"
		m["choice"] = "unknown"
		m["choice_source"] = "unknown"
		m["effective_scope"] = map[string]any{
			"duration": "unknown",
			"match":    "unknown",
			"target":   "worktree",
		}
	})
	code, stdout, stderr = recordApproval(payloadTrust,
		"record", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("walkthrough 2 record exit = %d, stderr:\n%s", code, stderr)
	}
	trust := approvalCLITestDecodeEvent(t, stdout)
	w2EventID, _ := trust["event_id"].(string)
	if !approvalCLITestEventIDRe.MatchString(w2EventID) {
		t.Fatalf("event_id %q does not match %s", w2EventID, approvalCLITestEventIDRe)
	}
	if v, ok := trust["offered"]; !ok || v != nil {
		t.Fatalf("walkthrough 2 offered = %v (key present=%v), want null", v, ok)
	}
	for _, absent := range []string{"subject", "repository"} {
		if _, ok := trust[absent]; ok {
			t.Fatalf("walkthrough 2 event must not contain %q: %v", absent, trust)
		}
	}

	// External reader: `pdk approval list --json` over the shared ledger
	// root returns one record per interaction.
	code, stdout, stderr = recordApproval("",
		"list", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("approval list exit = %d, stderr:\n%s", code, stderr)
	}
	events := approvalCLITestDecodeEvents(t, stdout)
	if len(events) != 2 {
		t.Fatalf("approval list got %d records, want 2 (1 per interaction):\n%s", len(events), stdout)
	}
	requestKindCounts := map[string]int{}
	for _, ev := range events {
		rk, _ := ev["request_kind"].(string)
		requestKindCounts[rk]++
	}
	if requestKindCounts["command"] != 1 || requestKindCounts["workspace_trust"] != 1 {
		t.Fatalf("request_kind counts = %v, want command=1 workspace_trust=1", requestKindCounts)
	}
	if w1EventID == w2EventID {
		t.Fatalf("walkthrough event_ids are not distinct: %q", w1EventID)
	}
	listedIDs := map[string]bool{}
	for _, ev := range events {
		id, _ := ev["event_id"].(string)
		listedIDs[id] = true
	}
	if len(listedIDs) != 2 || !listedIDs[w1EventID] || !listedIDs[w2EventID] {
		t.Fatalf("listed event_ids = %v, want exactly {%s, %s}", listedIDs, w1EventID, w2EventID)
	}

	// Partition comparable known outcomes from unknown outcomes using only
	// the recorded fields — the unknown outcome needed no follow-up.
	var known, unknownOutcome []map[string]any
	for _, ev := range events {
		rec, _ := ev["recommendation"].(string)
		choice, _ := ev["choice"].(string)
		switch {
		case choice == "unknown":
			unknownOutcome = append(unknownOutcome, ev)
		case rec != "none" && rec != "unknown":
			known = append(known, ev)
		default:
			t.Fatalf("event fits neither known nor unknown partition: %v", ev)
		}
	}
	if len(known) != 1 || len(unknownOutcome) != 1 {
		t.Fatalf("partition = %d known / %d unknown, want 1/1:\n%s", len(known), len(unknownOutcome), stdout)
	}

	// The single known record carries the recommendation-vs-choice
	// disagreement while effective_scope stays fully unknown — the external
	// reader sees the disagreement without assuming which permission took
	// effect.
	gitEvent := known[0]
	if gitEvent["event_id"] != w1EventID {
		t.Fatalf("walkthrough 1 listed event_id = %v, want record event_id %s", gitEvent["event_id"], w1EventID)
	}
	for k, want := range map[string]any{
		"harness":        "agy",
		"request_kind":   "command",
		"operation":      "git",
		"recommendation": "once",
		"choice":         "session",
		"choice_source":  "human_report",
	} {
		if gitEvent[k] != want {
			t.Fatalf("walkthrough 1 event[%q] = %v, want %v (%v)", k, gitEvent[k], want, gitEvent)
		}
	}
	gitScope, ok := gitEvent["effective_scope"].(map[string]any)
	if !ok {
		t.Fatalf("walkthrough 1 effective_scope is not an object: %v", gitEvent["effective_scope"])
	}
	for _, dim := range []string{"duration", "match", "target"} {
		if gitScope[dim] != "unknown" {
			t.Fatalf("walkthrough 1 effective_scope[%q] = %v, want unknown (no assumed permission)", dim, gitScope[dim])
		}
	}
	subject, ok := gitEvent["subject"].(map[string]any)
	if !ok || subject["run_id"] != runID || subject["role"] != "coder" {
		t.Fatalf("walkthrough 1 subject = %v, want run_id=%s role=coder", gitEvent["subject"], runID)
	}
	if repoKey, _ := gitEvent["repository"].(string); !approvalCLITestRepoKeyRe.MatchString(repoKey) {
		t.Fatalf("walkthrough 1 repository %q does not match %s", repoKey, approvalCLITestRepoKeyRe)
	}
	offered, ok := gitEvent["offered"].([]any)
	if !ok || len(offered) != 4 {
		t.Fatalf("walkthrough 1 offered = %v, want 4 options", gitEvent["offered"])
	}
	wantOffered := []struct{ choice, match string }{
		{"once", ""},
		{"session", "prefix"},
		{"persistent", "prefix"},
		{"deny", ""},
	}
	for i, w := range wantOffered {
		choice, match := approvalCLITestOfferedOption(t, offered[i])
		if choice != w.choice || match != w.match {
			t.Fatalf("walkthrough 1 offered[%d] = (%q, %q), want (%q, %q); full=%v",
				i, choice, match, w.choice, w.match, offered)
		}
	}

	// The single unknown record preserves choice/choice_source "unknown"
	// and a partially known scope (target worktree) with offered null.
	trustEvent := unknownOutcome[0]
	if trustEvent["event_id"] != w2EventID {
		t.Fatalf("walkthrough 2 listed event_id = %v, want record event_id %s", trustEvent["event_id"], w2EventID)
	}
	for k, want := range map[string]any{
		"harness":        "agy",
		"request_kind":   "workspace_trust",
		"operation":      "unknown",
		"recommendation": "none",
		"choice":         "unknown",
		"choice_source":  "unknown",
	} {
		if trustEvent[k] != want {
			t.Fatalf("walkthrough 2 event[%q] = %v, want %v (%v)", k, trustEvent[k], want, trustEvent)
		}
	}
	if v, ok := trustEvent["offered"]; !ok || v != nil {
		t.Fatalf("walkthrough 2 listed offered = %v (key present=%v), want null", v, ok)
	}
	trustScope, ok := trustEvent["effective_scope"].(map[string]any)
	if !ok {
		t.Fatalf("walkthrough 2 effective_scope is not an object: %v", trustEvent["effective_scope"])
	}
	for dim, want := range map[string]string{"duration": "unknown", "match": "unknown", "target": "worktree"} {
		if trustScope[dim] != want {
			t.Fatalf("walkthrough 2 effective_scope[%q] = %v, want %q", dim, trustScope[dim], want)
		}
	}
	for _, absent := range []string{"subject", "repository"} {
		if _, ok := trustEvent[absent]; ok {
			t.Fatalf("walkthrough 2 listed event must not contain %q: %v", absent, trustEvent)
		}
	}

	// Recording failure surfacing: every simulated raw prompt string is
	// smuggled through a rejected payload — an unsupported top-level field,
	// an out-of-enum scalar, an out-of-enum offered option, and a subject
	// identifier that fails the identifier pattern — so each canary enters
	// CLI/payload processing. Every submission exits 2 before any I/O: no
	// appended event, the two walkthrough records stay intact, stderr
	// visibly reports the schema-constant failure, and the rejected canary
	// is never echoed.
	filesBefore := len(approvalCLITestEventFiles(t, ledgerDir))

	// Snapshot the full list --json output before the rejections so the
	// post-rejection read can be compared byte-for-byte.
	code, preRejectJSON, stderr := recordApproval("",
		"list", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("pre-rejection list exit = %d, stderr:\n%s", code, stderr)
	}

	rejectedPayloads := []struct {
		name       string
		payload    string
		wantStderr string
	}{
		{"unsupported top-level field", approvalCLITestPayload(t, func(m map[string]any) {
			m["command"] = canaries[0]
		}), `unsupported field in top-level object`},
		{"out-of-enum operation", approvalCLITestPayload(t, func(m map[string]any) {
			m["operation"] = canaries[1]
		}), `field "operation" must be one of`},
		{"out-of-enum offered choice", approvalCLITestPayload(t, func(m map[string]any) {
			m["offered"] = []any{map[string]any{"choice": canaries[2]}}
		}), `field "offered[0].choice" must be one of`},
		{"subject identifier pattern", approvalCLITestPayload(t, func(m map[string]any) {
			m["subject"] = map[string]any{"run_id": canaries[3]}
		}), `field "subject.run_id" must match`},
	}
	for _, rej := range rejectedPayloads {
		code, stdout, stderr := recordApproval(rej.payload, "record", "--ledger-dir", ledgerDir)
		if code != 2 {
			t.Fatalf("%s: record exit = %d, want 2\nstdout:\n%s\nstderr:\n%s", rej.name, code, stdout, stderr)
		}
		if stdout != "" {
			t.Fatalf("%s: expected empty stdout on rejection, got:\n%s", rej.name, stdout)
		}
		if stderr == "" {
			t.Fatalf("%s: expected non-empty stderr on rejection", rej.name)
		}
		if !strings.Contains(stderr, rej.wantStderr) {
			t.Fatalf("%s: stderr missing expected diagnostic %q:\n%s", rej.name, rej.wantStderr, stderr)
		}
		for _, canary := range canaries {
			if strings.Contains(stdout, canary) || strings.Contains(stderr, canary) {
				t.Fatalf("%s: rejected record echoed canary %q:\nstdout:\n%s\nstderr:\n%s", rej.name, canary, stdout, stderr)
			}
		}
		if after := len(approvalCLITestEventFiles(t, ledgerDir)); after != filesBefore {
			t.Fatalf("%s: event files = %d after rejection, want %d (no append)", rej.name, after, filesBefore)
		}
	}

	code, postRejectJSON, stderr := recordApproval("",
		"list", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("post-rejection list exit = %d, stderr:\n%s", code, stderr)
	}
	if postRejectJSON != preRejectJSON {
		t.Fatalf("post-rejection list --json differs from pre-rejection snapshot:\nbefore:\n%s\nafter:\n%s", preRejectJSON, postRejectJSON)
	}

	// Sensitive-content exclusion: no simulated raw prompt string may appear
	// in any CLI argument slice (including the space-joined form, which
	// catches a canary split across argv elements), any valid payload stdin,
	// any persisted file under the ledger root, or any JSON output the CLI
	// produced. The rejected payloads are deliberately absent from the
	// stdin scan — their canaries are rejected input, asserted above to
	// leave no trace.
	for i, args := range argv {
		joined := strings.Join(args, " ")
		approvalWalkthroughScanStrings(t, canaries,
			fmt.Sprintf("argv slice %d (%s)", i, joined),
			append([]string{joined}, args...)...)
	}
	approvalWalkthroughScanStrings(t, canaries, "cli stdout", stdoutTexts...)
	approvalWalkthroughScanStrings(t, canaries, "payload stdin", payloadGit, payloadTrust)
	approvalWalkthroughScanTree(t, ledgerDir, canaries)
}

// TestApprovalWalkthroughWorkflowValidate runs the offline workflow gate:
// `pdk workflow validate issue-to-pr` against the repo-local starter
// workflow with a hermetic roles directory declaring the standard team
// roles, proving the starter workflow validates without any user-level role
// configuration.
func TestApprovalWalkthroughWorkflowValidate(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	workflowsDir := filepath.Join(repoRoot, ".paddock", "workflows")
	rolesDir := t.TempDir()
	for _, role := range []string{"planner", "tech-lead", "researcher", "coder", "reviewer", "coordinator"} {
		writeRoleTOML(t, rolesDir, role,
			"name = \""+role+"\"\n"+
				"description = \"hermetic walkthrough fixture role\"\n"+
				"default_kind = \"claude\"\n"+
				"instructions = \"offline test fixture\"\n")
	}

	code, stdout, stderr := execWorkflow("validate", "issue-to-pr",
		"--workflows-dir", workflowsDir, "--roles-dir", rolesDir)
	if code != 0 {
		t.Fatalf("workflow validate exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "ok: issue-to-pr") {
		t.Fatalf("validate output missing ok line:\n%s", stdout)
	}
}
