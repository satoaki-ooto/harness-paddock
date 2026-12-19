package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"paddock/internal/paddock"
)

type roleListOptions struct {
	rolesDir string
	asJSON   bool
}

type roleGetOptions struct {
	name             string
	rolesDir         string
	asJSON           bool
	instructionsOnly bool
}

type roleSetOptions struct {
	target    string
	role      string
	purpose   string
	rolesDir  string
	stateFile string
}

type roleUnsetOptions struct {
	target    string
	stateFile string
}

func runRole(prog string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printRoleUsage(prog, stdout)
		return 0
	}
	switch args[0] {
	case "list":
		return runRoleList(prog, args[1:], stdout, stderr)
	case "get":
		return runRoleGet(prog, args[1:], stdout, stderr)
	case "set":
		return runRoleSet(prog, args[1:], stdout, stderr)
	case "unset":
		return runRoleUnset(prog, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "%s role: unknown subcommand %q\n", prog, args[0])
		printRoleUsage(prog, stderr)
		return 2
	}
}

func printRoleUsage(prog string, w io.Writer) {
	fmt.Fprintf(w, "Usage:\n  %s role list [--json] [--roles-dir DIR]\n  %s role get <role> [--json] [--instructions-only] [--roles-dir DIR]\n  %s role set <pane-id|agent-name> <role> [--purpose TEXT] [--state-file PATH] [--roles-dir DIR]\n  %s role unset <pane-id|agent-name> [--state-file PATH]\n", prog, prog, prog, prog)
}

func resolveRoleSources(explicitDir string) []paddock.RoleSource {
	if explicitDir != "" {
		return []paddock.RoleSource{{Dir: explicitDir, Scope: "custom"}}
	}
	cwd, _ := os.Getwd()
	return paddock.DefaultRoleSources(cwd)
}

func runRoleList(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseRoleListFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	specs, err := paddock.LoadRoleSpecsFromSources(resolveRoleSources(opts.rolesDir))
	if err != nil {
		fmt.Fprintf(stderr, "%s role list: %s\n", prog, escapeForTerminal(err.Error()))
		return 1
	}
	if err := writeRoleSpecs(stdout, specs, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s role list: %s\n", prog, escapeForTerminal(err.Error()))
		return 1
	}
	return 0
}

func parseRoleListFlags(prog string, args []string, stderr io.Writer) (roleListOptions, error) {
	var opts roleListOptions
	fs := flag.NewFlagSet(prog+" role list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	fs.StringVar(&opts.rolesDir, "roles-dir", "", "override role directory (skips project/global merge)")
	if err := fs.Parse(args); err != nil {
		return roleListOptions{}, err
	}
	return opts, nil
}

func writeRoleSpecs(w io.Writer, specs []paddock.RoleSpec, asJSON bool) error {
	if asJSON {
		if specs == nil {
			specs = []paddock.RoleSpec{}
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(specs)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ROLE\tSCOPE\tDEFAULT_KIND\tDESCRIPTION\tPATH")
	for _, s := range specs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			escapeForTerminal(s.Name),
			escapeForTerminal(dashIfEmpty(s.Scope)),
			escapeForTerminal(dashIfEmpty(s.DefaultKind)),
			escapeForTerminal(dashIfEmpty(s.Description)),
			escapeForTerminal(s.Path))
	}
	return tw.Flush()
}

func runRoleGet(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseRoleGetFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	spec, err := paddock.GetRoleSpecFromSources(resolveRoleSources(opts.rolesDir), opts.name)
	if err != nil {
		fmt.Fprintf(stderr, "%s role get: %s\n", prog, escapeForTerminal(err.Error()))
		return 1
	}
	if err := writeRoleSpec(stdout, spec, opts); err != nil {
		fmt.Fprintf(stderr, "%s role get: %s\n", prog, escapeForTerminal(err.Error()))
		return 1
	}
	return 0
}

func parseRoleGetFlags(prog string, args []string, stderr io.Writer) (roleGetOptions, error) {
	var opts roleGetOptions
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		opts.name = args[0]
		args = args[1:]
	}
	fs := flag.NewFlagSet(prog+" role get", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	fs.BoolVar(&opts.instructionsOnly, "instructions-only", false, "print only the instructions body")
	fs.StringVar(&opts.rolesDir, "roles-dir", "", "override role directory (skips project/global merge)")
	if err := fs.Parse(args); err != nil {
		return roleGetOptions{}, err
	}
	if opts.name == "" {
		opts.name = fs.Arg(0)
	}
	if opts.name == "" {
		fmt.Fprintf(stderr, "%s role get: role name is required\n", prog)
		return roleGetOptions{}, flag.ErrHelp
	}
	return opts, nil
}

func writeRoleSpec(w io.Writer, spec paddock.RoleSpec, opts roleGetOptions) error {
	if opts.asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(spec)
	}
	if opts.instructionsOnly {
		_, err := fmt.Fprintln(w, spec.Instructions)
		return err
	}
	extraArgs := "-"
	if len(spec.ExtraArgs) > 0 {
		extraArgs = escapeForTerminal(paddock.ShellJoin(spec.ExtraArgs))
	}
	_, err := fmt.Fprintf(w, "name: %s\nscope: %s\ndefault_kind: %s\nmodel: %s\neffort: %s\nextra_args: %s\ndescription: %s\npath: %s\n\n%s\n",
		escapeForTerminal(spec.Name),
		escapeForTerminal(dashIfEmpty(spec.Scope)),
		escapeForTerminal(dashIfEmpty(spec.DefaultKind)),
		escapeForTerminal(dashIfEmpty(spec.Model)),
		escapeForTerminal(dashIfEmpty(spec.Effort)),
		extraArgs,
		escapeForTerminal(dashIfEmpty(spec.Description)),
		escapeForTerminal(spec.Path),
		escapeMultilineForTerminal(spec.Instructions))
	return err
}

func runRoleSet(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseRoleSetFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	if _, err := paddock.GetRoleSpecFromSources(resolveRoleSources(opts.rolesDir), opts.role); err != nil {
		fmt.Fprintf(stderr, "%s role set: %v\n", prog, err)
		return 1
	}
	st, err := paddock.LoadState(opts.stateFile)
	if err != nil {
		fmt.Fprintf(stderr, "%s role set: %v\n", prog, err)
		return 1
	}
	paddock.SetRole(&st, opts.target, paddock.RoleMeta{Role: opts.role, Purpose: opts.purpose})
	if err := paddock.SaveState(opts.stateFile, st); err != nil {
		fmt.Fprintf(stderr, "%s role set: %v\n", prog, err)
		return 1
	}
	fmt.Fprintf(stdout, "assigned %s -> %s (%s)\n", opts.target, escapeForTerminal(opts.role), opts.stateFile)
	return 0
}

func parseRoleSetFlags(prog string, args []string, stderr io.Writer) (roleSetOptions, error) {
	pos, flagArgs := popLeadingPositionals(args, 2)
	var opts roleSetOptions
	fs := flag.NewFlagSet(prog+" role set", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.purpose, "purpose", "", "short description of the task assigned to this target")
	fs.StringVar(&opts.rolesDir, "roles-dir", "", "override role directory (skips project/global merge)")
	fs.StringVar(&opts.stateFile, "state-file", paddock.DefaultStatePath(), "path to state.json")
	if err := fs.Parse(flagArgs); err != nil {
		return roleSetOptions{}, err
	}
	pos = append(pos, fs.Args()...)
	if len(pos) < 2 {
		fmt.Fprintf(stderr, "%s role set: <pane-id|agent-name> and <role> are required\n", prog)
		return roleSetOptions{}, flag.ErrHelp
	}
	opts.target, opts.role = pos[0], pos[1]
	return opts, nil
}

func runRoleUnset(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseRoleUnsetFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	st, err := paddock.LoadState(opts.stateFile)
	if err != nil {
		fmt.Fprintf(stderr, "%s role unset: %v\n", prog, err)
		return 1
	}
	if !paddock.UnsetRole(&st, opts.target) {
		fmt.Fprintf(stderr, "%s role unset: %q is not assigned\n", prog, opts.target)
		return 1
	}
	if err := paddock.SaveState(opts.stateFile, st); err != nil {
		fmt.Fprintf(stderr, "%s role unset: %v\n", prog, err)
		return 1
	}
	fmt.Fprintf(stdout, "unassigned %s (%s)\n", opts.target, opts.stateFile)
	return 0
}

func parseRoleUnsetFlags(prog string, args []string, stderr io.Writer) (roleUnsetOptions, error) {
	pos, flagArgs := popLeadingPositionals(args, 1)
	var opts roleUnsetOptions
	fs := flag.NewFlagSet(prog+" role unset", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.stateFile, "state-file", paddock.DefaultStatePath(), "path to state.json")
	if err := fs.Parse(flagArgs); err != nil {
		return roleUnsetOptions{}, err
	}
	pos = append(pos, fs.Args()...)
	if len(pos) < 1 {
		fmt.Fprintf(stderr, "%s role unset: <pane-id|agent-name> is required\n", prog)
		return roleUnsetOptions{}, flag.ErrHelp
	}
	opts.target = pos[0]
	return opts, nil
}

func popLeadingPositionals(args []string, max int) ([]string, []string) {
	var pos []string
	i := 0
	for i < len(args) && len(pos) < max && !strings.HasPrefix(args[i], "-") {
		pos = append(pos, args[i])
		i++
	}
	return pos, args[i:]
}
