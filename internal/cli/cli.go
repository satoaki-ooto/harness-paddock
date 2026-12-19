package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"
	"unicode/utf8"

	"paddock/internal/paddock"
)

var Version = "dev"

type listOptions struct {
	filter    paddock.Filter
	asJSON    bool
	stateFile string
}

func Run(prog string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printUsage(prog, stdout)
		return 0
	}
	switch args[0] {
	case "-v", "--version", "version":
		fmt.Fprintf(stdout, "%s %s\n", prog, Version)
		return 0
	case "list":
		return runList(prog, args[1:], stdout, stderr)
	case "context":
		return runContext(prog, args[1:], stdout, stderr)
	case "role":
		return runRole(prog, args[1:], stdout, stderr)
	case "workflow":
		return runWorkflow(prog, args[1:], stdout, stderr)
	case "spawn":
		return runSpawn(prog, args[1:], stdout, stderr)
	case "close":
		return runClose(prog, args[1:], stdout, stderr)
	case "skill":
		return runSkill(prog, args[1:], stdout, stderr)
	case "verdict":
		return runVerdict(prog, args[1:], stdout, stderr)
	case "gate":
		return runGate(prog, args[1:], stdout, stderr)
	case "memory":
		return runMemory(prog, args[1:], stdout, stderr)
	case "hook":
		return runHook(prog, args[1:], stdout, stderr, os.Stdin)
	case "approval":
		return runApproval(prog, args[1:], os.Stdin, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "%s: unknown subcommand %q\n", prog, args[0])
		printUsage(prog, stderr)
		return 2
	}
}

func printUsage(prog string, w io.Writer) {
	fmt.Fprintf(w, "Usage:\n  %s <subcommand> [flags]\n\nSubcommands:\n  list    List Herdr workspaces, tabs, panes, agents, and roles\n  context  Print the calling pane's verified role/run identity\n  role    Inspect and assign roles (list, get, set, unset)\n  workflow  Inspect and validate workflow definitions (list, get, validate)\n  spawn   Launch a role-assigned agent in a worktree or sibling pane\n  close   Close a managed pane/agent and remove it from state.json\n  skill   Manage the embedded agent skill (print, install, uninstall)\n  verdict Record and list review verdicts in the shared event ledger\n  gate    Evaluate join gate verdicts for a run/commit (check)\n  memory  Record and list derived project memory in the shared event ledger\n  hook    Manage the paddock git pre-push hook (install, status, uninstall, run)\n  approval  Record and list approval observations (record, list)\n", prog)
}

func runList(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseListFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	snap, err := paddock.FetchSnapshot(context.Background())
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", prog, err)
		return 1
	}
	st, err := paddock.LoadState(opts.stateFile)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", prog, err)
		return 1
	}
	entries := paddock.FilterEntries(paddock.BuildEntries(snap, st), opts.filter)
	if err := writeEntries(stdout, entries, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", prog, err)
		return 1
	}
	return 0
}

func parseListFlags(prog string, args []string, stderr io.Writer) (listOptions, error) {
	var opts listOptions
	fs := flag.NewFlagSet(prog+" list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	fs.BoolVar(&opts.filter.AgentsOnly, "agents-only", false, "show only panes running an agent")
	fs.StringVar(&opts.filter.Workspace, "workspace", "", "filter by workspace ID or label")
	fs.StringVar(&opts.filter.Worktree, "worktree", "", "filter by worktree checkout path")
	fs.StringVar(&opts.filter.Role, "role", "", "filter by role")
	fs.StringVar(&opts.filter.Kind, "kind", "", "filter by agent kind (claude, devin, agy, droid, ...)")
	fs.StringVar(&opts.filter.RunID, "run", "", "filter by run ID (requires matching live terminal_id anchor)")
	fs.StringVar(&opts.filter.Workflow, "workflow", "", "filter by workflow name (requires matching live terminal_id anchor)")
	fs.StringVar(&opts.stateFile, "state-file", paddock.DefaultStatePath(), "path to state.json")
	if err := fs.Parse(args); err != nil {
		return listOptions{}, err
	}
	// fs.Visit reports only explicitly supplied flags, so an omitted filter
	// still means "unfiltered" while --run "" / --workflow "" fail fast.
	var emptyFilter string
	fs.Visit(func(f *flag.Flag) {
		if emptyFilter == "" && (f.Name == "run" || f.Name == "workflow") && f.Value.String() == "" {
			emptyFilter = f.Name
		}
	})
	if emptyFilter != "" {
		err := fmt.Errorf("--%s must not be empty", emptyFilter)
		fmt.Fprintf(stderr, "%s list: %v\n", prog, err)
		return listOptions{}, err
	}
	return opts, nil
}

func writeEntries(w io.Writer, entries []paddock.Entry, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(entries)
	}
	return writeTable(w, entries)
}

func writeTable(w io.Writer, entries []paddock.Entry) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "WS\tLABEL\tTAB\tPANE\tKIND\tAGENT\tROLE\tSTATUS")
	for _, e := range entries {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			e.WorkspaceID,
			dashIfEmpty(e.WorkspaceLabel),
			e.TabID,
			formatPaneID(e.PaneID, e.Focused),
			dashIfEmpty(e.AgentKind),
			dashIfEmpty(e.AgentName),
			dashIfEmpty(e.Role),
			dashIfEmpty(e.AgentStatus),
		)
	}
	return tw.Flush()
}

func formatPaneID(paneID string, focused bool) string {
	if focused {
		return paneID + "*"
	}
	return paneID
}

func dashIfEmpty(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// escapeForTerminal escapes control and non-graphic runes for safe single-line
// display; --json output intentionally preserves the raw values.
func escapeForTerminal(s string) string {
	return escapeRunes(s, false)
}

// escapeMultilineForTerminal is escapeForTerminal for multi-line text bodies
// rendered to a terminal: it preserves LF and TAB (the body's line structure)
// while escaping every other control or non-graphic rune. Role instructions
// and workflow bodies use it.
func escapeMultilineForTerminal(s string) string {
	return escapeRunes(s, true)
}

// escapeRunes copies graphic runes and rewrites everything else as its Go
// escape form (\xNN for invalid UTF-8 bytes); preserveLineWhitespace keeps raw
// newlines and tabs instead of escaping them.
func escapeRunes(s string, preserveLineWhitespace bool) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case preserveLineWhitespace && (r == '\n' || r == '\t'):
			b.WriteRune(r)
		case r == utf8.RuneError && size == 1:
			b.WriteString(fmt.Sprintf("\\x%02x", s[i]))
		case unicode.IsGraphic(r):
			b.WriteRune(r)
		default:
			q := strconv.QuoteRuneToGraphic(r)
			b.WriteString(q[1 : len(q)-1])
		}
		i += size
	}
	return b.String()
}
