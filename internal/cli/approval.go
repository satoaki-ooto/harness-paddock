package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"paddock/internal/paddock"
)

// runApproval dispatches `pdk approval <record|list>`. stdin carries the
// record payload. Approval observation code never reads Herdr, run, or
// state context: subject comes only from the payload and repository only
// from the opt-in --repo-context flag.
func runApproval(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		printApprovalUsage(prog, stdout)
		return 0
	}
	if len(args) == 0 {
		printApprovalUsage(prog, stderr)
		return 2
	}
	switch args[0] {
	case "record":
		return runApprovalRecord(prog, args[1:], stdin, stdout, stderr)
	case "list":
		return runApprovalList(prog, args[1:], stdout, stderr)
	default:
		// Fixed diagnostic only: args[0] may carry rejected input and is
		// never echoed.
		fmt.Fprintf(stderr, "%s approval: unknown subcommand\n", prog)
		printApprovalUsage(prog, stderr)
		return 2
	}
}

func printApprovalUsage(prog string, w io.Writer) {
	fmt.Fprintf(w, "Usage:\n  %s approval record [--repo-context] [--ledger-dir DIR] [--json] < payload.json\n  %s approval list [--ledger-dir DIR] [--json]\n\nrecord reads one JSON observation payload (at most 65536 bytes) from stdin;\nevery field is validated against closed enumerations and unsupported fields\nare rejected without echoing input.\n\nrecord flags:\n  --repo-context  attach an opaque repository correlation key (requires a git checkout)\n  --ledger-dir D  override ledger root directory\n  --json          output JSON\n\nlist flags:\n  --ledger-dir D  override ledger root directory\n  --json          output JSON\n", prog, prog)
}

func runApprovalRecord(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var repoContext, asJSON bool
	var ledgerDir string
	fs := newApprovalFlagSet(prog, "record")
	fs.BoolVar(&repoContext, "repo-context", false, "attach an opaque repository correlation key (requires a git checkout)")
	fs.StringVar(&ledgerDir, "ledger-dir", "", "override ledger root directory")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return approvalFlagError(prog, "record", err, stdout, stderr)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "%s approval record: unexpected positional argument\n", prog)
		return 2
	}

	// Order of operations: payload validation runs before any filesystem
	// side effect, so rejected input creates no directory, key file, or
	// event.
	ev, err := paddock.ParseApprovalPayload(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "%s approval record: %v\n", prog, err)
		if errors.Is(err, paddock.ErrInvalidInput) {
			return 2
		}
		return 1
	}

	ledgerRoot := approvalLedgerRoot(ledgerDir)
	if ledgerRoot == "" {
		fmt.Fprintf(stderr, "%s approval record: ledger root is empty\n", prog)
		return 1
	}

	if repoContext {
		key, err := approvalRepoContextKey(ledgerRoot)
		if err != nil {
			// Fixed diagnostic only: the error can carry the working
			// directory and git stderr, neither of which may be echoed.
			fmt.Fprintf(stderr, "%s approval record: --repo-context: cannot resolve repository correlation key\n", prog)
			return 1
		}
		ev.Repository = key
	}

	stored, err := paddock.WriteApproval(ledgerRoot, ev)
	if err != nil {
		fmt.Fprintf(stderr, "%s approval record: %v\n", prog, err)
		return 1
	}
	if err := writeApprovalRecord(stdout, stored, asJSON); err != nil {
		fmt.Fprintf(stderr, "%s approval record: %v\n", prog, err)
		return 1
	}
	return 0
}

func runApprovalList(prog string, args []string, stdout, stderr io.Writer) int {
	var ledgerDir string
	var asJSON bool
	fs := newApprovalFlagSet(prog, "list")
	fs.StringVar(&ledgerDir, "ledger-dir", "", "override ledger root directory")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return approvalFlagError(prog, "list", err, stdout, stderr)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "%s approval list: unexpected positional argument\n", prog)
		return 2
	}
	ledgerRoot := approvalLedgerRoot(ledgerDir)
	if ledgerRoot == "" {
		fmt.Fprintf(stderr, "%s approval list: ledger root is empty\n", prog)
		return 1
	}
	events, err := paddock.LoadApprovals(ledgerRoot)
	if err != nil {
		fmt.Fprintf(stderr, "%s approval list: %v\n", prog, err)
		return 1
	}
	if err := writeApprovalList(stdout, events, asJSON); err != nil {
		fmt.Fprintf(stderr, "%s approval list: %v\n", prog, err)
		return 1
	}
	return 0
}

// newApprovalFlagSet builds the non-echoing FlagSet every approval
// subcommand uses: the flag package's own diagnostics (which quote rejected
// flags and values) go to io.Discard and Usage is silenced, so only the
// fixed diagnostics printed by the caller ever reach the user.
func newApprovalFlagSet(prog, sub string) *flag.FlagSet {
	fs := flag.NewFlagSet(prog+" approval "+sub, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

// approvalFlagError maps a FlagSet parse failure to its exit code: flag.ErrHelp
// prints usage to stdout and exits 0; anything else prints the fixed
// invalid-arguments diagnostic to stderr and exits 2. err.Error() is never
// printed because the flag package embeds the rejected flag or value in it.
func approvalFlagError(prog, sub string, err error, stdout, stderr io.Writer) int {
	if errors.Is(err, flag.ErrHelp) {
		printApprovalUsage(prog, stdout)
		return 0
	}
	fmt.Fprintf(stderr, "%s approval %s: invalid arguments (see '%s approval %s --help')\n", prog, sub, prog, sub)
	return 2
}

// approvalLedgerRoot resolves the ledger root: an explicit --ledger-dir
// wins, otherwise the standard DefaultLedgerRoot precedence applies.
func approvalLedgerRoot(flagDir string) string {
	if flagDir != "" {
		return flagDir
	}
	return paddock.DefaultLedgerRoot()
}

// approvalRepoContextKey derives the opt-in opaque repository correlation
// key for the caller's working directory.
func approvalRepoContextKey(ledgerRoot string) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return paddock.ApprovalRepoCorrelationKey(context.Background(), ledgerRoot, cwd)
}

func writeApprovalRecord(w io.Writer, ev paddock.ApprovalEvent, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(ev)
	}
	fmt.Fprintf(w, "recorded approval event_id=%s ts=%s\n", ev.EventID, ev.Timestamp)
	return nil
}

func writeApprovalList(w io.Writer, events []paddock.ApprovalEvent, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(events)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TS\tHARNESS\tREQUEST\tOPERATION\tRECOMMENDATION\tCHOICE\tSOURCE\tEVENT")
	for _, ev := range events {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			ev.Timestamp,
			ev.Harness,
			ev.RequestKind,
			ev.Operation,
			ev.Recommendation,
			ev.Choice,
			ev.ChoiceSource,
			ev.EventID,
		)
	}
	return tw.Flush()
}
