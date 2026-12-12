package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"paddock/internal/paddock"
)

// writeSpawnWorkflowDirs installs role and workflow fixtures for
// `pdk spawn --workflow` tests. flow.md binds reviewer/coder slots and
// inherits default_mode "swarm"; bare.md has an empty shared section and
// binds reviewer/worker slots with default_mode "fleet".
func writeSpawnWorkflowDirs(t *testing.T) (rolesDir, workflowsDir string) {
	t.Helper()
	rolesDir = t.TempDir()
	for name, toml := range map[string]string{
		"reviewer": "name = \"reviewer\"\ndefault_kind = \"claude\"\ninstructions = \"Reviewer instructions.\"\n",
		"coder":    "name = \"coder\"\ndefault_kind = \"claude\"\ninstructions = \"Coder instructions.\"\n",
		"worker":   "name = \"worker\"\ndefault_kind = \"pig\"\n",
		"hound":    "name = \"hound\"\ndefault_kind = \"pig\"\n",
	} {
		if err := os.WriteFile(filepath.Join(rolesDir, name+".toml"), []byte(toml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	workflowsDir = t.TempDir()
	flow := "+++\n" + `name = "flow"
description = "test flow"
default_mode = "swarm"
slot_reviewer = "reviewer"
slot_coder = "coder"` + "\n+++\n" + `# Flow

Shared guidance for everyone.

## for: reviewer
Reviewer-only guidance.

## for: coder
Coder-only guidance.
`
	bare := "+++\n" + `name = "bare"
description = "slot-only workflow"
default_mode = "fleet"
slot_reviewer = "reviewer"
slot_worker = "worker"` + "\n+++\n" + `## for: reviewer
Reviewer-only guidance.

## for: worker
Worker-only guidance.
`
	for name, content := range map[string]string{"flow.md": flow, "bare.md": bare} {
		if err := os.WriteFile(filepath.Join(workflowsDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return rolesDir, workflowsDir
}

var runIDPattern = regexp.MustCompile(`^run-[0-9a-f]+-[0-9a-f]{8}$`)

// promptArg returns the prompt argument of the `herdr agent prompt`
// planned command, or "" when no prompt command is planned.
func promptArg(t *testing.T, res paddock.SpawnResult) string {
	t.Helper()
	for _, cmd := range res.PlannedCommands {
		if len(cmd) >= 5 && cmd[0] == "herdr" && cmd[1] == "agent" && cmd[2] == "prompt" {
			return cmd[4]
		}
	}
	return ""
}

func TestSpawnWorkflowCLIDryRunJSON(t *testing.T) {
	rolesDir, workflowsDir := writeSpawnWorkflowDirs(t)
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--workflow", "flow", "--slot", "reviewer",
		"--roles-dir", rolesDir, "--workflows-dir", workflowsDir,
		"--dry-run", "--json", "--task", "review the diff",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	var res paddock.SpawnResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("stdout is not a SpawnResult JSON: %v\n%s", err, stdout)
	}
	if !res.DryRun {
		t.Fatal("expected dry_run = true")
	}
	if res.Workflow != "flow" || res.Slot != "reviewer" || res.Role != "reviewer" {
		t.Fatalf("unexpected workflow identity: %+v", res)
	}
	if !runIDPattern.MatchString(res.RunID) {
		t.Fatalf("auto run_id %q does not match run-<unix-hex>-<rand-hex>", res.RunID)
	}
	if res.AttemptID == "" {
		t.Fatal("expected preview attempt_id")
	}
	if res.Mode != "swarm" {
		t.Fatalf("mode = %q, want inherited default_mode \"swarm\"", res.Mode)
	}
	prompt := promptArg(t, res)
	if prompt == "" {
		t.Fatalf("no herdr agent prompt planned command:\n%s", stdout)
	}
	for _, want := range []string{
		"Reviewer instructions.", "Shared guidance for everyone.",
		"Reviewer-only guidance.", "review the diff",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "Coder-only guidance.") {
		t.Fatalf("prompt must exclude other slots' sections:\n%s", prompt)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"workflow", "slot", "run_id", "attempt_id", "mode"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("JSON output missing %q:\n%s", key, stdout)
		}
	}
	if _, ok := raw["terminal_id"]; ok {
		t.Fatalf("dry-run JSON must not record terminal_id anchor:\n%s", stdout)
	}
}

func TestSpawnWorkflowCLITextDryRun(t *testing.T) {
	rolesDir, workflowsDir := writeSpawnWorkflowDirs(t)
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--workflow", "flow", "--slot", "reviewer",
		"--roles-dir", rolesDir, "--workflows-dir", workflowsDir,
		"--dry-run",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	if !strings.HasPrefix(stdout, "dry-run: role=reviewer kind=claude launcher=herdr-agent\n") {
		t.Fatalf("unexpected dry-run header:\n%s", stdout)
	}
	if !strings.Contains(stdout, "[dry-run] run=run-") ||
		!strings.Contains(stdout, " attempt=att-") ||
		!strings.Contains(stdout, " mode=swarm") ||
		!strings.Contains(stdout, " workflow=flow") ||
		!strings.Contains(stdout, " slot=reviewer") {
		t.Fatalf("text output missing workflow identity preview:\n%s", stdout)
	}
	if !strings.Contains(stdout, "  $ herdr agent prompt ") {
		t.Fatalf("text output missing prompt planned command:\n%s", stdout)
	}
}

func TestSpawnWorkflowCLIWithoutTaskStillPrompts(t *testing.T) {
	rolesDir, workflowsDir := writeSpawnWorkflowDirs(t)
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--workflow", "flow", "--slot", "reviewer",
		"--roles-dir", rolesDir, "--workflows-dir", workflowsDir,
		"--dry-run", "--json",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	var res paddock.SpawnResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatal(err)
	}
	if prompt := promptArg(t, res); prompt == "" {
		t.Fatalf("workflow spawn without --task must still deliver Role->Workflow prompt:\n%s", stdout)
	}
}

func TestSpawnWorkflowCLIRoleOnlyResolution(t *testing.T) {
	rolesDir, workflowsDir := writeSpawnWorkflowDirs(t)
	tests := []struct {
		name     string
		args     []string
		wantSlot string
		wantMode string
	}{
		{"role with exactly one matching slot", []string{"--workflow", "flow", "--role", "reviewer"}, "reviewer", "swarm"},
		{"slot flag resolves bound role", []string{"--workflow", "flow", "--slot", "coder"}, "coder", "swarm"},
		{"empty shared section inherits fleet", []string{"--workflow", "bare", "--slot", "reviewer"}, "reviewer", "fleet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{
				"--roles-dir", rolesDir, "--workflows-dir", workflowsDir,
				"--dry-run", "--json",
			}, tt.args...)
			code, stdout, stderr := runSpawnCapture(t, "pdk", args)
			if code != 0 {
				t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
			}
			var res paddock.SpawnResult
			if err := json.Unmarshal([]byte(stdout), &res); err != nil {
				t.Fatal(err)
			}
			if res.Slot != tt.wantSlot || res.Mode != tt.wantMode {
				t.Fatalf("slot/mode = %q/%q, want %q/%q", res.Slot, res.Mode, tt.wantSlot, tt.wantMode)
			}
		})
	}
}

func TestSpawnWorkflowCLIExplicitRunAndIdentityFlags(t *testing.T) {
	rolesDir, workflowsDir := writeSpawnWorkflowDirs(t)
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--workflow", "flow", "--slot", "reviewer", "--run", "run-9",
		"--wi", "wi-1", "--ref", "gh:org/repo#12", "--parent-run", "run-0",
		"--roles-dir", rolesDir, "--workflows-dir", workflowsDir,
		"--dry-run", "--json",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	var res paddock.SpawnResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatal(err)
	}
	if res.RunID != "run-9" || res.WorkItemID != "wi-1" || res.ParentRun != "run-0" ||
		res.Ref != "gh:org/repo#12" {
		t.Fatalf("unexpected identity fields: %+v", res)
	}
}

func TestSpawnWorkflowCLIValidationErrors(t *testing.T) {
	rolesDir, workflowsDir := writeSpawnWorkflowDirs(t)
	tests := []struct {
		name       string
		args       []string
		wantStderr string
		wantCode   int
	}{
		{"no role and no workflow", []string{"--dry-run"}, "--role is required", 2},
		{"slot without workflow", []string{"--role", "reviewer", "--slot", "reviewer", "--dry-run"}, "--slot requires --workflow", 1},
		{"workflow without role or slot", []string{"--workflow", "flow", "--dry-run"}, "requires --role or --slot", 1},
		{"unknown workflow", []string{"--workflow", "ghost", "--slot", "reviewer", "--dry-run"}, "not found", 1},
		{"undeclared slot", []string{"--workflow", "flow", "--slot", "ghost", "--dry-run"}, "does not declare slot", 1},
		{"role and slot disagree", []string{"--workflow", "flow", "--role", "coder", "--slot", "reviewer", "--dry-run"}, "does not match", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{
				"--roles-dir", rolesDir, "--workflows-dir", workflowsDir,
			}, tt.args...)
			code, stdout, stderr := runSpawnCapture(t, "pdk", args)
			if code != tt.wantCode {
				t.Fatalf("runSpawn exit code = %d, want %d\nstderr:\n%s", code, tt.wantCode, stderr)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout on validation failure, got:\n%s", stdout)
			}
			if !strings.Contains(stderr, tt.wantStderr) {
				t.Fatalf("stderr %q does not contain %q", stderr, tt.wantStderr)
			}
		})
	}
}

func TestSpawnWorkflowCLINonNativeGuard(t *testing.T) {
	rolesDir, workflowsDir := writeSpawnWorkflowDirs(t)
	tests := []struct {
		name       string
		args       []string
		wantStderr string
	}{
		// bare.md binds worker (pig) to slot "worker"; the slot section is
		// non-empty workflow context a non-native kind cannot receive.
		{"slot-bound non-native with context", []string{"--workflow", "bare", "--slot", "worker"}, "non-empty workflow context"},
		// flow.md has a non-empty shared section; worker matches no slot so
		// only shared context is injected -- still non-empty.
		{"shared-only non-native with context", []string{"--workflow", "flow", "--role", "worker"}, "non-empty workflow context"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, extra := range [][]string{{}, {"--dry-run"}} {
				args := append([]string{
					"--roles-dir", rolesDir, "--workflows-dir", workflowsDir,
				}, append(tt.args, extra...)...)
				code, stdout, stderr := runSpawnCapture(t, "pdk", args)
				if code != 1 {
					t.Fatalf("args %v: exit code = %d, want 1\nstderr:\n%s", args, code, stderr)
				}
				if stdout != "" {
					t.Fatalf("args %v: expected empty stdout, got:\n%s", args, stdout)
				}
				if !strings.Contains(stderr, tt.wantStderr) {
					t.Fatalf("args %v: stderr %q does not contain %q", args, stderr, tt.wantStderr)
				}
			}
		})
	}
}

func TestSpawnWorkflowCLIEmptyContextNonNative(t *testing.T) {
	rolesDir, workflowsDir := writeSpawnWorkflowDirs(t)
	// hound (pig) matches no slot in bare.md and bare.md has an empty shared
	// section, so the workflow context is empty: a non-native spawn must not
	// fail and must not plan a prompt command.
	code, stdout, stderr := runSpawnCapture(t, "pdk", []string{
		"--workflow", "bare", "--role", "hound",
		"--roles-dir", rolesDir, "--workflows-dir", workflowsDir,
		"--dry-run", "--json",
	})
	if code != 0 {
		t.Fatalf("runSpawn exit code = %d, stderr:\n%s", code, stderr)
	}
	var res paddock.SpawnResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatal(err)
	}
	if res.Workflow != "bare" || res.Slot != "" || res.Role != "hound" {
		t.Fatalf("unexpected resolution: %+v", res)
	}
	if prompt := promptArg(t, res); prompt != "" {
		t.Fatalf("empty workflow context must not plan a prompt, got %q", prompt)
	}
}

func TestSpawnWorkflowCLIExplicitlyEmptyFlags(t *testing.T) {
	rolesDir, workflowsDir := writeSpawnWorkflowDirs(t)
	stateFile := filepath.Join(t.TempDir(), "state.json")
	tests := []struct {
		name       string
		args       []string
		wantStderr string
	}{
		{"empty --workflow", []string{"--workflow", "", "--role", "reviewer"}, "--workflow must not be empty"},
		{"empty --slot", []string{"--workflow", "flow", "--slot", ""}, "--slot must not be empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{
				"--roles-dir", rolesDir, "--workflows-dir", workflowsDir,
				"--state-file", stateFile, "--dry-run",
			}, tt.args...)
			code, stdout, stderr := runSpawnCapture(t, "pdk", args)
			if code == 0 {
				t.Fatalf("runSpawn exit code = %d, want non-zero\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout on validation failure, got:\n%s", stdout)
			}
			if !strings.Contains(stderr, tt.wantStderr) {
				t.Fatalf("stderr %q does not contain %q", stderr, tt.wantStderr)
			}
			if _, err := os.Stat(stateFile); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("state.json must not be created on failure (stat err = %v)", err)
			}
		})
	}
}
