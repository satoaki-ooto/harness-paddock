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

// approvalWalkthroughOfferedHas reports whether the decoded offered list
// contains the (choice, match) option.
func approvalWalkthroughOfferedHas(offered []any, choice, match string) bool {
	for _, o := range offered {
		opt, ok := o.(map[string]any)
		if !ok {
			continue
		}
		if opt["choice"] == choice && opt["match"] == match {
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
	eventID, _ := event1["event_id"].(string)
	if !approvalCLITestEventIDRe.MatchString(eventID) {
		t.Fatalf("event_id %q does not match %s", eventID, approvalCLITestEventIDRe)
	}
	if repoKey, _ := event1["repository"].(string); !approvalCLITestRepoKeyRe.MatchString(repoKey) {
		t.Fatalf("repository %q does not match %s", repoKey, approvalCLITestRepoKeyRe)
	}

	// Optional non-sensitive run memory note cross-referencing the approval
	// event by its exact event_id.
	memoryBody := "Human chose broader session approval than once recommendation; review git prefix rules in retrospective."
	code, stdout, stderr = memoryCmd("add",
		"--type", "decision", "--body", memoryBody,
		"--ref", eventID, "--run", runID,
		"--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("memory add exit = %d, stderr:\n%s", code, stderr)
	}
	addRefs := approvalWalkthroughStringSlice(t, memoryDecodeEvent(t, stdout)["refs"])
	if !approvalWalkthroughContains(addRefs, eventID) {
		t.Fatalf("memory add refs = %v, want event_id %s", addRefs, eventID)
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
	if !approvalWalkthroughContains(memRefs, eventID) {
		t.Fatalf("memory list refs = %v, want event_id %s", memRefs, eventID)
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
	if !approvalWalkthroughOfferedHas(offered, "session", "prefix") {
		t.Fatalf("walkthrough 1 offered missing session/prefix option: %v", offered)
	}

	// The single unknown record preserves choice/choice_source "unknown"
	// and a partially known scope (target worktree) with offered null.
	trustEvent := unknownOutcome[0]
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

	// Recording failure surfacing: a payload smuggling a raw "command"
	// field is rejected before any I/O — exit 2, no appended event, the two
	// walkthrough records stay intact, and the rejected canary is never
	// echoed.
	beforeIDs := map[string]bool{}
	for _, ev := range events {
		if id, _ := ev["event_id"].(string); id != "" {
			beforeIDs[id] = true
		}
	}
	filesBefore := len(approvalCLITestEventFiles(t, ledgerDir))

	badPayload := approvalCLITestPayload(t, func(m map[string]any) {
		m["command"] = canaries[0]
	})
	code, stdout, stderr = recordApproval(badPayload, "record", "--ledger-dir", ledgerDir)
	if code != 2 {
		t.Fatalf("invalid record exit = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout on rejection, got:\n%s", stdout)
	}
	for _, canary := range canaries {
		if strings.Contains(stdout, canary) || strings.Contains(stderr, canary) {
			t.Fatalf("rejected record echoed canary %q:\nstdout:\n%s\nstderr:\n%s", canary, stdout, stderr)
		}
	}
	if after := len(approvalCLITestEventFiles(t, ledgerDir)); after != filesBefore {
		t.Fatalf("event files = %d after rejection, want %d (no append)", after, filesBefore)
	}

	code, stdout, stderr = recordApproval("",
		"list", "--ledger-dir", ledgerDir, "--json")
	if code != 0 {
		t.Fatalf("post-rejection list exit = %d, stderr:\n%s", code, stderr)
	}
	afterEvents := approvalCLITestDecodeEvents(t, stdout)
	if len(afterEvents) != len(events) {
		t.Fatalf("post-rejection list got %d records, want %d", len(afterEvents), len(events))
	}
	for _, ev := range afterEvents {
		id, _ := ev["event_id"].(string)
		if !beforeIDs[id] {
			t.Fatalf("post-rejection list contains unexpected event_id %q", id)
		}
	}

	// Sensitive-content exclusion: no simulated raw prompt string may appear
	// in any CLI argument slice, any valid payload stdin, any persisted file
	// under the ledger root, or any JSON output the CLI produced. The
	// rejected badPayload is deliberately absent from the stdin scan — its
	// canary is rejected input, asserted above to leave no trace.
	for i, args := range argv {
		approvalWalkthroughScanStrings(t, canaries, fmt.Sprintf("argv slice %d (%s)", i, strings.Join(args, " ")), args...)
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
