package paddock

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
)

// HookPushRef is one parsed `git push` stdin line:
// <local ref> <local sha> <remote ref> <remote sha>
type HookPushRef struct {
	LocalRef  string
	LocalSHA  string
	RemoteRef string
	RemoteSHA string
}

// ParsePrePushRefs reads git pre-push stdin lines, skipping blank lines.
// Every non-blank line must contain exactly four fields; any malformed line
// fails closed so the push is aborted rather than partially evaluated.
func ParsePrePushRefs(r io.Reader) ([]HookPushRef, error) {
	refs := []HookPushRef{}
	if r == nil {
		return refs, nil
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		localRef, localSHA, remoteRef, remoteSHA, ok := splitPrePushFields(line)
		if !ok {
			return nil, fmt.Errorf("malformed pre-push stdin line %d: expected 4 fields (<local ref> <local sha> <remote ref> <remote sha>): %q", lineNo, line)
		}
		refs = append(refs, HookPushRef{
			LocalRef:  localRef,
			LocalSHA:  localSHA,
			RemoteRef: remoteRef,
			RemoteSHA: remoteSHA,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read pre-push stdin: %w", err)
	}
	return refs, nil
}

// splitPrePushFields splits one pre-push stdin line into its four fields by
// peeling the last three ASCII-space-separated tokens off the right: the
// local ref itself may contain spaces (reflog-style names like
// "HEAD@{1 day ago}" or Unicode whitespace), which strings.Fields would
// corrupt. All four fields must be non-empty.
func splitPrePushFields(line string) (localRef, localSHA, remoteRef, remoteSHA string, ok bool) {
	rest := line
	tokens := make([]string, 3)
	for i := 2; i >= 0; i-- {
		idx := strings.LastIndexByte(rest, ' ')
		if idx < 0 {
			return "", "", "", "", false
		}
		tokens[i] = rest[idx+1:]
		rest = rest[:idx]
	}
	localSHA, remoteRef, remoteSHA = tokens[0], tokens[1], tokens[2]
	localRef = rest
	ok = localRef != "" && strings.TrimSpace(localRef) != "" &&
		localSHA != "" && remoteRef != "" && remoteSHA != ""
	return localRef, localSHA, remoteRef, remoteSHA, ok
}

// HookRunContextOptions carries the inputs ResolveHookRunContext needs,
// injectable so tests never touch the process environment or live Herdr.
type HookRunContextOptions struct {
	HerdrEnv      string                                  // e.g. os.Getenv("HERDR_ENV")
	PaneID        string                                  // e.g. os.Getenv("HERDR_PANE_ID")
	EnvRunID      string                                  // e.g. os.Getenv("PADDOCK_RUN_ID")
	StatePath     string                                  // resolved via DefaultStatePath() when empty
	FetchSnapshot func(context.Context) (Snapshot, error) // defaults to FetchSnapshot when nil
}

// HookRunContext is the resolved run context for `pdk hook run pre-push`.
// Active is false for pass-through (no enforced run); RunID and Workflow
// describe the enforced run when Active is true.
type HookRunContext struct {
	Active   bool
	RunID    string
	Workflow string
}

// ResolveHookRunContext classifies whether a paddock run is active for the
// calling hook process, following the pre-push failure-mode decision table:
//
//   - Outside Herdr or with an empty pane ID, and for untracked panes or
//     tracked panes with an empty recorded run_id (e.g. a human pane labelled
//     only via `pdk role set`), the context passes through when PADDOCK_RUN_ID
//     is empty and activates that run ID otherwise — the empty recorded
//     run_id is classified here BEFORE any anchor verification or snapshot
//     fetch so relabelled panes never fail closed spuriously.
//   - A tracked pane with a non-empty recorded run_id must verify its
//     terminal_id anchor via ResolvePaneContext; any failure (stale or
//     missing anchor including a SetRole-cleared one, snapshot error,
//     corrupt state) fails closed regardless of PADDOCK_RUN_ID.
//   - A verified pane run_id that disagrees with a non-empty PADDOCK_RUN_ID,
//     or a verified context that lost its run_id, also fails closed.
func ResolveHookRunContext(ctx context.Context, opts HookRunContextOptions) (HookRunContext, error) {
	statePath := opts.StatePath
	if statePath == "" {
		statePath = DefaultStatePath()
	}
	fetchSnapshot := opts.FetchSnapshot
	if fetchSnapshot == nil {
		fetchSnapshot = FetchSnapshot
	}
	if opts.HerdrEnv != "1" || opts.PaneID == "" {
		if opts.EnvRunID == "" {
			return HookRunContext{}, nil
		}
		return HookRunContext{Active: true, RunID: opts.EnvRunID}, nil
	}
	// An empty resolved state path means PADDOCK_STATE_FILE, XDG_STATE_HOME,
	// and HOME are all unset: LoadState("") would silently pass through, so
	// fail closed instead.
	if statePath == "" {
		return HookRunContext{}, fmt.Errorf("cannot resolve state.json path for pane %s: PADDOCK_STATE_FILE, XDG_STATE_HOME, and HOME are all unset", opts.PaneID)
	}
	st, err := LoadState(statePath)
	if err != nil {
		return HookRunContext{}, err
	}
	meta, ok := st.ByPaneID[opts.PaneID]
	if !ok || meta.RunID == "" {
		if opts.EnvRunID == "" {
			return HookRunContext{}, nil
		}
		return HookRunContext{Active: true, RunID: opts.EnvRunID}, nil
	}
	pc, err := ResolvePaneContext(ctx, statePath, opts.PaneID, fetchSnapshot)
	if err != nil {
		return HookRunContext{}, err
	}
	if pc.RunID == "" {
		return HookRunContext{}, fmt.Errorf("pane %s verified against live snapshot but recorded run_id is empty (state file %s)", opts.PaneID, statePath)
	}
	if opts.EnvRunID != "" && opts.EnvRunID != pc.RunID {
		return HookRunContext{}, fmt.Errorf("PADDOCK_RUN_ID %q disagrees with verified pane %s run_id %q (state file %s)", opts.EnvRunID, opts.PaneID, pc.RunID, statePath)
	}
	return HookRunContext{Active: true, RunID: pc.RunID, Workflow: pc.Workflow}, nil
}

// HookRunOptions configures RunPrePushHook. Stdin supplies the git pre-push
// ref lines; an empty or unread stdin is treated as no pushed refs.
type HookRunOptions struct {
	Context      HookRunContextOptions
	LedgerDir    string
	WorkflowsDir string
	CWD          string
	Stdin        io.Reader
}

// HookRunRefFailure pairs one pushed ref with the gate result that rejected
// it, so the CLI can print per-ref diagnostics before aborting the push.
type HookRunRefFailure struct {
	Ref    HookPushRef
	Result GateCheckResult
}

// HookRunResult summarizes a `pdk hook run pre-push` evaluation. Failed lists
// every non-deletion pushed ref whose CheckGate evaluation did not pass; the
// caller maps a non-empty Failed to exit 3 after printing diagnostics.
type HookRunResult struct {
	Active   bool
	RunID    string
	Workflow string
	Gate     string
	Failed   []HookRunRefFailure
}

// RunPrePushHook implements `pdk hook run pre-push`: it resolves the active
// run context, parses stdin ref lines, skips branch deletions (all-zero local
// SHA matching the repo's object format), and evaluates each remaining pushed
// tip SHA through CheckGate with AllowAsserted false and no work-item scope.
// Context, stdin, git, workflow, and ledger errors are returned for the CLI
// to map to exit 1 (or 2 for ErrInvalidInput); gate failures are reported in
// the result so every failing ref can be diagnosed before the push aborts.
func RunPrePushHook(ctx context.Context, opts HookRunOptions) (HookRunResult, error) {
	runCtx, err := ResolveHookRunContext(ctx, opts.Context)
	if err != nil {
		return HookRunResult{}, err
	}
	result := HookRunResult{
		Active: runCtx.Active,
		RunID:  runCtx.RunID,
		Failed: []HookRunRefFailure{},
	}
	if !runCtx.Active {
		return result, nil
	}
	refs, err := ParsePrePushRefs(opts.Stdin)
	if err != nil {
		return HookRunResult{}, err
	}
	if len(refs) == 0 {
		return result, nil
	}
	cwd := opts.CWD
	if cwd == "" {
		cwd = "."
	}
	zeroSHA, err := hookRunZeroSHA(ctx, cwd)
	if err != nil {
		return HookRunResult{}, err
	}
	var pushed []HookPushRef
	for _, ref := range refs {
		if ref.LocalSHA != zeroSHA {
			pushed = append(pushed, ref)
		}
	}
	if len(pushed) == 0 {
		return result, nil
	}
	wf, gate, err := hookRunWorkflowGate(opts.WorkflowsDir, cwd, runCtx.Workflow)
	if err != nil {
		return HookRunResult{}, err
	}
	result.Workflow, result.Gate = wf, gate
	for _, ref := range pushed {
		commitSHA, err := hookRunCommitSHA(ctx, cwd, ref.LocalSHA, len(zeroSHA))
		if err != nil {
			return HookRunResult{}, err
		}
		res, err := CheckGate(ctx, GateCheckRequest{
			RunID:         runCtx.RunID,
			WorkItemID:    "",
			SHA:           commitSHA,
			Workflow:      wf,
			Gate:          gate,
			AllowAsserted: false,
			LedgerDir:     opts.LedgerDir,
			WorkflowsDir:  opts.WorkflowsDir,
			CWD:           cwd,
		})
		if err != nil {
			return HookRunResult{}, err
		}
		if !res.Passed {
			result.Failed = append(result.Failed, HookRunRefFailure{Ref: ref, Result: res})
		}
	}
	return result, nil
}

// hookRunCommitSHA peels a pushed ref's local object ID to the commit it
// ultimately points at. git reports the local SHA of an annotated tag push
// as the tag object ID, which is not a commit and would fail CheckGate's
// NormalizeCommitSHA prefix match; `<sha>^{commit}` resolves annotated and
// lightweight tags to their commit while staying the identity for plain
// commits, and rejects trees/blobs so the push fails closed.
func hookRunCommitSHA(ctx context.Context, cwd, sha string, wantLen int) (string, error) {
	out, err := runCmd(ctx, "git", "-C", cwd, "rev-parse", "--verify", "--end-of-options", sha+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve pushed object %s to a commit in %s: %w", sha, cwd, err)
	}
	commit := strings.TrimSpace(string(out))
	if len(commit) != wantLen || !isLowerHexSHA(commit) {
		return "", fmt.Errorf("git resolved pushed object %s to unexpected commit SHA %q (want %d lowercase hex chars)", sha, commit, wantLen)
	}
	return commit, nil
}

// hookRunZeroSHA returns the all-zero object ID for the repository at cwd
// (40 '0's for SHA-1, 64 for SHA-256); git reports a deleted ref's local SHA
// as this value on pre-push stdin.
func hookRunZeroSHA(ctx context.Context, cwd string) (string, error) {
	out, err := runCmd(ctx, "git", "-C", cwd, "rev-parse", "--show-object-format")
	if err != nil {
		return "", fmt.Errorf("resolve git object format for %s: %w", cwd, err)
	}
	n, err := commitSHAHexLen(strings.TrimSpace(string(out)))
	if err != nil {
		return "", fmt.Errorf("resolve git object format for %s: %w", cwd, err)
	}
	return strings.Repeat("0", n), nil
}

// hookRunWorkflowGate resolves the Workflow/Gate pair forwarded to CheckGate.
// It returns the active workflow's name and "push" only when a spec with that
// name exists and declares a non-empty gate_push; otherwise "" / "" so
// CheckGate falls back to the default reviewer:pass requirement. Workflow
// directory and parse failures are returned so the hook fails closed.
func hookRunWorkflowGate(workflowsDir, cwd, workflow string) (string, string, error) {
	if workflow == "" {
		return "", "", nil
	}
	var sources []WorkflowSource
	if workflowsDir != "" {
		sources = []WorkflowSource{{Dir: workflowsDir, Scope: "custom", Explicit: true}}
	} else {
		sources = DefaultWorkflowSources(cwd)
	}
	specs, err := LoadWorkflowSpecsFromSources(sources)
	if err != nil {
		return "", "", err
	}
	for _, spec := range specs {
		if spec.Name == workflow && len(spec.Gates["push"]) > 0 {
			return spec.Name, "push", nil
		}
	}
	return "", "", nil
}
