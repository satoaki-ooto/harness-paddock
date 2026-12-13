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
	"text/tabwriter"

	"paddock/internal/paddock"
)

type memoryAddOptions struct {
	req    paddock.MemoryAddRequest
	asJSON bool
}

type memoryListOptions struct {
	req    paddock.MemoryListRequest
	asJSON bool
}

// stringSliceFlag collects a repeatable string flag (e.g. --ref a --ref b).
type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func runMemory(prog string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printMemoryUsage(prog, stdout)
		return 0
	}
	switch args[0] {
	case "add":
		return runMemoryAdd(prog, args[1:], stdout, stderr)
	case "list":
		return runMemoryList(prog, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "%s memory: unknown subcommand %q\n", prog, args[0])
		printMemoryUsage(prog, stderr)
		return 2
	}
}

func printMemoryUsage(prog string, w io.Writer) {
	fmt.Fprintf(w, "Usage:\n  %s memory add --type decision|nit|handoff --body TEXT [flags]\n  %s memory list [flags]\n\nadd flags:\n  --type T        memory type: decision, nit, or handoff (required)\n  --body TEXT     note body (required)\n  --run ID        run ID (required outside Herdr or without a verified pane)\n  --wi ID         work item ID\n  --ref REF       external reference (repeatable)\n  --role ROLE     actor role\n  --mode MODE     execution mode: fleet or swarm\n  --ledger-dir D  override ledger root directory\n  --state-file P  path to state.json\n  --json          output JSON\n\nlist flags:\n  --run ID        filter by run ID (omit to scan all runs)\n  --wi ID         filter by work item ID\n  --type T        filter by memory type: decision, nit, or handoff\n  --ledger-dir D  override ledger root directory\n  --json          output JSON\n", prog, prog)
}

func runMemoryAdd(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseMemoryAddFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	cwd, _ := os.Getwd()
	opts.req.CWD = cwd
	opts.req.PaneID = os.Getenv("HERDR_PANE_ID")
	ev, path, err := paddock.AddMemory(context.Background(), opts.req, paddock.FetchSnapshot)
	if err != nil {
		fmt.Fprintf(stderr, "%s memory add: %v\n", prog, err)
		if errors.Is(err, paddock.ErrInvalidInput) {
			return 2
		}
		return 1
	}
	if err := writeMemoryAdd(stdout, ev, path, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s memory add: %v\n", prog, err)
		return 1
	}
	return 0
}

func parseMemoryAddFlags(prog string, args []string, stderr io.Writer) (memoryAddOptions, error) {
	var opts memoryAddOptions
	fs := flag.NewFlagSet(prog+" memory add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.req.Type, "type", "", "memory type: decision, nit, or handoff (required)")
	fs.StringVar(&opts.req.Body, "body", "", "note body (required)")
	fs.StringVar(&opts.req.RunID, "run", "", "run ID (required outside Herdr)")
	fs.StringVar(&opts.req.WorkItemID, "wi", "", "work item ID")
	fs.Var((*stringSliceFlag)(&opts.req.Refs), "ref", "external reference (repeatable)")
	fs.StringVar(&opts.req.Role, "role", "", "actor role")
	fs.StringVar(&opts.req.Mode, "mode", "", "execution mode: fleet or swarm")
	fs.StringVar(&opts.req.LedgerDir, "ledger-dir", "", "override ledger root directory")
	fs.StringVar(&opts.req.StateFile, "state-file", paddock.DefaultStatePath(), "path to state.json")
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return memoryAddOptions{}, err
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "%s memory add: unexpected argument %q\n", prog, fs.Arg(0))
		return memoryAddOptions{}, flag.ErrHelp
	}
	return opts, nil
}

func writeMemoryAdd(w io.Writer, ev paddock.Event, path string, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(ev)
	}
	fmt.Fprintf(w, "recorded memory_type=%s run_id=%s event_id=%s file=%s\n",
		ev.MemoryType, ev.RunID, ev.EventID, path)
	return nil
}

func runMemoryList(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseMemoryListFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	cwd, _ := os.Getwd()
	opts.req.CWD = cwd
	events, err := paddock.ListMemory(context.Background(), opts.req)
	if err != nil {
		fmt.Fprintf(stderr, "%s memory list: %v\n", prog, err)
		if errors.Is(err, paddock.ErrInvalidInput) {
			return 2
		}
		return 1
	}
	if err := writeMemoryList(stdout, events, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s memory list: %v\n", prog, err)
		return 1
	}
	return 0
}

func parseMemoryListFlags(prog string, args []string, stderr io.Writer) (memoryListOptions, error) {
	var opts memoryListOptions
	fs := flag.NewFlagSet(prog+" memory list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.req.RunID, "run", "", "filter by run ID (omit to scan all runs)")
	fs.StringVar(&opts.req.WorkItemID, "wi", "", "filter by work item ID")
	fs.StringVar(&opts.req.Type, "type", "", "filter by memory type: decision, nit, or handoff")
	fs.StringVar(&opts.req.LedgerDir, "ledger-dir", "", "override ledger root directory")
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return memoryListOptions{}, err
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "%s memory list: unexpected argument %q\n", prog, fs.Arg(0))
		return memoryListOptions{}, flag.ErrHelp
	}
	return opts, nil
}

func writeMemoryList(w io.Writer, events []paddock.Event, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(events)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TS\tTYPE\tRUN\tWI\tROLE\tBODY\tREFS\tEVENT")
	for _, ev := range events {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			ev.Timestamp,
			ev.MemoryType,
			ev.RunID,
			dashIfEmpty(ev.WorkItemID),
			dashIfEmpty(escapeForTerminal(ev.ActorRole)),
			escapeForTerminal(ev.Body),
			dashIfEmpty(escapeForTerminal(strings.Join(ev.Refs, ","))),
			ev.EventID,
		)
	}
	return tw.Flush()
}
