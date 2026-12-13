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

type verdictRecordOptions struct {
	req    paddock.VerdictRecordRequest
	asJSON bool
}

type verdictListOptions struct {
	req    paddock.VerdictListRequest
	asJSON bool
}

func runVerdict(prog string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printVerdictUsage(prog, stdout)
		return 0
	}
	switch args[0] {
	case "record":
		return runVerdictRecord(prog, args[1:], stdout, stderr)
	case "list":
		return runVerdictList(prog, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "%s verdict: unknown subcommand %q\n", prog, args[0])
		printVerdictUsage(prog, stderr)
		return 2
	}
}

func printVerdictUsage(prog string, w io.Writer) {
	fmt.Fprintf(w, "Usage:\n  %s verdict record --sha SHA --result pass|fail [flags]\n  %s verdict list --run ID [flags]\n\nrecord flags:\n  --sha SHA        commit SHA, abbreviation, or HEAD (required)\n  --result R       verdict result: pass or fail (required)\n  --run ID         run ID (required outside Herdr; must match verified context inside Herdr)\n  --wi ID          work item ID\n  --target T       verdict target: wi, spec, or final (default wi)\n  --summary TEXT   free-text summary\n  --role ROLE      actor role (required outside Herdr; must match verified role inside Herdr)\n  --slot SLOT      workflow slot (must match verified slot inside Herdr)\n  --mode MODE      execution mode: fleet or swarm\n  --ledger-dir D   override ledger root directory\n  --state-file P   path to state.json\n  --json           output JSON\n\nlist flags:\n  --run ID         run ID to list verdicts for (required)\n  --wi ID          filter by work item ID\n  --sha SHA        filter by commit SHA (normalized like record)\n  --ledger-dir D   override ledger root directory\n  --json           output JSON\n", prog, prog)
}

func runVerdictRecord(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseVerdictRecordFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	cwd, _ := os.Getwd()
	opts.req.CWD = cwd
	opts.req.PaneID = os.Getenv("HERDR_PANE_ID")
	ev, path, err := paddock.RecordVerdict(context.Background(), opts.req, paddock.FetchSnapshot)
	if err != nil {
		fmt.Fprintf(stderr, "%s verdict record: %v\n", prog, err)
		if errors.Is(err, paddock.ErrInvalidInput) {
			return 2
		}
		return 1
	}
	if err := writeVerdictRecord(stdout, ev, path, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s verdict record: %v\n", prog, err)
		return 1
	}
	return 0
}

func parseVerdictRecordFlags(prog string, args []string, stderr io.Writer) (verdictRecordOptions, error) {
	var opts verdictRecordOptions
	fs := flag.NewFlagSet(prog+" verdict record", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.req.SHA, "sha", "", "commit SHA, abbreviation, or HEAD (required)")
	fs.StringVar(&opts.req.Result, "result", "", "verdict result: pass or fail (required)")
	fs.StringVar(&opts.req.RunID, "run", "", "run ID (required outside Herdr)")
	fs.StringVar(&opts.req.WorkItemID, "wi", "", "work item ID")
	fs.StringVar(&opts.req.Target, "target", "", "verdict target: wi, spec, or final (default wi)")
	fs.StringVar(&opts.req.Summary, "summary", "", "free-text summary")
	fs.StringVar(&opts.req.Role, "role", "", "actor role (required outside Herdr)")
	fs.StringVar(&opts.req.Slot, "slot", "", "workflow slot")
	fs.StringVar(&opts.req.Mode, "mode", "", "execution mode: fleet or swarm")
	fs.StringVar(&opts.req.LedgerDir, "ledger-dir", "", "override ledger root directory")
	fs.StringVar(&opts.req.StateFile, "state-file", paddock.DefaultStatePath(), "path to state.json")
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return verdictRecordOptions{}, err
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "%s verdict record: unexpected argument %q\n", prog, fs.Arg(0))
		return verdictRecordOptions{}, flag.ErrHelp
	}
	return opts, nil
}

func writeVerdictRecord(w io.Writer, ev paddock.Event, path string, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(ev)
	}
	fmt.Fprintf(w, "recorded verdict=%s commit_sha=%s run_id=%s target=%s event_id=%s file=%s\n",
		ev.Verdict, ev.CommitSHA, ev.RunID, ev.Target, ev.EventID, path)
	return nil
}

func runVerdictList(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseVerdictListFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	cwd, _ := os.Getwd()
	opts.req.CWD = cwd
	events, err := paddock.ListVerdicts(context.Background(), opts.req)
	if err != nil {
		fmt.Fprintf(stderr, "%s verdict list: %v\n", prog, err)
		if errors.Is(err, paddock.ErrInvalidInput) {
			return 2
		}
		return 1
	}
	if err := writeVerdictList(stdout, events, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s verdict list: %v\n", prog, err)
		return 1
	}
	return 0
}

func parseVerdictListFlags(prog string, args []string, stderr io.Writer) (verdictListOptions, error) {
	var opts verdictListOptions
	fs := flag.NewFlagSet(prog+" verdict list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.req.RunID, "run", "", "run ID to list verdicts for (required)")
	fs.StringVar(&opts.req.WorkItemID, "wi", "", "filter by work item ID")
	fs.StringVar(&opts.req.SHA, "sha", "", "filter by commit SHA (normalized like record)")
	fs.StringVar(&opts.req.LedgerDir, "ledger-dir", "", "override ledger root directory")
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return verdictListOptions{}, err
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "%s verdict list: unexpected argument %q\n", prog, fs.Arg(0))
		return verdictListOptions{}, flag.ErrHelp
	}
	return opts, nil
}

func writeVerdictList(w io.Writer, events []paddock.Event, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(events)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TS\tVERDICT\tSHA\tRUN\tWI\tTARGET\tSUMMARY\tEVENT")
	for _, ev := range events {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			ev.Timestamp,
			ev.Verdict,
			ev.CommitSHA,
			ev.RunID,
			dashIfEmpty(ev.WorkItemID),
			dashIfEmpty(ev.Target),
			escapeForTerminal(ev.Summary),
			ev.EventID,
		)
	}
	return tw.Flush()
}
