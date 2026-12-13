package paddock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// writeSpawnRoles writes one TOML file per role name into a temp dir and
// returns it as RoleSources.
func writeSpawnRoles(t *testing.T, roles map[string]string) []RoleSource {
	t.Helper()
	dir := t.TempDir()
	for name, toml := range roles {
		if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(toml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return []RoleSource{{Dir: dir, Scope: "test"}}
}

// writeSpawnWorkflows writes workflow Markdown docs into a temp dir and
// returns the dir path (suitable for SpawnRequest.WorkflowsDir).
func writeSpawnWorkflows(t *testing.T, docs map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, doc := range docs {
		writeWorkflowFile(t, dir, name, doc)
	}
	return dir
}

var spawnWorkflowDoc = workflowDoc(`name = "flow"
description = "test flow"
default_mode = "swarm"
slot_reviewer = "reviewer"
slot_coder = "coder"`, `# Flow

Shared guidance for everyone.

## for: reviewer
Reviewer-only guidance.

## for: coder
Coder-only guidance.
`)

func spawnWorkflowRoleTOML(name, kind, instructions string) string {
	return fmt.Sprintf("name = %q\ndefault_kind = %q\ninstructions = %q\n", name, kind, instructions)
}

func spawnWorkflowSources(t *testing.T) []RoleSource {
	t.Helper()
	return writeSpawnRoles(t, map[string]string{
		"reviewer": spawnWorkflowRoleTOML("reviewer", "claude", "REVIEW RULES"),
		"coder":    spawnWorkflowRoleTOML("coder", "claude", "CODE RULES"),
		"docs":     spawnWorkflowRoleTOML("docs", "claude", "DOCS RULES"),
		"worker":   spawnWorkflowRoleTOML("worker", "pig", ""),
	})
}

func spawnWorkflowRequest(t *testing.T, wfDir string) SpawnRequest {
	t.Helper()
	return SpawnRequest{
		RoleSources:  spawnWorkflowSources(t),
		WorkflowsDir: wfDir,
		DryRun:       true,
		CWD:          "/tmp/work",
	}
}

var runIDPattern = regexp.MustCompile(`^run-[0-9a-f]+-[0-9a-f]{8}$`)

// expectedSlotContext mirrors WorkflowSlotContent for the "flow" fixture:
// shared section plus the matching ## for: section.
const flowShared = "# Flow\n\nShared guidance for everyone."
const flowReviewerSection = "## for: reviewer\nReviewer-only guidance."
const flowCoderSection = "## for: coder\nCoder-only guidance."

func TestSpawnWorkflowDryRunSlotResolvesRolePromptAndIdentity(t *testing.T) {
	wfDir := writeSpawnWorkflows(t, map[string]string{"flow.md": spawnWorkflowDoc})
	req := spawnWorkflowRequest(t, wfDir)
	req.Workflow = "flow"
	req.Slot = "reviewer"
	req.Task = "check the diff"

	res, err := Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("Spawn dry-run failed: %v", err)
	}
	if !res.DryRun {
		t.Fatal("expected DryRun result")
	}
	if res.Role != "reviewer" {
		t.Fatalf("Role = %q, want reviewer (slot-bound)", res.Role)
	}
	if res.Workflow != "flow" || res.Slot != "reviewer" {
		t.Fatalf("Workflow/Slot = %q/%q, want flow/reviewer", res.Workflow, res.Slot)
	}
	if res.Mode != "swarm" {
		t.Fatalf("Mode = %q, want inherited default_mode swarm", res.Mode)
	}
	if !runIDPattern.MatchString(res.RunID) {
		t.Fatalf("RunID = %q, want auto-generated run-<unix-hex>-<rand-hex>", res.RunID)
	}
	if err := ValidateIdentifier(res.AttemptID); err != nil {
		t.Fatalf("AttemptID %q invalid: %v", res.AttemptID, err)
	}

	// split + agent start + agent prompt
	if len(res.PlannedCommands) != 3 {
		t.Fatalf("got %d planned commands, want 3: %q", len(res.PlannedCommands), res.PlannedCommands)
	}
	promptCmd := res.PlannedCommands[2]
	if !slices.Equal(promptCmd[:3], []string{"herdr", "agent", "prompt"}) {
		t.Fatalf("prompt command head = %q", promptCmd[:3])
	}
	wfContext := flowShared + "\n\n" + flowReviewerSection
	wantPrompt := ComposeWorkflowPrompt("REVIEW RULES", wfContext, "check the diff")
	if promptCmd[3] != "reviewer-pane" || promptCmd[4] != wantPrompt {
		t.Fatalf("prompt command = %q, want agent name reviewer-pane and prompt %q", promptCmd, wantPrompt)
	}
	for _, notWant := range []string{"CODE RULES", flowCoderSection, "Coder-only guidance."} {
		if strings.Contains(promptCmd[4], notWant) {
			t.Fatalf("prompt must not contain %q:\n%s", notWant, promptCmd[4])
		}
	}
	// Deterministic section order: Role -> Workflow -> Task.
	wantOrder := []string{"REVIEW RULES", flowShared, flowReviewerSection, "check the diff"}
	last := -1
	for _, s := range wantOrder {
		idx := strings.Index(promptCmd[4], s)
		if idx < 0 {
			t.Fatalf("prompt missing %q:\n%s", s, promptCmd[4])
		}
		if idx <= last {
			t.Fatalf("prompt sections out of order at %q:\n%s", s, promptCmd[4])
		}
		last = idx
	}
}

func TestSpawnWorkflowDryRunPromptWithoutTask(t *testing.T) {
	wfDir := writeSpawnWorkflows(t, map[string]string{"flow.md": spawnWorkflowDoc})
	req := spawnWorkflowRequest(t, wfDir)
	req.Workflow = "flow"
	req.Slot = "reviewer"
	// No --task: non-empty workflow context must still produce a prompt.

	res, err := Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("Spawn dry-run failed: %v", err)
	}
	if len(res.PlannedCommands) != 3 {
		t.Fatalf("got %d planned commands, want 3 (prompt required by workflow context): %q", len(res.PlannedCommands), res.PlannedCommands)
	}
	promptCmd := res.PlannedCommands[2]
	wfContext := flowShared + "\n\n" + flowReviewerSection
	wantPrompt := ComposeWorkflowPrompt("REVIEW RULES", wfContext, "")
	if promptCmd[4] != wantPrompt {
		t.Fatalf("prompt = %q, want %q", promptCmd[4], wantPrompt)
	}
}

func TestSpawnWorkflowRoleOnlySlotResolution(t *testing.T) {
	wfDir := writeSpawnWorkflows(t, map[string]string{
		"flow.md": spawnWorkflowDoc,
		"multi.md": workflowDoc(`name = "multi"
description = "ambiguous bindings"
slot_a = "coder"
slot_b = "coder"`, `# Multi

Shared multi guidance.
`),
		"sparse.md": workflowDoc(`name = "sparse"
description = "no shared section"
slot_reviewer = "reviewer"`, `## for: reviewer
Reviewer guidance only.
`),
	})

	t.Run("exactly one matching slot is selected", func(t *testing.T) {
		req := spawnWorkflowRequest(t, wfDir)
		req.Workflow = "flow"
		req.Role = "reviewer"
		res, err := Spawn(context.Background(), req)
		if err != nil {
			t.Fatalf("Spawn failed: %v", err)
		}
		if res.Role != "reviewer" || res.Slot != "reviewer" || res.Workflow != "flow" {
			t.Fatalf("unexpected resolution: %+v", res)
		}
		if len(res.PlannedCommands) != 3 {
			t.Fatalf("expected prompt command for non-empty context, got %q", res.PlannedCommands)
		}
	})

	t.Run("zero matching slots injects shared section only", func(t *testing.T) {
		req := spawnWorkflowRequest(t, wfDir)
		req.Workflow = "flow"
		req.Role = "docs" // exists in role sources but no slot binds it
		res, err := Spawn(context.Background(), req)
		if err != nil {
			t.Fatalf("Spawn failed: %v", err)
		}
		if res.Role != "docs" || res.Slot != "" || res.Workflow != "flow" {
			t.Fatalf("unexpected resolution: %+v", res)
		}
		if len(res.PlannedCommands) != 3 {
			t.Fatalf("expected prompt command for shared context, got %q", res.PlannedCommands)
		}
		prompt := res.PlannedCommands[2][4]
		if !strings.Contains(prompt, flowShared) {
			t.Fatalf("prompt missing shared section:\n%s", prompt)
		}
		for _, notWant := range []string{"## for:", "Reviewer-only", "Coder-only"} {
			if strings.Contains(prompt, notWant) {
				t.Fatalf("shared-only prompt must not contain %q:\n%s", notWant, prompt)
			}
		}
	})

	t.Run("two or more matching slots fail fast", func(t *testing.T) {
		req := spawnWorkflowRequest(t, wfDir)
		req.Workflow = "multi"
		req.Role = "coder"
		if _, err := Spawn(context.Background(), req); err == nil {
			t.Fatal("expected ambiguity error, got nil")
		} else if !strings.Contains(err.Error(), "multiple slots") {
			t.Fatalf("error %q does not mention multiple slots", err)
		}
	})

	t.Run("explicit --slot disambiguates the same role", func(t *testing.T) {
		req := spawnWorkflowRequest(t, wfDir)
		req.Workflow = "multi"
		req.Role = "coder"
		req.Slot = "b"
		res, err := Spawn(context.Background(), req)
		if err != nil {
			t.Fatalf("Spawn failed: %v", err)
		}
		if res.Role != "coder" || res.Slot != "b" {
			t.Fatalf("unexpected resolution: %+v", res)
		}
	})
}

func TestSpawnWorkflowIdentityFlagsWithoutRun(t *testing.T) {
	wfDir := writeSpawnWorkflows(t, map[string]string{"flow.md": spawnWorkflowDoc})
	req := spawnWorkflowRequest(t, wfDir)
	req.Workflow = "flow"
	req.Slot = "reviewer"
	req.WorkItemID = "wi-1"
	req.WISet = true
	req.Ref = "gh:org/repo#12"
	req.RefSet = true
	req.ParentRun = "run-0"
	req.ParentRunSet = true
	req.Mode = "fleet" // explicit --mode wins over default_mode swarm
	req.ModeSet = true

	res, err := Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	if !runIDPattern.MatchString(res.RunID) {
		t.Fatalf("RunID = %q, want auto-generated run-<unix-hex>-<rand-hex>", res.RunID)
	}
	if res.WorkItemID != "wi-1" || res.Ref != "gh:org/repo#12" || res.ParentRun != "run-0" || res.Mode != "fleet" {
		t.Fatalf("unexpected identity fields: %+v", res)
	}
	if err := ValidateIdentifier(res.AttemptID); err != nil {
		t.Fatalf("AttemptID %q invalid: %v", res.AttemptID, err)
	}
}

func TestSpawnWorkflowExplicitRunKeepsRunID(t *testing.T) {
	wfDir := writeSpawnWorkflows(t, map[string]string{"flow.md": spawnWorkflowDoc})
	req := spawnWorkflowRequest(t, wfDir)
	req.Workflow = "flow"
	req.Role = "reviewer"
	req.RunID = "run-explicit"
	req.RunSet = true
	// --mode unset: workflow default_mode is still inherited.

	res, err := Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	if res.RunID != "run-explicit" {
		t.Fatalf("RunID = %q, want explicit run-explicit", res.RunID)
	}
	if res.Mode != "swarm" {
		t.Fatalf("Mode = %q, want inherited swarm", res.Mode)
	}
	if res.Slot != "reviewer" {
		t.Fatalf("Slot = %q, want reviewer", res.Slot)
	}
}

func TestSpawnWorkflowFailFast(t *testing.T) {
	wfDir := writeSpawnWorkflows(t, map[string]string{
		"flow.md": spawnWorkflowDoc,
		"ghostrole.md": workflowDoc(`name = "ghostflow"
description = "binds a missing role"
slot_x = "ghostrole"`, `# Ghost

Shared ghost guidance.
`),
		"badmode.md": workflowDoc(`name = "badmode"
description = "invalid default_mode"
default_mode = "bogus"
slot_reviewer = "reviewer"`, `# Bad

Shared bad guidance.
`),
		"badfor.md": workflowDoc(`name = "badfor"
description = "undeclared for heading"
slot_reviewer = "reviewer"`, `# BadFor

Shared badfor guidance.

## for: reviewer
Reviewer guidance.

## for: ghost
Ghost guidance.
`),
		"nodesc.md": workflowDoc(`name = "nodesc"
slot_reviewer = "reviewer"`, `# NoDesc

Shared nodesc guidance.
`),
		"sparse.md": workflowDoc(`name = "sparse"
description = "no shared section"
slot_reviewer = "reviewer"`, `## for: reviewer
Reviewer guidance only.
`),
	})

	tests := []struct {
		name       string
		mutate     func(*SpawnRequest)
		wantStderr string
	}{
		{"workflow without role or slot", func(r *SpawnRequest) { r.Workflow = "flow" }, "requires --role or --slot"},
		{"slot without workflow", func(r *SpawnRequest) { r.Role = "reviewer"; r.Slot = "reviewer" }, "--slot requires --workflow"},
		{"role and slot disagree", func(r *SpawnRequest) { r.Workflow = "flow"; r.Role = "coder"; r.Slot = "reviewer" }, "does not match"},
		{"unknown workflow", func(r *SpawnRequest) { r.Workflow = "ghost"; r.Slot = "reviewer" }, "not found"},
		{"undeclared slot", func(r *SpawnRequest) { r.Workflow = "flow"; r.Slot = "ghost" }, "does not declare slot"},
		{"missing bound role", func(r *SpawnRequest) { r.Workflow = "ghostflow"; r.Slot = "x" }, `unknown role "ghostrole"`},
		{"invalid default_mode", func(r *SpawnRequest) { r.Workflow = "badmode"; r.Role = "reviewer" }, "default_mode"},
		{"undeclared for slot", func(r *SpawnRequest) { r.Workflow = "badfor"; r.Role = "reviewer" }, `undeclared slot "ghost"`},
		{"missing description", func(r *SpawnRequest) { r.Workflow = "nodesc"; r.Role = "reviewer" }, `missing required field "description"`},
		{"non-native kind with workflow context", func(r *SpawnRequest) {
			r.Workflow = "flow"
			r.Role = "worker" // resolves 0 slots -> shared context on a pig role
		}, "Herdr-native"},
		{"non-native task with non-empty workflow context", func(r *SpawnRequest) {
			r.Workflow = "flow"
			r.Role = "worker"
			r.Task = "do work"
		}, "--task auto-prompt"},
		{"non-native task with empty workflow context", func(r *SpawnRequest) {
			r.Workflow = "sparse"
			r.Role = "worker" // resolves 0 slots -> empty shared context on a pig role
			r.Task = "do work"
		}, "--task auto-prompt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := spawnWorkflowRequest(t, wfDir)
			tt.mutate(&req)

			var runCalls int
			stubRunCmd(t, func(context.Context, string, ...string) ([]byte, error) {
				runCalls++
				return nil, errors.New("unexpected runCmd")
			})
			stateFile := filepath.Join(t.TempDir(), "state.json")
			req.StateFile = stateFile
			req.DryRun = false // config errors must precede the HERDR_ENV check

			if _, err := Spawn(context.Background(), req); err == nil {
				t.Fatal("expected error, got nil")
			} else if !strings.Contains(err.Error(), tt.wantStderr) {
				t.Fatalf("error %q does not contain %q", err, tt.wantStderr)
			}
			if runCalls != 0 {
				t.Fatalf("runCmd called %d times despite fail-fast error", runCalls)
			}
			if _, err := os.Stat(stateFile); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("state.json must not be created on failure (stat err = %v)", err)
			}
		})
	}
}

func TestSpawnWorkflowNonNativeSlotBindingFailsFast(t *testing.T) {
	// A slot-bound role resolving to a non-native kind with non-empty
	// workflow context must fail in resolveSpawnConfig even in --dry-run.
	wfDir := writeSpawnWorkflows(t, map[string]string{
		"pigflow.md": workflowDoc(`name = "pigflow"
description = "pig-bound workflow"
slot_worker = "worker"`, `# Pig

Shared pig guidance.

## for: worker
Worker guidance.
`),
	})
	req := spawnWorkflowRequest(t, wfDir)
	req.Workflow = "pigflow"
	req.Slot = "worker"
	req.DryRun = true

	if _, err := Spawn(context.Background(), req); err == nil {
		t.Fatal("expected non-native workflow guard error, got nil")
	} else if !strings.Contains(err.Error(), "Herdr-native") {
		t.Fatalf("error %q does not mention Herdr-native requirement", err)
	}
}

func TestSpawnWorkflowEmptyContextSkipsPrompt(t *testing.T) {
	// "sparse" has no shared text and reviewer has no ## for: section, so the
	// resolved workflow context is empty for an unbound role.
	wfDir := writeSpawnWorkflows(t, map[string]string{
		"sparse.md": workflowDoc(`name = "sparse"
description = "no shared section"
slot_reviewer = "reviewer"`, `## for: reviewer
Reviewer guidance only.
`),
	})
	req := spawnWorkflowRequest(t, wfDir)
	req.Workflow = "sparse"
	req.Role = "docs" // 0 matching slots -> shared-only context, which is empty

	res, err := Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("Spawn dry-run failed: %v", err)
	}
	if res.Workflow != "sparse" || res.Slot != "" {
		t.Fatalf("unexpected resolution: %+v", res)
	}
	for _, cmd := range res.PlannedCommands {
		if len(cmd) >= 3 && cmd[1] == "agent" && cmd[2] == "prompt" {
			t.Fatalf("empty workflow context and no --task must not plan a prompt: %q", res.PlannedCommands)
		}
	}
	if len(res.PlannedCommands) != 2 {
		t.Fatalf("got %d planned commands, want 2 (no prompt): %q", len(res.PlannedCommands), res.PlannedCommands)
	}
}

func TestSpawnWorkflowLiveRecordsMetadata(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	paneID := "w1:p9"
	order := stubLiveSpawnPane(t, paneID, "term-42")
	wfDir := writeSpawnWorkflows(t, map[string]string{"flow.md": spawnWorkflowDoc})
	stateFile := filepath.Join(t.TempDir(), "state.json")

	req := spawnWorkflowRequest(t, wfDir)
	req.DryRun = false
	req.Workflow = "flow"
	req.Slot = "reviewer"
	req.Task = "check the diff"
	req.StateFile = stateFile

	res, err := Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	if res.Workflow != "flow" || res.Slot != "reviewer" || res.Role != "reviewer" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if !runIDPattern.MatchString(res.RunID) {
		t.Fatalf("RunID = %q, want auto-generated run-<unix-hex>-<rand-hex>", res.RunID)
	}
	if res.Mode != "swarm" {
		t.Fatalf("Mode = %q, want inherited swarm", res.Mode)
	}

	// terminal_id anchor must be captured before the agent launches, and the
	// composed prompt must be delivered via herdr agent prompt.
	snapIdx, startIdx, promptIdx := -1, -1, -1
	for i, c := range *order {
		switch {
		case c == "herdr api snapshot":
			snapIdx = i
		case strings.HasPrefix(c, "herdr agent start "):
			startIdx = i
		case strings.HasPrefix(c, "herdr agent prompt "):
			promptIdx = i
		}
	}
	if snapIdx < 0 || startIdx < 0 || promptIdx < 0 {
		t.Fatalf("missing expected calls in order %q", *order)
	}
	if snapIdx > startIdx {
		t.Fatalf("terminal_id snapshot (idx %d) must precede agent start (idx %d): %q", snapIdx, startIdx, *order)
	}
	if promptIdx < startIdx {
		t.Fatalf("agent prompt (idx %d) must follow agent start (idx %d): %q", promptIdx, startIdx, *order)
	}

	st, err := LoadState(stateFile)
	if err != nil {
		t.Fatalf("LoadState failed: %v", err)
	}
	meta := st.ByPaneID[paneID]
	want := RoleMeta{
		Role: "reviewer", Workflow: "flow", Slot: "reviewer",
		RunID: res.RunID, AttemptID: res.AttemptID, Mode: "swarm",
		TerminalID: "term-42",
	}
	if meta != want {
		t.Fatalf("persisted meta = %+v, want %+v", meta, want)
	}
}

func TestSpawnWorkflowEmptyContextNonNativeLive(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	paneID := "w1:p9"
	var calls []string
	stubRunCmd(t, func(ctx context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		if len(args) >= 2 && args[0] == "pane" && args[1] == "split" {
			return []byte(fmt.Sprintf(`{"result":{"pane":{"workspace_id":"w1","tab_id":"t1","pane_id":%q}}}`, paneID)), nil
		}
		return []byte(`{}`), nil
	})
	orig := fetchSnapshot
	fetchSnapshot = func(context.Context) (Snapshot, error) {
		return Snapshot{Panes: []Pane{{PaneID: paneID, TerminalID: "term-7", WorkspaceID: "w1", TabID: "t1"}}}, nil
	}
	t.Cleanup(func() { fetchSnapshot = orig })

	wfDir := writeSpawnWorkflows(t, map[string]string{
		"sparse.md": workflowDoc(`name = "sparse"
description = "no shared section"
slot_reviewer = "reviewer"`, `## for: reviewer
Reviewer guidance only.
`),
	})
	stateFile := filepath.Join(t.TempDir(), "state.json")
	req := spawnWorkflowRequest(t, wfDir)
	req.DryRun = false
	req.Workflow = "sparse"
	req.Role = "worker" // pig kind, 0 matching slots -> empty shared context
	req.StateFile = stateFile

	res, err := Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	if res.Workflow != "sparse" || res.Slot != "" {
		t.Fatalf("unexpected result: %+v", res)
	}
	for _, c := range calls {
		if strings.Contains(c, "agent prompt") {
			t.Fatalf("empty workflow context must not deliver a prompt, calls: %q", calls)
		}
	}
	st, err := LoadState(stateFile)
	if err != nil {
		t.Fatalf("LoadState failed: %v", err)
	}
	meta := st.ByPaneID[paneID]
	if meta.Workflow != "sparse" || meta.Slot != "" || meta.Role != "worker" {
		t.Fatalf("persisted meta = %+v, want workflow=sparse slot empty role=worker", meta)
	}
	if meta.RunID == "" || meta.AttemptID == "" || meta.TerminalID != "term-7" {
		t.Fatalf("identity fields must be recorded for workflow spawn: %+v", meta)
	}
}

func TestSpawnWorkflowDirPrecedence(t *testing.T) {
	flagDir := writeSpawnWorkflows(t, map[string]string{
		"flagflow.md": workflowDoc(`name = "flagflow"
description = "from --workflows-dir"
slot_reviewer = "reviewer"`, `# Flag

Flag dir guidance.
`),
	})
	envDir := writeSpawnWorkflows(t, map[string]string{
		"envflow.md": workflowDoc(`name = "envflow"
description = "from PADDOCK_WORKFLOWS_DIR"
slot_reviewer = "reviewer"`, `# Env

Env dir guidance.
`),
	})

	t.Run("WorkflowsDir beats PADDOCK_WORKFLOWS_DIR", func(t *testing.T) {
		t.Setenv("PADDOCK_WORKFLOWS_DIR", envDir)
		req := spawnWorkflowRequest(t, flagDir)
		req.Workflow = "flagflow"
		req.Role = "reviewer"
		res, err := Spawn(context.Background(), req)
		if err != nil {
			t.Fatalf("Spawn failed: %v", err)
		}
		if res.Workflow != "flagflow" {
			t.Fatalf("Workflow = %q, want flagflow", res.Workflow)
		}
		// The env-dir workflow is shadowed by the explicit dir.
		req.Workflow = "envflow"
		if _, err := Spawn(context.Background(), req); err == nil {
			t.Fatal("expected envflow to be shadowed by --workflows-dir, got nil error")
		}
	})

	t.Run("PADDOCK_WORKFLOWS_DIR used when WorkflowsDir unset", func(t *testing.T) {
		t.Setenv("PADDOCK_WORKFLOWS_DIR", envDir)
		req := spawnWorkflowRequest(t, "")
		req.Workflow = "envflow"
		req.Role = "reviewer"
		res, err := Spawn(context.Background(), req)
		if err != nil {
			t.Fatalf("Spawn failed: %v", err)
		}
		if res.Workflow != "envflow" {
			t.Fatalf("Workflow = %q, want envflow", res.Workflow)
		}
	})
}

func TestSpawnWorkflowNonWorkflowSpawnClearsFields(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	paneID := "w1:p9"
	stubLiveSpawnPane(t, paneID, "term-42")
	stateFile := filepath.Join(t.TempDir(), "state.json")
	st := State{}
	SetRoleMeta(&st, paneID, RoleMeta{
		Role: "old", Purpose: "stale",
		Workflow: "flow", Slot: "reviewer",
		RunID: "run-old", AttemptID: "att-old", Mode: "fleet",
		TerminalID: "term-old",
	})
	if err := SaveState(stateFile, st); err != nil {
		t.Fatal(err)
	}

	req := SpawnRequest{
		Role:        "coder",
		RoleSources: writeSpawnRoles(t, map[string]string{"coder": spawnWorkflowRoleTOML("coder", "claude", "")}),
		Purpose:     "plain spawn",
		CWD:         "/tmp/work",
		StateFile:   stateFile,
	}
	res, err := Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("Spawn failed: %v", err)
	}
	if res.Workflow != "" || res.Slot != "" {
		t.Fatalf("non-workflow spawn must not emit workflow fields: %+v", res)
	}
	loaded, err := LoadState(stateFile)
	if err != nil {
		t.Fatalf("LoadState failed: %v", err)
	}
	meta := loaded.ByPaneID[paneID]
	if meta != (RoleMeta{Role: "coder", Purpose: "plain spawn"}) {
		t.Fatalf("stale workflow/identity fields must be cleared, got %+v", meta)
	}
}

// A --workflow spawn without --run auto-generates run_id, so the live path
// must capture the terminal_id anchor before launchAgent and fail closed --
// no agent start, no prompt, no state.json -- when the anchor cannot be
// verified.
func TestSpawnWorkflowLiveFailsClosedWithoutTerminalAnchor(t *testing.T) {
	t.Setenv("HERDR_ENV", "1")
	paneID := "w1:p9"
	wfDir := writeSpawnWorkflows(t, map[string]string{"flow.md": spawnWorkflowDoc})

	setup := func(t *testing.T, snap Snapshot, snapErr error) *[]string {
		t.Helper()
		var calls []string
		stubRunCmd(t, func(ctx context.Context, name string, args ...string) ([]byte, error) {
			calls = append(calls, name+" "+strings.Join(args, " "))
			if len(args) >= 2 && args[0] == "pane" && args[1] == "split" {
				return []byte(fmt.Sprintf(`{"result":{"pane":{"workspace_id":"w1","tab_id":"t1","pane_id":%q}}}`, paneID)), nil
			}
			return []byte(`{}`), nil
		})
		orig := fetchSnapshot
		fetchSnapshot = func(context.Context) (Snapshot, error) {
			if snapErr != nil {
				return Snapshot{}, snapErr
			}
			return snap, nil
		}
		t.Cleanup(func() { fetchSnapshot = orig })
		return &calls
	}

	newReq := func(t *testing.T) SpawnRequest {
		t.Helper()
		req := spawnWorkflowRequest(t, wfDir)
		req.DryRun = false
		req.Workflow = "flow"
		req.Slot = "reviewer"
		req.StateFile = filepath.Join(t.TempDir(), "state.json")
		return req
	}

	assertFailClosed := func(t *testing.T, req SpawnRequest, err error, calls *[]string, wantErr string) {
		t.Helper()
		if err == nil {
			t.Fatal("expected fail-closed error, got nil")
		}
		if !strings.Contains(err.Error(), wantErr) {
			t.Fatalf("error %q does not contain %q", err, wantErr)
		}
		for _, c := range *calls {
			if strings.Contains(c, "agent start") || strings.Contains(c, "agent prompt") {
				t.Fatalf("agent must not launch without terminal anchor, calls: %q", *calls)
			}
		}
		if _, statErr := os.Stat(req.StateFile); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("state.json must not be created when anchor capture fails (stat err = %v)", statErr)
		}
	}

	t.Run("snapshot lookup failure", func(t *testing.T) {
		calls := setup(t, Snapshot{}, errors.New("snapshot unavailable"))
		req := newReq(t)
		_, err := Spawn(context.Background(), req)
		assertFailClosed(t, req, err, calls, "terminal_id")
	})

	t.Run("empty terminal_id", func(t *testing.T) {
		snap := Snapshot{Panes: []Pane{{PaneID: paneID, WorkspaceID: "w1", TabID: "t1"}}}
		calls := setup(t, snap, nil)
		req := newReq(t)
		_, err := Spawn(context.Background(), req)
		assertFailClosed(t, req, err, calls, "empty terminal_id")
	})
}
