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
	default:
		fmt.Fprintf(stderr, "%s role: unknown subcommand %q\n", prog, args[0])
		printRoleUsage(prog, stderr)
		return 2
	}
}

func printRoleUsage(prog string, w io.Writer) {
	fmt.Fprintf(w, "Usage:\n  %s role list [--json] [--roles-dir DIR]\n  %s role get <role> [--json] [--instructions-only] [--roles-dir DIR]\n", prog, prog)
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
		fmt.Fprintf(stderr, "%s role list: %v\n", prog, err)
		return 1
	}
	if err := writeRoleSpecs(stdout, specs, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s role list: %v\n", prog, err)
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
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", s.Name, dashIfEmpty(s.Scope), dashIfEmpty(s.DefaultKind), dashIfEmpty(s.Description), s.Path)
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
		fmt.Fprintf(stderr, "%s role get: %v\n", prog, err)
		return 1
	}
	if err := writeRoleSpec(stdout, spec, opts); err != nil {
		fmt.Fprintf(stderr, "%s role get: %v\n", prog, err)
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
	_, err := fmt.Fprintf(w, "name: %s\nscope: %s\ndefault_kind: %s\ndescription: %s\npath: %s\n\n%s\n",
		spec.Name, dashIfEmpty(spec.Scope), dashIfEmpty(spec.DefaultKind), dashIfEmpty(spec.Description), spec.Path, spec.Instructions)
	return err
}
