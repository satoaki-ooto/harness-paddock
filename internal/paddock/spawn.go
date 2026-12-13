package paddock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

var ErrKindOverride = errors.New("kind override not allowed")

type SpawnRequest struct {
	Branch      string
	Create      bool
	Role        string
	Kind        string
	Model       string
	Effort      string
	Name        string
	Purpose     string
	Task        string
	Wait        bool
	DryRun      bool
	ExtraArgs   []string
	RoleSources []RoleSource
	StateFile   string
	CWD         string
	Target      *string
	Tab         *string
	TabLabel    *string
	Direction   *string
	RunID       string
	WorkItemID  string
	Ref         string
	ParentRun   string
	Mode        string
	Workflow    string
	Slot        string
	// WorkflowsDir overrides workflow definition discovery for --workflow
	// (skips PADDOCK_WORKFLOWS_DIR and project/global sources).
	WorkflowsDir string
	// The *Set flags record that the corresponding CLI flag was explicitly
	// provided, so explicitly empty values (e.g. --ref "") fail fast instead
	// of reading as unset. Only the CLI layer sets them.
	RunSet       bool
	WISet        bool
	RefSet       bool
	ParentRunSet bool
	ModeSet      bool
	WorkflowSet  bool
	SlotSet      bool
	// From HERDR_WORKSPACE_ID; not a targeting override.
	CallerWorkspaceID string
}

type SpawnResult struct {
	WorkspaceID     string     `json:"workspace_id,omitempty"`
	TabID           string     `json:"tab_id,omitempty"`
	TabLabel        string     `json:"tab_label,omitempty"`
	PaneID          string     `json:"pane_id,omitempty"`
	AgentName       string     `json:"agent_name,omitempty"`
	Kind            string     `json:"kind"`
	Model           string     `json:"model,omitempty"`
	Effort          string     `json:"effort,omitempty"`
	Role            string     `json:"role"`
	Purpose         string     `json:"purpose,omitempty"`
	WorktreePath    string     `json:"worktree_path,omitempty"`
	Launcher        string     `json:"launcher"`
	DryRun          bool       `json:"dry_run,omitempty"`
	PlannedCommands [][]string `json:"planned_commands,omitempty"`
	RunID           string     `json:"run_id,omitempty"`
	WorkItemID      string     `json:"wi_id,omitempty"`
	AttemptID       string     `json:"attempt_id,omitempty"`
	ParentRun       string     `json:"parent_run,omitempty"`
	Ref             string     `json:"ref,omitempty"`
	Mode            string     `json:"mode,omitempty"`
	Workflow        string     `json:"workflow,omitempty"`
	Slot            string     `json:"slot,omitempty"`
}

type resolvedSpawn struct {
	spec      RoleSpec
	profile   AgentProfile
	model     string
	effort    string
	agentArgs []string
	placement placementPlan
	workflow  workflowBinding
}

type paneTarget struct {
	workspaceID  string
	tabID        string
	tabLabel     string
	paneID       string
	worktreePath string
}

func Spawn(ctx context.Context, req SpawnRequest) (SpawnResult, error) {
	resolved, err := resolveSpawnConfig(req)
	if err != nil {
		return SpawnResult{}, err
	}
	// A resolved --workflow counts as an active run: auto-generate run_id
	// when --run was omitted and inherit default_mode when --mode was unset,
	// before identity validation generates the attempt ID.
	if resolved.workflow.name != "" {
		if req.RunID == "" && !req.RunSet {
			runID, err := GenerateRunID()
			if err != nil {
				return SpawnResult{}, err
			}
			req.RunID = runID
		}
		if req.Mode == "" && !req.ModeSet {
			req.Mode = resolved.workflow.mode
		}
	}
	identity, err := resolveIdentity(req)
	if err != nil {
		return SpawnResult{}, err
	}
	if req.DryRun {
		return buildDryRunResult(req, resolved, identity), nil
	}
	if os.Getenv("HERDR_ENV") != "1" {
		return SpawnResult{}, errors.New("not running inside Herdr (HERDR_ENV != 1)")
	}
	return executeSpawn(ctx, req, resolved, identity)
}

// workflowBinding is the resolved --workflow/--slot/--role combination for a
// spawn. The zero value means no workflow was requested.
type workflowBinding struct {
	name    string // resolved workflow name
	slot    string // selected slot; "" when the role matched no slot (shared-only)
	role    string // role bound through the slot; "" keeps req.Role
	context string // shared + slot workflow text injected into the prompt
	mode    string // workflow default_mode, inherited when --mode is unset
}

// workflowSourcesFor resolves workflow definition sources for a spawn:
// --workflows-dir wins, then PADDOCK_WORKFLOWS_DIR and project/global
// discovery via DefaultWorkflowSources.
func workflowSourcesFor(req SpawnRequest) []WorkflowSource {
	if req.WorkflowsDir != "" {
		return []WorkflowSource{{Dir: req.WorkflowsDir, Scope: "custom", Explicit: true}}
	}
	return DefaultWorkflowSources(req.CWD)
}

// resolveWorkflowBinding resolves --workflow/--slot/--role into a concrete
// role, slot, and prompt context. It performs no I/O beyond reading workflow
// definitions and fails fast on invalid or ambiguous combinations.
func resolveWorkflowBinding(req SpawnRequest) (workflowBinding, error) {
	if req.WorkflowSet && req.Workflow == "" {
		return workflowBinding{}, errors.New("--workflow must not be empty")
	}
	if req.SlotSet && req.Slot == "" {
		return workflowBinding{}, errors.New("--slot must not be empty")
	}
	if req.Workflow == "" {
		if req.Slot != "" {
			return workflowBinding{}, errors.New("--slot requires --workflow")
		}
		return workflowBinding{}, nil
	}
	wf, err := GetWorkflowSpecFromSources(workflowSourcesFor(req), req.Workflow)
	if err != nil {
		return workflowBinding{}, err
	}
	roles, err := LoadRoleSpecsFromSources(req.RoleSources)
	if err != nil {
		return workflowBinding{}, err
	}
	if issues := ValidateWorkflow(wf, roles); len(issues) > 0 {
		msgs := make([]string, 0, len(issues))
		for _, issue := range issues {
			msgs = append(msgs, issue.Message)
		}
		return workflowBinding{}, fmt.Errorf("workflow %q is invalid: %s", wf.Name, strings.Join(msgs, "; "))
	}
	b := workflowBinding{name: wf.Name, mode: wf.DefaultMode}
	switch {
	case req.Slot != "":
		role, content, err := WorkflowSlotContent(wf, req.Slot)
		if err != nil {
			return workflowBinding{}, err
		}
		if req.Role != "" && req.Role != role {
			return workflowBinding{}, fmt.Errorf("--role %q does not match workflow %q slot %q (bound to %q)", req.Role, wf.Name, req.Slot, role)
		}
		b.slot, b.role, b.context = req.Slot, role, content
	case req.Role != "":
		matches := slotsBindingRole(wf, req.Role)
		switch len(matches) {
		case 0:
			b.context = WorkflowSharedContent(wf)
		case 1:
			role, content, err := WorkflowSlotContent(wf, matches[0])
			if err != nil {
				return workflowBinding{}, err
			}
			b.slot, b.role, b.context = matches[0], role, content
		default:
			return workflowBinding{}, fmt.Errorf("workflow %q binds role %q to multiple slots (%s); pass --slot to disambiguate", wf.Name, req.Role, strings.Join(matches, ", "))
		}
	default:
		return workflowBinding{}, fmt.Errorf("--workflow %q requires --role or --slot", wf.Name)
	}
	return b, nil
}

// slotsBindingRole returns the sorted slot names whose binding resolves to
// role.
func slotsBindingRole(wf WorkflowSpec, role string) []string {
	var out []string
	for slot, bound := range wf.Slots {
		if bound == role {
			out = append(out, slot)
		}
	}
	sort.Strings(out)
	return out
}

func resolveSpawnConfig(req SpawnRequest) (resolvedSpawn, error) {
	placement, err := resolvePlacement(req)
	if err != nil {
		return resolvedSpawn{}, err
	}
	binding, err := resolveWorkflowBinding(req)
	if err != nil {
		return resolvedSpawn{}, err
	}
	spec, err := GetRoleSpecFromSources(req.RoleSources, firstNonEmpty(binding.role, req.Role))
	if err != nil {
		return resolvedSpawn{}, err
	}
	if spec.DefaultKind != "" && req.Kind != "" && req.Kind != spec.DefaultKind {
		return resolvedSpawn{}, fmt.Errorf("%w: role %q pins default_kind %q but --kind %q was given (only --model/--effort may be overridden)", ErrKindOverride, spec.Name, spec.DefaultKind, req.Kind)
	}
	kind := firstNonEmpty(req.Kind, spec.DefaultKind)
	if kind == "" {
		return resolvedSpawn{}, fmt.Errorf("agent kind is required (set --kind or default_kind in role %q)", spec.Name)
	}
	profile, err := LookupAgent(kind)
	if err != nil {
		return resolvedSpawn{}, err
	}
	if req.Task != "" && !profile.HerdrNative {
		return resolvedSpawn{}, fmt.Errorf("--task auto-prompt is only supported for Herdr-native agents (not %q); use pane directly or pass prompt via --", profile.Kind)
	}
	if binding.context != "" && !profile.HerdrNative {
		return resolvedSpawn{}, fmt.Errorf("--workflow %q resolved non-empty workflow context, which agent kind %q cannot receive (workflow prompts require a Herdr-native kind)", binding.name, profile.Kind)
	}
	if err := ValidateExtraArgs(profile, spec.ExtraArgs, req.ExtraArgs); err != nil {
		return resolvedSpawn{}, err
	}
	model := firstNonEmpty(req.Model, spec.Model)
	effort := firstNonEmpty(req.Effort, spec.Effort)
	agentArgs, err := BuildAgentArgs(profile, model, effort, slices.Concat(spec.ExtraArgs, req.ExtraArgs))
	if err != nil {
		return resolvedSpawn{}, err
	}
	return resolvedSpawn{spec: spec, profile: profile, model: model, effort: effort, agentArgs: agentArgs, placement: placement, workflow: binding}, nil
}

func executeSpawn(ctx context.Context, req SpawnRequest, r resolvedSpawn, identity RunIdentity) (SpawnResult, error) {
	target, err := ensureTargetPane(ctx, req, r.placement)
	if err != nil {
		return SpawnResult{}, err
	}
	var terminalID string
	if identity.RunID != "" {
		terminalID, err = captureTerminalID(ctx, target.paneID)
		if err != nil {
			return SpawnResult{}, err
		}
	}
	agentName := req.Name
	if agentName == "" && r.profile.HerdrNative {
		agentName = MakeAgentName(r.spec.Name, target.paneID)
	}
	if err := launchAgent(ctx, r.profile, agentName, target.paneID, r.agentArgs); err != nil {
		return SpawnResult{}, err
	}
	meta := identity.roleMeta(r.spec.Name, req.Purpose, terminalID)
	meta.Workflow = r.workflow.name
	meta.Slot = r.workflow.slot
	if err := recordRoleState(req.StateFile, target.paneID, meta); err != nil {
		return SpawnResult{}, err
	}
	if err := submitInitialTask(ctx, r, agentName, req.Task, req.Wait); err != nil {
		return SpawnResult{}, err
	}
	res := SpawnResult{
		WorkspaceID:  target.workspaceID,
		TabID:        target.tabID,
		TabLabel:     target.tabLabel,
		PaneID:       target.paneID,
		AgentName:    agentName,
		Kind:         r.profile.Kind,
		Model:        r.model,
		Effort:       r.effort,
		Role:         r.spec.Name,
		Purpose:      req.Purpose,
		WorktreePath: target.worktreePath,
		Launcher:     launcherName(r.profile),
		Workflow:     r.workflow.name,
		Slot:         r.workflow.slot,
	}
	identity.applyToSpawnResult(&res)
	return res, nil
}

// captureTerminalID resolves the pane's terminal_id from a fresh snapshot.
// It fails closed so a --run spawn never launches an unanchored agent.
func captureTerminalID(ctx context.Context, paneID string) (string, error) {
	snap, err := fetchSnapshot(ctx)
	if err != nil {
		return "", fmt.Errorf("snapshot lookup for terminal_id anchor: %w", err)
	}
	for _, p := range snap.Panes {
		if p.PaneID == paneID {
			if p.TerminalID == "" {
				return "", fmt.Errorf("pane %s has empty terminal_id in snapshot", paneID)
			}
			return p.TerminalID, nil
		}
	}
	return "", fmt.Errorf("pane %s not found in snapshot", paneID)
}

func ensureTargetPane(ctx context.Context, req SpawnRequest, plan placementPlan) (paneTarget, error) {
	switch plan.mode {
	case placementWorktree:
		return ensureWorktreePane(ctx, req)
	case placementCurrentPane:
		return splitCurrentPane(ctx, req.CWD, plan.direction)
	case placementNewTab, placementExistingTab:
		if req.CallerWorkspaceID == "" {
			return paneTarget{}, fmt.Errorf("%s placement requires HERDR_WORKSPACE_ID (unset or empty)", plan.mode)
		}
		if plan.mode == placementNewTab {
			return createTabPane(ctx, plan, req.CWD, req.CallerWorkspaceID)
		}
		return splitExistingTabPane(ctx, plan, req.CWD, req.CallerWorkspaceID)
	default:
		return paneTarget{}, fmt.Errorf("unknown placement mode %q", plan.mode)
	}
}

func splitCurrentPane(ctx context.Context, cwd, direction string) (paneTarget, error) {
	out, err := runCmd(ctx, "herdr", "pane", "split", "--current", "--direction", direction, "--cwd", cwd, "--no-focus")
	if err != nil {
		return paneTarget{}, err
	}
	return parsePaneSplitResult(out, "")
}

func ensureWorktreePane(ctx context.Context, req SpawnRequest) (paneTarget, error) {
	wtPath, err := switchWorktree(ctx, req.Branch, req.Create)
	if err != nil {
		return paneTarget{}, err
	}
	snap, err := fetchSnapshot(ctx)
	if err != nil {
		return paneTarget{}, err
	}
	if existing, ok := findWorkspaceByWorktree(snap, wtPath); ok {
		return splitInExistingWorkspace(ctx, snap, existing, wtPath)
	}
	return openNewWorktreeWorkspace(ctx, req.CWD, wtPath, req.Branch)
}

func switchWorktree(ctx context.Context, branch string, create bool) (string, error) {
	args := []string{"switch"}
	if create {
		args = append(args, "--create")
	}
	args = append(args, branch, "--no-cd", "--format=json")
	out, err := runCmd(ctx, "wt", args...)
	if err != nil {
		return "", err
	}
	var resp struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(out, &resp); err != nil || resp.Path == "" {
		return "", fmt.Errorf("parse wt switch output: missing path")
	}
	return resp.Path, nil
}

func findWorkspaceByWorktree(snap Snapshot, wtPath string) (Workspace, bool) {
	clean := filepath.Clean(wtPath)
	for _, w := range snap.Workspaces {
		if w.Worktree != nil && filepath.Clean(w.Worktree.CheckoutPath) == clean {
			return w, true
		}
	}
	return Workspace{}, false
}

func splitInExistingWorkspace(ctx context.Context, snap Snapshot, ws Workspace, wtPath string) (paneTarget, error) {
	basePane := findPaneInWorkspace(snap, ws)
	if basePane == "" {
		return paneTarget{}, fmt.Errorf("no pane found in workspace %s", ws.WorkspaceID)
	}
	out, err := runCmd(ctx, "herdr", "pane", "split", "--pane", basePane, "--direction", "right", "--cwd", wtPath, "--no-focus")
	if err != nil {
		return paneTarget{}, err
	}
	return parsePaneSplitResult(out, wtPath)
}

func findPaneInWorkspace(snap Snapshot, ws Workspace) string {
	for _, p := range snap.Panes {
		if p.WorkspaceID == ws.WorkspaceID && p.TabID == ws.ActiveTabID {
			return p.PaneID
		}
	}
	for _, p := range snap.Panes {
		if p.WorkspaceID == ws.WorkspaceID {
			return p.PaneID
		}
	}
	return ""
}

func openNewWorktreeWorkspace(ctx context.Context, cwd, wtPath, branch string) (paneTarget, error) {
	listOut, err := runCmd(ctx, "herdr", "worktree", "list", "--cwd", cwd, "--json")
	if err != nil {
		return paneTarget{}, err
	}
	var listResp struct {
		Result struct {
			Source struct {
				RepoRoot string `json:"repo_root"`
			} `json:"source"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listOut, &listResp); err != nil || listResp.Result.Source.RepoRoot == "" {
		return paneTarget{}, fmt.Errorf("resolve repo_root from herdr worktree list")
	}
	openOut, err := runCmd(ctx, "herdr", "worktree", "open", "--cwd", listResp.Result.Source.RepoRoot, "--path", wtPath, "--label", branch, "--no-focus", "--json")
	if err != nil {
		return paneTarget{}, err
	}
	return parseWorktreeOpenResult(openOut, wtPath)
}

func parsePaneSplitResult(data []byte, wtPath string) (paneTarget, error) {
	var resp struct {
		Result struct {
			Pane struct {
				WorkspaceID string `json:"workspace_id"`
				TabID       string `json:"tab_id"`
				PaneID      string `json:"pane_id"`
			} `json:"pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &resp); err != nil || resp.Result.Pane.PaneID == "" {
		return paneTarget{}, fmt.Errorf("parse herdr pane split output")
	}
	p := resp.Result.Pane
	return paneTarget{workspaceID: p.WorkspaceID, tabID: p.TabID, paneID: p.PaneID, worktreePath: wtPath}, nil
}

func parseWorktreeOpenResult(data []byte, wtPath string) (paneTarget, error) {
	var resp struct {
		Result struct {
			Workspace struct {
				WorkspaceID string `json:"workspace_id"`
			} `json:"workspace"`
			Tab struct {
				TabID string `json:"tab_id"`
			} `json:"tab"`
			RootPane struct {
				PaneID string `json:"pane_id"`
			} `json:"root_pane"`
			Pane struct {
				PaneID string `json:"pane_id"`
			} `json:"pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return paneTarget{}, fmt.Errorf("parse herdr worktree open output: %w", err)
	}
	paneID := firstNonEmpty(resp.Result.RootPane.PaneID, resp.Result.Pane.PaneID)
	if paneID == "" {
		return paneTarget{}, fmt.Errorf("herdr worktree open returned no pane_id")
	}
	return paneTarget{
		workspaceID:  resp.Result.Workspace.WorkspaceID,
		tabID:        resp.Result.Tab.TabID,
		paneID:       paneID,
		worktreePath: wtPath,
	}, nil
}

func launchAgent(ctx context.Context, p AgentProfile, name, paneID string, args []string) error {
	if p.HerdrNative {
		cmdArgs := []string{"agent", "start", name, "--kind", p.Kind, "--pane", paneID}
		if len(args) > 0 {
			cmdArgs = append(cmdArgs, "--")
			cmdArgs = append(cmdArgs, args...)
		}
		_, err := runCmd(ctx, "herdr", cmdArgs...)
		return err
	}
	fullCmd := ShellJoin(append([]string{p.Binary}, args...))
	_, err := runCmd(ctx, "herdr", "pane", "run", paneID, fullCmd)
	return err
}

func recordRoleState(stateFile, paneID string, meta RoleMeta) error {
	st, err := LoadState(stateFile)
	if err != nil {
		return err
	}
	SetRoleMeta(&st, paneID, meta)
	return SaveState(stateFile, st)
}

func submitInitialTask(ctx context.Context, r resolvedSpawn, agentName, task string, wait bool) error {
	workflowContext := r.workflow.context
	if workflowContext == "" && task == "" {
		return nil
	}
	if !r.profile.HerdrNative {
		return fmt.Errorf("--task auto-prompt is only supported for Herdr-native agents (not %q); use pane directly or pass prompt via --", r.profile.Kind)
	}
	prompt := ComposeWorkflowPrompt(r.spec.Instructions, workflowContext, task)
	cmdArgs := []string{"agent", "prompt", agentName, prompt}
	if wait {
		cmdArgs = append(cmdArgs, "--wait")
	}
	_, err := runCmd(ctx, "herdr", cmdArgs...)
	return err
}

func buildDryRunResult(req SpawnRequest, r resolvedSpawn, identity RunIdentity) SpawnResult {
	cmds := plannedTargetCommands(req, r.placement)
	agentName := firstNonEmpty(req.Name, MakeAgentName(r.spec.Name, "<pane>"))
	if r.profile.HerdrNative {
		startCmd := []string{"herdr", "agent", "start", agentName, "--kind", r.profile.Kind, "--pane", "<pane_id>"}
		if len(r.agentArgs) > 0 {
			startCmd = append(startCmd, "--")
			startCmd = append(startCmd, r.agentArgs...)
		}
		cmds = append(cmds, startCmd)
		if r.workflow.context != "" || req.Task != "" {
			promptCmd := []string{"herdr", "agent", "prompt", agentName, ComposeWorkflowPrompt(r.spec.Instructions, r.workflow.context, req.Task)}
			if req.Wait {
				promptCmd = append(promptCmd, "--wait")
			}
			cmds = append(cmds, promptCmd)
		}
	} else {
		fullCmd := ShellJoin(append([]string{r.profile.Binary}, r.agentArgs...))
		cmds = append(cmds, []string{"herdr", "pane", "run", "<pane_id>", fullCmd})
		agentName = ""
	}
	res := SpawnResult{
		AgentName:       agentName,
		Kind:            r.profile.Kind,
		Model:           r.model,
		Effort:          r.effort,
		Role:            r.spec.Name,
		Purpose:         req.Purpose,
		Launcher:        launcherName(r.profile),
		DryRun:          true,
		PlannedCommands: cmds,
		Workflow:        r.workflow.name,
		Slot:            r.workflow.slot,
	}
	identity.applyToSpawnResult(&res)
	return res
}

func launcherName(p AgentProfile) string {
	if p.HerdrNative {
		return "herdr-agent"
	}
	return "herdr-pane-run"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

var runCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

var fetchSnapshot = FetchSnapshot
