package paddock

import (
	"context"
	"fmt"
	"strings"
)

// CheckGate resolves the gate requirements for req, normalizes the commit
// SHA and repo key, loads the run's ledger events, and evaluates them with
// EvaluateGate. Requirement precedence is strict: explicit --require entries
// win over --workflow + --gate, which win over the default reviewer:pass.
//
// CheckGate is strictly read-only: it performs no writes to the ledger,
// state.json, or the repository. Input and validation failures wrap
// ErrInvalidInput (the CLI maps them to exit 2); git resolution, workflow
// directory/parse, and ledger I/O failures are plain errors (exit 1).
func CheckGate(ctx context.Context, req GateCheckRequest) (GateCheckResult, error) {
	if err := validateGateCheckInput(req); err != nil {
		return GateCheckResult{}, err
	}
	cwd := req.CWD
	if cwd == "" {
		cwd = "."
	}
	requirements, err := gateCheckRequirements(req, cwd)
	if err != nil {
		return GateCheckResult{}, err
	}
	sha, err := NormalizeCommitSHA(ctx, cwd, req.SHA)
	if err != nil {
		return GateCheckResult{}, err
	}
	repoKey, err := ResolveRepoKey(ctx, cwd)
	if err != nil {
		return GateCheckResult{}, err
	}
	ledgerRoot := req.LedgerDir
	if ledgerRoot == "" {
		ledgerRoot = DefaultLedgerRoot()
	}
	events, err := LoadRunEvents(ledgerRoot, repoKey, req.RunID)
	if err != nil {
		return GateCheckResult{}, err
	}
	return EvaluateGate(events, GateEvalOptions{
		RunID:         req.RunID,
		WorkItemID:    req.WorkItemID,
		CommitSHA:     sha,
		Workflow:      req.Workflow,
		Gate:          req.Gate,
		Requirements:  requirements,
		AllowAsserted: req.AllowAsserted,
	}), nil
}

// validateGateCheckInput checks the flags that are invalid regardless of
// git or ledger state: --run (required), optional --wi identifier syntax,
// --sha (required, not option-like), and the --workflow/--gate pairing.
func validateGateCheckInput(req GateCheckRequest) error {
	if req.RunID == "" {
		return fmt.Errorf("%w: --run is required", ErrInvalidInput)
	}
	if err := ValidateIdentifier(req.RunID); err != nil {
		return fmt.Errorf("%w: --run: %v", ErrInvalidInput, err)
	}
	if req.WorkItemID != "" {
		if err := ValidateIdentifier(req.WorkItemID); err != nil {
			return fmt.Errorf("%w: --wi: %v", ErrInvalidInput, err)
		}
	}
	if req.SHA == "" {
		return fmt.Errorf("%w: --sha is required", ErrInvalidInput)
	}
	if strings.HasPrefix(req.SHA, "-") {
		return fmt.Errorf("%w: --sha %q looks like a command-line option", ErrInvalidInput, req.SHA)
	}
	if (req.Workflow != "") != (req.Gate != "") {
		return fmt.Errorf("%w: --workflow and --gate must be specified together", ErrInvalidInput)
	}
	if req.Workflow != "" {
		if err := ValidateIdentifier(req.Workflow); err != nil {
			return fmt.Errorf("%w: --workflow: %v", ErrInvalidInput, err)
		}
		if err := ValidateIdentifier(req.Gate); err != nil {
			return fmt.Errorf("%w: --gate: %v", ErrInvalidInput, err)
		}
	}
	return nil
}

// gateCheckRequirements resolves the requirement list in strict precedence
// order: explicit --require entries, then the named workflow gate, then the
// default reviewer:pass.
func gateCheckRequirements(req GateCheckRequest, cwd string) ([]GateRequirement, error) {
	if len(req.Require) > 0 {
		return gateCheckParseRequirements(req.Require)
	}
	if req.Workflow != "" && req.Gate != "" {
		return gateCheckWorkflowRequirements(req, cwd)
	}
	return []GateRequirement{{Role: "reviewer", Result: "pass", Raw: "reviewer:pass"}}, nil
}

// gateCheckParseRequirements parses "<role>:<result>" entries and drops
// duplicates while preserving first-seen order.
func gateCheckParseRequirements(raws []string) ([]GateRequirement, error) {
	reqs := make([]GateRequirement, 0, len(raws))
	seen := make(map[string]bool, len(raws))
	for _, raw := range raws {
		req, err := ParseGateRequirement(raw)
		if err != nil {
			return nil, err
		}
		if seen[req.Raw] {
			continue
		}
		seen[req.Raw] = true
		reqs = append(reqs, req)
	}
	return reqs, nil
}

// gateCheckWorkflowRequirements loads workflow definitions and extracts the
// requirements declared under gate_<req.Gate>. A missing workflow, an
// undeclared or empty gate, or an unparseable entry is ErrInvalidInput;
// workflow directory and parse failures are plain errors.
func gateCheckWorkflowRequirements(req GateCheckRequest, cwd string) ([]GateRequirement, error) {
	var sources []WorkflowSource
	if req.WorkflowsDir != "" {
		sources = []WorkflowSource{{Dir: req.WorkflowsDir, Scope: "custom", Explicit: true}}
	} else {
		sources = DefaultWorkflowSources(cwd)
	}
	specs, err := LoadWorkflowSpecsFromSources(sources)
	if err != nil {
		return nil, err
	}
	var wf *WorkflowSpec
	for i := range specs {
		if specs[i].Name == req.Workflow {
			wf = &specs[i]
			break
		}
	}
	if wf == nil {
		return nil, fmt.Errorf("%w: workflow %q not found", ErrInvalidInput, req.Workflow)
	}
	entries := wf.Gates[req.Gate]
	if len(entries) == 0 {
		return nil, fmt.Errorf("%w: workflow %q does not declare gate %q", ErrInvalidInput, req.Workflow, req.Gate)
	}
	return gateCheckParseRequirements(entries)
}
