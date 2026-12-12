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

type contextOptions struct {
	stateFile string
	asJSON    bool
}

func runContext(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseContextFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	pc, err := paddock.ResolvePaneContext(context.Background(), opts.stateFile, os.Getenv("HERDR_PANE_ID"), paddock.FetchSnapshot)
	if err != nil {
		fmt.Fprintf(stderr, "%s context: %v\n", prog, err)
		return 1
	}
	if err := writePaneContext(stdout, pc, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s context: %v\n", prog, err)
		return 1
	}
	return 0
}

func parseContextFlags(prog string, args []string, stderr io.Writer) (contextOptions, error) {
	var opts contextOptions
	fs := flag.NewFlagSet(prog+" context", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	fs.StringVar(&opts.stateFile, "state-file", paddock.DefaultStatePath(), "path to state.json")
	if err := fs.Parse(args); err != nil {
		return contextOptions{}, err
	}
	return opts, nil
}

func writePaneContext(w io.Writer, pc paddock.PaneContext, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(pc)
	}
	fmt.Fprintf(w, "pane_id=%s\nrole=%s\n", pc.PaneID, pc.Role)
	for _, f := range []struct {
		key string
		val string
	}{
		{"purpose", pc.Purpose},
		{"workflow", pc.Workflow},
		{"slot", pc.Slot},
		{"run_id", pc.RunID},
		{"wi_id", pc.WorkItemID},
		{"attempt_id", pc.AttemptID},
		{"parent_run", pc.ParentRun},
		{"ref", pc.Ref},
		{"mode", pc.Mode},
	} {
		if f.val != "" {
			fmt.Fprintf(w, "%s=%s\n", f.key, f.val)
		}
	}
	return nil
}
