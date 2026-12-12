package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const contextSnapshotJSON = `{"result":{"snapshot":{
	"workspaces": [{"workspace_id": "w1", "label": "ws"}],
	"tabs": [{"tab_id": "w1:t1", "workspace_id": "w1", "label": "1"}],
	"panes": [
		{"pane_id": "w1:p1", "tab_id": "w1:t1", "workspace_id": "w1", "terminal_id": "term-live-1", "cwd": "/repo"}
	],
	"agents": []
}}}`

const contextSnapshotNoPaneJSON = `{"result":{"snapshot":{
	"workspaces": [{"workspace_id": "w1", "label": "ws"}],
	"tabs": [{"tab_id": "w1:t1", "workspace_id": "w1", "label": "1"}],
	"panes": [
		{"pane_id": "w1:p9", "tab_id": "w1:t1", "workspace_id": "w1", "terminal_id": "term-live-9", "cwd": "/repo"}
	],
	"agents": []
}}}`

const contextStateJSON = `{
	"by_pane_id": {
		"w1:p1": {"role": "coder", "purpose": "impl", "workflow": "issue-to-pr", "slot": "coder", "run_id": "run-1", "wi_id": "wi-1", "attempt_id": "att-1", "parent_run": "run-0", "ref": "gh:o/r#1", "mode": "fleet", "terminal_id": "term-live-1"}
	}
}`

// installContextHerdr is installFakeHerdr returning the stub dir so tests can
// inspect herdr.log and prove whether the snapshot was fetched.
func installContextHerdr(t *testing.T, snapshotJSON string) string {
	t.Helper()
	dir := writeFakeHerdrSnapshot(t, snapshotJSON)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HERDR_ENV", "1")
	return dir
}

func writeContextStateFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func runContextCapture(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run("pdk", append([]string{"context"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestContextCLIJSON(t *testing.T) {
	installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateFile := writeContextStateFile(t, contextStateJSON)

	code, stdout, stderr := runContextCapture(t, "--json", "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not a JSON object: %v\n%s", err, stdout)
	}
	want := map[string]any{
		"pane_id": "w1:p1", "role": "coder", "purpose": "impl",
		"workflow": "issue-to-pr", "slot": "coder",
		"run_id": "run-1", "wi_id": "wi-1", "attempt_id": "att-1",
		"parent_run": "run-0", "ref": "gh:o/r#1", "mode": "fleet",
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("JSON[%q] = %v, want %v\n%s", k, got[k], v, stdout)
		}
	}
	for _, absent := range []string{"terminal_id", "state_file"} {
		if _, ok := got[absent]; ok {
			t.Fatalf("JSON must not contain %q:\n%s", absent, stdout)
		}
	}
}

func TestContextCLIJSONOmitsEmpty(t *testing.T) {
	installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateFile := writeContextStateFile(t, `{"by_pane_id": {"w1:p1": {"role": "reviewer", "terminal_id": "term-live-1"}}}`)

	code, stdout, stderr := runContextCapture(t, "--json", "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not a JSON object: %v\n%s", err, stdout)
	}
	if got["pane_id"] != "w1:p1" || got["role"] != "reviewer" {
		t.Fatalf("pane_id/role must always be present: %s", stdout)
	}
	for _, key := range []string{"purpose", "workflow", "slot", "run_id", "wi_id", "attempt_id", "parent_run", "ref", "mode", "terminal_id"} {
		if _, ok := got[key]; ok {
			t.Fatalf("empty optional field %q must be omitted:\n%s", key, stdout)
		}
	}
}

func TestContextCLIJSONRoleAlwaysPresent(t *testing.T) {
	installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateFile := writeContextStateFile(t, `{"by_pane_id": {"w1:p1": {"terminal_id": "term-live-1"}}}`)

	code, stdout, stderr := runContextCapture(t, "--json", "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not a JSON object: %v\n%s", err, stdout)
	}
	if v, ok := got["role"]; !ok || v != "" {
		t.Fatalf("role key must always be present even when empty: %s", stdout)
	}
	if got["pane_id"] != "w1:p1" {
		t.Fatalf("pane_id = %v, want w1:p1\n%s", got["pane_id"], stdout)
	}
}

func TestContextCLIText(t *testing.T) {
	installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateFile := writeContextStateFile(t, contextStateJSON)

	code, stdout, stderr := runContextCapture(t, "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
	}
	want := "pane_id=w1:p1\n" +
		"role=coder\n" +
		"purpose=impl\n" +
		"workflow=issue-to-pr\n" +
		"slot=coder\n" +
		"run_id=run-1\n" +
		"wi_id=wi-1\n" +
		"attempt_id=att-1\n" +
		"parent_run=run-0\n" +
		"ref=gh:o/r#1\n" +
		"mode=fleet\n"
	if stdout != want {
		t.Fatalf("text output =\n%s\nwant:\n%s", stdout, want)
	}
	if strings.Contains(stdout, "terminal_id") {
		t.Fatalf("text output must not expose terminal_id:\n%s", stdout)
	}
}

func TestContextCLITextOmitsEmpty(t *testing.T) {
	installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateFile := writeContextStateFile(t, `{"by_pane_id": {"w1:p1": {"role": "reviewer", "terminal_id": "term-live-1"}}}`)

	code, stdout, stderr := runContextCapture(t, "--state-file", stateFile)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
	}
	if stdout != "pane_id=w1:p1\nrole=reviewer\n" {
		t.Fatalf("text output must omit empty optional fields:\n%s", stdout)
	}
}

func TestContextCLIOutsideHerdr(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateFile := writeContextStateFile(t, contextStateJSON)

	for _, jsonFlag := range []bool{false, true} {
		args := []string{"--state-file", stateFile}
		if jsonFlag {
			args = append(args, "--json")
		}
		code, stdout, stderr := runContextCapture(t, args...)
		if code == 0 {
			t.Fatalf("json=%v: exit code = 0 outside Herdr", jsonFlag)
		}
		if stdout != "" {
			t.Fatalf("json=%v: expected empty stdout, got:\n%s", jsonFlag, stdout)
		}
		if !strings.Contains(stderr, "HERDR_ENV") {
			t.Fatalf("json=%v: stderr %q must mention HERDR_ENV", jsonFlag, stderr)
		}
	}
}

func TestContextCLIEmptyPaneID(t *testing.T) {
	dir := installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "")
	stateFile := writeContextStateFile(t, contextStateJSON)

	code, stdout, stderr := runContextCapture(t, "--state-file", stateFile)
	if code == 0 {
		t.Fatal("exit code = 0 for empty HERDR_PANE_ID")
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got:\n%s", stdout)
	}
	if !strings.Contains(stderr, "HERDR_PANE_ID") || !strings.Contains(stderr, stateFile) {
		t.Fatalf("stderr %q must mention HERDR_PANE_ID and consulted state path %s", stderr, stateFile)
	}
	if log := fakeHerdrLog(t, dir); log != "" {
		t.Fatalf("empty pane ID must fail before any herdr call, got log:\n%s", log)
	}
}

func TestContextCLIUntrackedPane(t *testing.T) {
	dir := installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p9")
	stateFile := writeContextStateFile(t, contextStateJSON)

	code, stdout, stderr := runContextCapture(t, "--json", "--state-file", stateFile)
	if code == 0 {
		t.Fatal("exit code = 0 for untracked pane")
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got:\n%s", stdout)
	}
	if !strings.Contains(stderr, "w1:p9") || !strings.Contains(stderr, stateFile) {
		t.Fatalf("stderr %q must name pane and consulted state path %s", stderr, stateFile)
	}
	if log := fakeHerdrLog(t, dir); log != "" {
		t.Fatalf("untracked pane must fail before snapshot fetch, got log:\n%s", log)
	}
}

func TestContextCLIStateFilePrecedence(t *testing.T) {
	installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")

	t.Run("explicit state-file beats PADDOCK_STATE_FILE", func(t *testing.T) {
		t.Setenv("PADDOCK_STATE_FILE", writeContextStateFile(t, `{}`))
		explicit := writeContextStateFile(t, contextStateJSON)
		code, stdout, stderr := runContextCapture(t, "--json", "--state-file", explicit)
		if code != 0 {
			t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
		}
		if !strings.Contains(stdout, `"pane_id": "w1:p1"`) {
			t.Fatalf("expected identity from explicit state file:\n%s", stdout)
		}
	})

	t.Run("PADDOCK_STATE_FILE honored when flag omitted", func(t *testing.T) {
		t.Setenv("PADDOCK_STATE_FILE", writeContextStateFile(t, contextStateJSON))
		code, stdout, stderr := runContextCapture(t, "--json")
		if code != 0 {
			t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
		}
		if !strings.Contains(stdout, `"pane_id": "w1:p1"`) {
			t.Fatalf("expected identity from PADDOCK_STATE_FILE:\n%s", stdout)
		}
	})

	t.Run("default path via XDG_STATE_HOME", func(t *testing.T) {
		t.Setenv("PADDOCK_STATE_FILE", "")
		xdg := t.TempDir()
		if err := os.MkdirAll(filepath.Join(xdg, "paddock"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(xdg, "paddock", "state.json"), []byte(contextStateJSON), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_STATE_HOME", xdg)
		code, stdout, stderr := runContextCapture(t, "--json")
		if code != 0 {
			t.Fatalf("exit code = %d, stderr:\n%s", code, stderr)
		}
		if !strings.Contains(stdout, `"pane_id": "w1:p1"`) {
			t.Fatalf("expected identity from default state path:\n%s", stdout)
		}
	})
}

func TestContextCLIStaleTerminalID(t *testing.T) {
	installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateFile := writeContextStateFile(t, `{"by_pane_id": {"w1:p1": {"role": "coder", "run_id": "run-1", "terminal_id": "term-old"}}}`)

	for _, jsonFlag := range []bool{false, true} {
		args := []string{"--state-file", stateFile}
		if jsonFlag {
			args = append(args, "--json")
		}
		code, stdout, stderr := runContextCapture(t, args...)
		if code == 0 {
			t.Fatalf("json=%v: exit code = 0 for stale terminal_id", jsonFlag)
		}
		if stdout != "" {
			t.Fatalf("json=%v: stale identity must emit no fields on stdout, got:\n%s", jsonFlag, stdout)
		}
		if !strings.Contains(stderr, "stale identity") || !strings.Contains(stderr, stateFile) {
			t.Fatalf("json=%v: stderr %q must be a stale-identity error naming %s", jsonFlag, stderr, stateFile)
		}
	}
}

func TestContextCLILegacyEntryNoAnchor(t *testing.T) {
	installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateFile := writeContextStateFile(t, `{"by_pane_id": {"w1:p1": {"role": "coder", "purpose": "legacy"}}}`)

	code, stdout, stderr := runContextCapture(t, "--json", "--state-file", stateFile)
	if code == 0 {
		t.Fatal("exit code = 0 for entry without terminal_id anchor")
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got:\n%s", stdout)
	}
	if !strings.Contains(stderr, "terminal_id") || !strings.Contains(stderr, stateFile) {
		t.Fatalf("stderr %q must mention terminal_id and consulted state path %s", stderr, stateFile)
	}
}

func TestContextCLIPaneAbsentFromSnapshot(t *testing.T) {
	installContextHerdr(t, contextSnapshotNoPaneJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateFile := writeContextStateFile(t, contextStateJSON)

	code, stdout, stderr := runContextCapture(t, "--state-file", stateFile)
	if code == 0 {
		t.Fatal("exit code = 0 for pane absent from snapshot")
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got:\n%s", stdout)
	}
	if !strings.Contains(stderr, stateFile) {
		t.Fatalf("stderr %q must name consulted state path %s", stderr, stateFile)
	}
}

func TestContextCLISnapshotError(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HERDR_ENV", "1")
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateFile := writeContextStateFile(t, contextStateJSON)

	code, stdout, stderr := runContextCapture(t, "--state-file", stateFile)
	if code == 0 {
		t.Fatal("exit code = 0 when snapshot fetch fails")
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got:\n%s", stdout)
	}
	if !strings.Contains(stderr, stateFile) {
		t.Fatalf("stderr %q must name consulted state path %s", stderr, stateFile)
	}
}

func TestContextCLIHelp(t *testing.T) {
	code, _, stderr := runContextCapture(t, "-h")
	if code == 0 {
		t.Fatal("expected non-zero exit for -h")
	}
	for _, want := range []string{"-json", "-state-file"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("help output missing %q:\n%s", want, stderr)
		}
	}
}
