package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"paddock/internal/paddock"
)

type closeOptions struct {
	req    paddock.CloseRequest
	asJSON bool
}

func runClose(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseCloseFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	opts.req.SelfPaneID = os.Getenv("HERDR_PANE_ID")
	res, err := paddock.Close(context.Background(), opts.req)
	if err != nil {
		fmt.Fprintf(stderr, "%s close: %v\n", prog, err)
		return 1
	}
	if err := writeCloseResult(stdout, res, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s close: %v\n", prog, err)
		return 1
	}
	return 0
}

func parseCloseFlags(prog string, args []string, stderr io.Writer) (closeOptions, error) {
	pos, flagArgs := popLeadingPositionals(args, 1)
	var opts closeOptions
	fs := flag.NewFlagSet(prog+" close", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&opts.req.Force, "force", false, "allow closing panes not managed in state.json")
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	fs.StringVar(&opts.req.StateFile, "state-file", paddock.DefaultStatePath(), "path to state.json")
	if err := fs.Parse(flagArgs); err != nil {
		return closeOptions{}, err
	}
	pos = append(pos, fs.Args()...)
	if len(pos) < 1 {
		fmt.Fprintf(stderr, "%s close: <pane-id|agent-name> is required\n", prog)
		return closeOptions{}, flag.ErrHelp
	}
	opts.req.Target = pos[0]
	return opts, nil
}

func writeCloseResult(w io.Writer, res paddock.CloseResult, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	fmt.Fprintf(w, "closed pane=%s agent=%s role=%s\n", res.PaneID, dashIfEmpty(res.AgentName), dashIfEmpty(res.Role))
	return nil
}
