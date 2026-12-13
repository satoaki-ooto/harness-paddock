package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"paddock/internal/paddock"
)

type gateCheckOptions struct {
	req    paddock.GateCheckRequest
	asJSON bool
}

// stringSliceFlag collects a repeatable string flag into a slice.
type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }

func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func runGate(prog string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printGateUsage(prog, stdout)
		return 0
	}
	switch args[0] {
	case "check":
		return runGateCheck(prog, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "%s gate: unknown subcommand %q\n", prog, args[0])
		printGateUsage(prog, stderr)
		return 2
	}
}

func printGateUsage(prog string, w io.Writer) {
	fmt.Fprintf(w, "Usage:\n  %s gate check [flags]\n\ncheck flags:\n  --run ID           run ID (required)\n  --wi ID            work item ID (omit to evaluate across all WIs for run+SHA)\n  --sha SHA          commit SHA, abbreviation, or HEAD (required)\n  --workflow NAME    workflow name (requires --gate)\n  --gate NAME        gate name declared as gate_<name> in the workflow (requires --workflow)\n  --require R        required \"<role>:pass\" verdict (repeatable; overrides --workflow/--gate)\n  --allow-asserted   also accept provenance \"asserted\" verdicts\n  --ledger-dir D     override ledger root directory\n  --workflows-dir D  override workflow directory (skips project/global merge)\n  --json             output JSON\n", prog)
}

func runGateCheck(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseGateCheckFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	cwd, _ := os.Getwd()
	opts.req.CWD = cwd
	result, err := paddock.CheckGate(context.Background(), opts.req)
	if err != nil {
		fmt.Fprintf(stderr, "%s gate check: %v\n", prog, err)
		if errors.Is(err, paddock.ErrInvalidInput) {
			return 2
		}
		return 1
	}
	if err := writeGateResult(stdout, result, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s gate check: %v\n", prog, err)
		return 1
	}
	if result.Passed {
		return 0
	}
	return 3
}

func parseGateCheckFlags(prog string, args []string, stderr io.Writer) (gateCheckOptions, error) {
	var opts gateCheckOptions
	var requires stringSliceFlag
	fs := flag.NewFlagSet(prog+" gate check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.req.RunID, "run", "", "run ID (required)")
	fs.StringVar(&opts.req.WorkItemID, "wi", "", "work item ID")
	fs.StringVar(&opts.req.SHA, "sha", "", "commit SHA, abbreviation, or HEAD (required)")
	fs.StringVar(&opts.req.Workflow, "workflow", "", "workflow name (requires --gate)")
	fs.StringVar(&opts.req.Gate, "gate", "", "gate name declared as gate_<name> in the workflow (requires --workflow)")
	fs.Var(&requires, "require", "required \"<role>:pass\" verdict (repeatable; overrides --workflow/--gate)")
	fs.BoolVar(&opts.req.AllowAsserted, "allow-asserted", false, "also accept provenance \"asserted\" verdicts")
	fs.StringVar(&opts.req.LedgerDir, "ledger-dir", "", "override ledger root directory")
	fs.StringVar(&opts.req.WorkflowsDir, "workflows-dir", "", "override workflow directory (skips project/global merge)")
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return gateCheckOptions{}, err
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "%s gate check: unexpected argument %q\n", prog, fs.Arg(0))
		return gateCheckOptions{}, flag.ErrHelp
	}
	opts.req.Require = requires
	return opts, nil
}

func writeGateResult(w io.Writer, res paddock.GateCheckResult, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	status := "FAILED"
	if res.Passed {
		status = "PASSED"
	}
	fmt.Fprintf(w, "gate check %s: run=%s commit_sha=%s\n", status, res.RunID, res.CommitSHA)
	if res.WorkItemID != "" {
		fmt.Fprintf(w, "  wi_id=%s\n", res.WorkItemID)
	}
	if res.Workflow != "" {
		fmt.Fprintf(w, "  workflow=%s gate=%s\n", res.Workflow, res.Gate)
	}
	for _, m := range res.Matched {
		fmt.Fprintf(w, "  matched %s: verdict=%s event_id=%s ts=%s provenance=%s origin_mode=%s commit_sha=%s\n",
			m.Role, m.Verdict, m.EventID, m.Timestamp, m.Provenance, m.OriginMode, m.CommitSHA)
	}
	for _, f := range res.Failures {
		fmt.Fprintf(w, "  failure %s: required=%s reason=%s\n", f.Role, f.Required, f.Reason)
	}
	return nil
}
