package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"paddock/internal/paddock"
)

type workflowListOptions struct {
	workflowsDir string
	asJSON       bool
}

type workflowGetOptions struct {
	name         string
	slot         string
	workflowsDir string
	asJSON       bool
}

type workflowValidateOptions struct {
	name         string
	workflowsDir string
	rolesDir     string
	asJSON       bool
}

func runWorkflow(prog string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printWorkflowUsage(prog, stdout)
		return 0
	}
	switch args[0] {
	case "list":
		return runWorkflowList(prog, args[1:], stdout, stderr)
	case "get":
		return runWorkflowGet(prog, args[1:], stdout, stderr)
	case "validate":
		return runWorkflowValidate(prog, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "%s workflow: unknown subcommand %q\n", prog, args[0])
		printWorkflowUsage(prog, stderr)
		return 2
	}
}

func printWorkflowUsage(prog string, w io.Writer) {
	fmt.Fprintf(w, "Usage:\n  %s workflow list [--json] [--workflows-dir DIR]\n  %s workflow get <name> [--slot SLOT] [--json] [--workflows-dir DIR]\n  %s workflow validate [<name>] [--json] [--workflows-dir DIR] [--roles-dir DIR]\n", prog, prog, prog)
}

func resolveWorkflowSources(explicitDir string) []paddock.WorkflowSource {
	if explicitDir != "" {
		return []paddock.WorkflowSource{{Dir: explicitDir, Scope: "custom", Explicit: true}}
	}
	cwd, _ := os.Getwd()
	return paddock.DefaultWorkflowSources(cwd)
}

func runWorkflowList(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseWorkflowListFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	specs, err := paddock.LoadWorkflowSpecsFromSources(resolveWorkflowSources(opts.workflowsDir))
	if err != nil {
		fmt.Fprintf(stderr, "%s workflow list: %s\n", prog, escapeForTerminal(err.Error()))
		return 1
	}
	if err := writeWorkflowSpecs(stdout, specs, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s workflow list: %s\n", prog, escapeForTerminal(err.Error()))
		return 1
	}
	return 0
}

func parseWorkflowListFlags(prog string, args []string, stderr io.Writer) (workflowListOptions, error) {
	var opts workflowListOptions
	fs := flag.NewFlagSet(prog+" workflow list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	fs.StringVar(&opts.workflowsDir, "workflows-dir", "", "override workflow directory (skips project/global merge)")
	if err := fs.Parse(args); err != nil {
		return workflowListOptions{}, err
	}
	return opts, nil
}

func writeWorkflowSpecs(w io.Writer, specs []paddock.WorkflowSpec, asJSON bool) error {
	if asJSON {
		if specs == nil {
			specs = []paddock.WorkflowSpec{}
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(specs)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSCOPE\tDEFAULT_MODE\tDESCRIPTION\tPATH")
	for _, s := range specs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			escapeForTerminal(dashIfEmpty(s.Name)),
			escapeForTerminal(dashIfEmpty(s.Scope)),
			escapeForTerminal(dashIfEmpty(s.DefaultMode)),
			escapeForTerminal(dashIfEmpty(s.Description)),
			escapeForTerminal(s.Path))
	}
	return tw.Flush()
}

func runWorkflowGet(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseWorkflowGetFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	spec, err := paddock.GetWorkflowSpecFromSources(resolveWorkflowSources(opts.workflowsDir), opts.name)
	if err != nil {
		fmt.Fprintf(stderr, "%s workflow get: %s\n", prog, escapeForTerminal(err.Error()))
		return 1
	}
	if opts.slot == "" {
		if err := writeWorkflowSpec(stdout, spec, opts.asJSON); err != nil {
			fmt.Fprintf(stderr, "%s workflow get: %s\n", prog, escapeForTerminal(err.Error()))
			return 1
		}
		return 0
	}
	role, content, err := paddock.WorkflowSlotContent(spec, opts.slot)
	if err != nil {
		fmt.Fprintf(stderr, "%s workflow get: %s\n", prog, escapeForTerminal(err.Error()))
		return 1
	}
	if err := writeWorkflowSlotView(stdout, spec, opts.slot, role, content, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s workflow get: %s\n", prog, escapeForTerminal(err.Error()))
		return 1
	}
	return 0
}

// parseInterleaved parses flags appearing before, between, or after
// positional arguments. The standard flag package stops at the first
// positional, so each round parses the remaining flags and then pops one
// positional until nothing is left. A "--" token ends flag parsing: every
// remaining argument is positional.
func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	rest := args
	for len(rest) > 0 {
		if err := fs.Parse(rest); err != nil {
			return nil, err
		}
		remaining := fs.Args()
		consumed := rest[:len(rest)-len(remaining)]
		rest = remaining
		if n := len(consumed); n > 0 && consumed[n-1] == "--" {
			pos = append(pos, rest...)
			break
		}
		if len(rest) == 0 {
			break
		}
		pos = append(pos, rest[0])
		rest = rest[1:]
	}
	return pos, nil
}

func parseWorkflowGetFlags(prog string, args []string, stderr io.Writer) (workflowGetOptions, error) {
	var opts workflowGetOptions
	fs := flag.NewFlagSet(prog+" workflow get", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	fs.StringVar(&opts.slot, "slot", "", "slot identifier; prints the bound role and shared + matching sections only")
	fs.StringVar(&opts.workflowsDir, "workflows-dir", "", "override workflow directory (skips project/global merge)")
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return workflowGetOptions{}, err
	}
	if len(pos) > 0 {
		opts.name = pos[0]
	}
	if opts.name == "" {
		fmt.Fprintf(stderr, "%s workflow get: workflow name is required\n", prog)
		return workflowGetOptions{}, flag.ErrHelp
	}
	return opts, nil
}

func writeWorkflowSpec(w io.Writer, spec paddock.WorkflowSpec, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(spec)
	}
	slots := "-"
	if len(spec.Slots) > 0 {
		names := make([]string, 0, len(spec.Slots))
		for slot := range spec.Slots {
			names = append(names, slot)
		}
		sort.Strings(names)
		pairs := make([]string, 0, len(names))
		for _, slot := range names {
			pairs = append(pairs, slot+"="+spec.Slots[slot])
		}
		slots = strings.Join(pairs, ", ")
	}
	gates := "-"
	if len(spec.Gates) > 0 {
		names := make([]string, 0, len(spec.Gates))
		for name := range spec.Gates {
			names = append(names, name)
		}
		sort.Strings(names)
		parts := make([]string, 0, len(names))
		for _, name := range names {
			parts = append(parts, name+"=["+strings.Join(spec.Gates[name], ", ")+"]")
		}
		gates = strings.Join(parts, ", ")
	}
	_, err := fmt.Fprintf(w, "name: %s\nscope: %s\ndefault_mode: %s\nversion: %s\ndescription: %s\npath: %s\nslots: %s\ngates: %s\n\n%s\n",
		escapeForTerminal(spec.Name),
		escapeForTerminal(dashIfEmpty(spec.Scope)),
		escapeForTerminal(dashIfEmpty(spec.DefaultMode)),
		escapeForTerminal(dashIfEmpty(spec.Version)),
		escapeForTerminal(dashIfEmpty(spec.Description)),
		escapeForTerminal(spec.Path),
		escapeForTerminal(slots),
		escapeForTerminal(gates),
		escapeMultilineForTerminal(strings.Trim(spec.Body, "\n")))
	return err
}

type workflowSlotResult struct {
	paddock.WorkflowSpec
	Slot string `json:"slot"`
	Role string `json:"role"`
}

func writeWorkflowSlotView(w io.Writer, spec paddock.WorkflowSpec, slot, role, content string, asJSON bool) error {
	if asJSON {
		spec.Body = content
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(workflowSlotResult{WorkflowSpec: spec, Slot: slot, Role: role})
	}
	_, err := fmt.Fprintf(w, "name: %s\nscope: %s\nslot: %s\nrole: %s\npath: %s\n\n%s\n",
		escapeForTerminal(spec.Name),
		escapeForTerminal(dashIfEmpty(spec.Scope)),
		escapeForTerminal(slot),
		escapeForTerminal(role),
		escapeForTerminal(spec.Path),
		escapeMultilineForTerminal(strings.Trim(content, "\n")))
	return err
}

func runWorkflowValidate(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseWorkflowValidateFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	sources := resolveWorkflowSources(opts.workflowsDir)
	specs, err := paddock.LoadWorkflowSpecsFromSources(sources)
	if err != nil {
		fmt.Fprintf(stderr, "%s workflow validate: %s\n", prog, escapeForTerminal(err.Error()))
		return 1
	}
	if opts.name != "" {
		spec, err := paddock.GetWorkflowSpecFromSources(sources, opts.name)
		if err != nil {
			fmt.Fprintf(stderr, "%s workflow validate: %s\n", prog, escapeForTerminal(err.Error()))
			return 1
		}
		specs = []paddock.WorkflowSpec{spec}
	}
	roles, err := paddock.LoadRoleSpecsFromSources(resolveRoleSources(opts.rolesDir))
	if err != nil {
		fmt.Fprintf(stderr, "%s workflow validate: %s\n", prog, escapeForTerminal(err.Error()))
		return 1
	}
	issues := paddock.ValidateWorkflows(specs, roles)
	if opts.asJSON {
		if issues == nil {
			issues = []paddock.WorkflowIssue{}
		}
		result := struct {
			Valid  bool                    `json:"valid"`
			Issues []paddock.WorkflowIssue `json:"issues"`
		}{Valid: len(issues) == 0, Issues: issues}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(result); err != nil {
			fmt.Fprintf(stderr, "%s workflow validate: %s\n", prog, escapeForTerminal(err.Error()))
			return 1
		}
	} else {
		writeWorkflowValidationText(stdout, specs, issues)
	}
	if len(issues) > 0 {
		return 1
	}
	return 0
}

func parseWorkflowValidateFlags(prog string, args []string, stderr io.Writer) (workflowValidateOptions, error) {
	var opts workflowValidateOptions
	fs := flag.NewFlagSet(prog+" workflow validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	fs.StringVar(&opts.workflowsDir, "workflows-dir", "", "override workflow directory (skips project/global merge)")
	fs.StringVar(&opts.rolesDir, "roles-dir", "", "override role directory for slot binding checks (skips project/global merge)")
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return workflowValidateOptions{}, err
	}
	if len(pos) > 0 {
		opts.name = pos[0]
	}
	return opts, nil
}

func writeWorkflowValidationText(w io.Writer, specs []paddock.WorkflowSpec, issues []paddock.WorkflowIssue) {
	byPath := make(map[string][]paddock.WorkflowIssue)
	for _, is := range issues {
		byPath[is.Path] = append(byPath[is.Path], is)
	}
	for _, spec := range specs {
		wis := byPath[spec.Path]
		if len(wis) == 0 {
			fmt.Fprintf(w, "ok: %s (%s)\n",
				escapeForTerminal(paddock.WorkflowDisplayName(spec)),
				escapeForTerminal(spec.Path))
			continue
		}
		for _, is := range wis {
			fmt.Fprintf(w, "%s (%s): %s\n",
				escapeForTerminal(is.Workflow),
				escapeForTerminal(is.Path),
				escapeForTerminal(is.Message))
		}
	}
}
