package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// installFakeHerdr installs a stub `herdr` answering `api snapshot` with
// snapshotJSON and points PATH/HERDR_ENV at it for `pdk list` tests.
func installFakeHerdr(t *testing.T, snapshotJSON string) {
	t.Helper()
	dir := writeFakeHerdrSnapshot(t, snapshotJSON)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HERDR_ENV", "1")
}

const listRunSnapshotJSON = `{"result":{"snapshot":{
	"workspaces": [{"workspace_id": "w1", "label": "run workspace"}],
	"tabs": [{"tab_id": "w1:t1", "workspace_id": "w1", "label": "1"}],
	"panes": [
		{"pane_id": "w1:p1", "tab_id": "w1:t1", "workspace_id": "w1", "terminal_id": "term-live-1", "cwd": "/repo", "agent": "claude", "agent_status": "working"},
		{"pane_id": "w1:p2", "tab_id": "w1:t1", "workspace_id": "w1", "terminal_id": "term-live-2", "cwd": "/repo", "agent": "devin", "agent_status": "idle"},
		{"pane_id": "w1:p3", "tab_id": "w1:t1", "workspace_id": "w1", "terminal_id": "term-live-3", "cwd": "/repo", "agent_status": "unknown"}
	],
	"agents": [
		{"pane_id": "w1:p1", "agent": "claude", "name": "coder-1", "agent_status": "working"},
		{"pane_id": "w1:p2", "agent": "devin", "name": "devin-1", "agent_status": "idle"}
	]
}}}`

const listRunStateJSON = `{
	"by_pane_id": {
		"w1:p1": {"role": "coder", "run_id": "run-1", "wi_id": "wi-1", "attempt_id": "att-1", "terminal_id": "term-live-1"},
		"w1:p2": {"role": "reviewer", "run_id": "run-1", "attempt_id": "att-2", "terminal_id": "term-old-2"},
		"w1:p3": {"role": "runner", "run_id": "run-1", "attempt_id": "att-3"}
	}
}`

func writeListRunState(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(listRunStateJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func runListCapture(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run("pdk", append([]string{"list"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestListRunFilterCLIJSON(t *testing.T) {
	installFakeHerdr(t, listRunSnapshotJSON)
	stateFile := writeListRunState(t)

	code, stdout, stderr := runListCapture(t, "--run", "run-1", "--agents-only", "--json", "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("runList exit code = %d, stderr:\n%s", code, stderr)
	}
	var entries []map[string]any
	if err := json.Unmarshal([]byte(stdout), &entries); err != nil {
		t.Fatalf("stdout is not a JSON entry list: %v\n%s", err, stdout)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1:\n%s", len(entries), stdout)
	}
	if entries[0]["pane_id"] != "w1:p1" {
		t.Fatalf("entry pane_id = %v, want w1:p1:\n%s", entries[0]["pane_id"], stdout)
	}
}

func TestListRunFilterCLIText(t *testing.T) {
	installFakeHerdr(t, listRunSnapshotJSON)
	stateFile := writeListRunState(t)

	code, stdout, stderr := runListCapture(t, "--run", "run-1", "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("runList exit code = %d, stderr:\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "w1:p1") {
		t.Fatalf("text output missing verified pane w1:p1:\n%s", stdout)
	}
	for _, stale := range []string{"w1:p2", "w1:p3"} {
		if strings.Contains(stdout, stale) {
			t.Fatalf("text output must exclude %s (stale/missing anchor):\n%s", stale, stdout)
		}
	}
}

func TestListRunFilterCLINoMatch(t *testing.T) {
	installFakeHerdr(t, listRunSnapshotJSON)
	stateFile := writeListRunState(t)

	code, stdout, stderr := runListCapture(t, "--run", "run-9", "--json", "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("runList exit code = %d, stderr:\n%s", code, stderr)
	}
	var entries []map[string]any
	if err := json.Unmarshal([]byte(stdout), &entries); err != nil {
		t.Fatalf("stdout is not a JSON entry list: %v\n%s", err, stdout)
	}
	if len(entries) != 0 {
		t.Fatalf("got %d entries for unknown run, want 0:\n%s", len(entries), stdout)
	}
}

const listWorkflowStateJSON = `{
	"by_pane_id": {
		"w1:p1": {"role": "coder", "workflow": "flow", "slot": "coder", "run_id": "run-1", "attempt_id": "att-1", "terminal_id": "term-live-1"},
		"w1:p2": {"role": "reviewer", "workflow": "flow", "slot": "reviewer", "run_id": "run-1", "attempt_id": "att-2", "terminal_id": "term-old-2"},
		"w1:p3": {"role": "runner", "workflow": "other", "run_id": "run-9", "attempt_id": "att-3", "terminal_id": "term-live-3"}
	}
}`

func writeListWorkflowState(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(listWorkflowStateJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestListWorkflowFilterCLIJSON(t *testing.T) {
	installFakeHerdr(t, listRunSnapshotJSON)
	stateFile := writeListWorkflowState(t)

	code, stdout, stderr := runListCapture(t, "--workflow", "flow", "--json", "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("runList exit code = %d, stderr:\n%s", code, stderr)
	}
	var entries []map[string]any
	if err := json.Unmarshal([]byte(stdout), &entries); err != nil {
		t.Fatalf("stdout is not a JSON entry list: %v\n%s", err, stdout)
	}
	if len(entries) != 1 || entries[0]["pane_id"] != "w1:p1" {
		t.Fatalf("--workflow flow must return only the anchor-verified pane w1:p1:\n%s", stdout)
	}
}

func TestListWorkflowFilterCLIText(t *testing.T) {
	installFakeHerdr(t, listRunSnapshotJSON)
	stateFile := writeListWorkflowState(t)

	code, stdout, stderr := runListCapture(t, "--workflow", "flow", "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("runList exit code = %d, stderr:\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "w1:p1") {
		t.Fatalf("text output missing verified pane w1:p1:\n%s", stdout)
	}
	for _, stale := range []string{"w1:p2", "w1:p3"} {
		if strings.Contains(stdout, stale) {
			t.Fatalf("text output must exclude %s (stale anchor / other workflow):\n%s", stale, stdout)
		}
	}
}

func TestListWorkflowFilterCLIWithRun(t *testing.T) {
	installFakeHerdr(t, listRunSnapshotJSON)
	stateFile := writeListWorkflowState(t)

	code, stdout, stderr := runListCapture(t, "--workflow", "flow", "--run", "run-1", "--json", "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("runList exit code = %d, stderr:\n%s", code, stderr)
	}
	var entries []map[string]any
	if err := json.Unmarshal([]byte(stdout), &entries); err != nil {
		t.Fatalf("stdout is not a JSON entry list: %v\n%s", err, stdout)
	}
	if len(entries) != 1 || entries[0]["pane_id"] != "w1:p1" {
		t.Fatalf("--workflow flow --run run-1 must return only w1:p1:\n%s", stdout)
	}

	code, stdout, stderr = runListCapture(t, "--workflow", "flow", "--run", "run-9", "--json", "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("runList exit code = %d, stderr:\n%s", code, stderr)
	}
	entries = nil
	if err := json.Unmarshal([]byte(stdout), &entries); err != nil {
		t.Fatalf("stdout is not a JSON entry list: %v\n%s", err, stdout)
	}
	if len(entries) != 0 {
		t.Fatalf("--workflow flow --run run-9 must return 0 entries:\n%s", stdout)
	}
}

func TestVerdictSubcommandDispatch(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run("pdk", []string{"verdict"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("pdk verdict exit code = %d, want 0\nstderr:\n%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "verdict record") || !strings.Contains(stdout.String(), "verdict list") {
		t.Fatalf("pdk verdict usage missing subcommands:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Run("pdk", []string{"verdict", "bogus"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("pdk verdict bogus exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
}

func TestGateSubcommandDispatch(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run("pdk", []string{"gate"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("pdk gate exit code = %d, want 0\nstderr:\n%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "gate check") {
		t.Fatalf("pdk gate usage missing check subcommand:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Run("pdk", []string{"gate", "bogus"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("pdk gate bogus exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
}

func TestHookSubcommandDispatch(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run("pdk", []string{"hook"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("pdk hook exit code = %d, want 0\nstderr:\n%s", code, stderr.String())
	}
	for _, want := range []string{"hook install", "hook status", "hook uninstall", "hook run"} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("pdk hook usage missing %q:\n%s", want, stdout.String())
		}
	}

	stdout.Reset()
	stderr.Reset()
	code = Run("pdk", []string{"hook", "bogus"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("pdk hook bogus exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
}

func TestMemorySubcommandDispatch(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run("pdk", []string{"memory"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("pdk memory exit code = %d, want 0\nstderr:\n%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "memory add") || !strings.Contains(stdout.String(), "memory list") {
		t.Fatalf("pdk memory usage missing subcommands:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Run("pdk", []string{"memory", "bogus"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("pdk memory bogus exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
}

func TestListWorkflowFilterCLINoMatch(t *testing.T) {
	installFakeHerdr(t, listRunSnapshotJSON)
	stateFile := writeListWorkflowState(t)

	code, stdout, stderr := runListCapture(t, "--workflow", "ghost", "--json", "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("runList exit code = %d, stderr:\n%s", code, stderr)
	}
	var entries []map[string]any
	if err := json.Unmarshal([]byte(stdout), &entries); err != nil {
		t.Fatalf("stdout is not a JSON entry list: %v\n%s", err, stdout)
	}
	if len(entries) != 0 {
		t.Fatalf("got %d entries for unknown workflow, want 0:\n%s", len(entries), stdout)
	}
}

func TestIssue33ListRejectsExplicitlyEmptyFilters(t *testing.T) {
	// Validation must happen before snapshot access, so no fake herdr is
	// installed and HERDR_ENV is explicitly disabled.
	t.Setenv("HERDR_ENV", "")
	tests := []struct {
		name       string
		args       []string
		wantStderr string
	}{
		{"empty --run", []string{"--run", ""}, "pdk list: --run must not be empty\n"},
		{"empty --workflow", []string{"--workflow", ""}, "pdk list: --workflow must not be empty\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runListCapture(t, tt.args...)
			if code != 2 {
				t.Fatalf("runList exit code = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout on validation failure, got:\n%s", stdout)
			}
			if stderr != tt.wantStderr {
				t.Fatalf("stderr = %q, want %q", stderr, tt.wantStderr)
			}
		})
	}
}

func TestRunHelp(t *testing.T) {
	for _, args := range [][]string{nil, {"-h"}, {"--help"}} {
		var stdout, stderr bytes.Buffer
		code := Run("pdk", args, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("pdk %v exit code = %d, want 0\nstderr:\n%s", args, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "approval  Record and list approval observations (record, list)") {
			t.Fatalf("pdk %v usage missing approval line:\n%s", args, stdout.String())
		}
	}
}

func TestIssue33ListWithoutRunWorkflowFiltersReturnsAllPanes(t *testing.T) {
	installFakeHerdr(t, listRunSnapshotJSON)
	stateFile := writeListRunState(t)

	code, stdout, stderr := runListCapture(t, "--json", "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("runList exit code = %d, stderr:\n%s", code, stderr)
	}
	var entries []map[string]any
	if err := json.Unmarshal([]byte(stdout), &entries); err != nil {
		t.Fatalf("stdout is not a JSON entry list: %v\n%s", err, stdout)
	}
	wantPanes := map[string]bool{"w1:p1": true, "w1:p2": true, "w1:p3": true}
	if len(entries) != len(wantPanes) {
		t.Fatalf("got %d entries without --run/--workflow, want %d:\n%s", len(entries), len(wantPanes), stdout)
	}
	for _, entry := range entries {
		paneID, _ := entry["pane_id"].(string)
		if !wantPanes[paneID] {
			t.Fatalf("unexpected pane %q without --run/--workflow:\n%s", paneID, stdout)
		}
		delete(wantPanes, paneID)
	}
	if len(wantPanes) != 0 {
		t.Fatalf("missing panes without --run/--workflow: %v", wantPanes)
	}
}
