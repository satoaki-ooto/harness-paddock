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

type spawnOptions struct {
	req      paddock.SpawnRequest
	rolesDir string
	asJSON   bool
}

func runSpawn(prog string, args []string, stdout, stderr io.Writer) int {
	opts, err := parseSpawnFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	opts.req.RoleSources = resolveRoleSources(opts.rolesDir)
	opts.req.CWD, _ = os.Getwd()

	res, err := paddock.Spawn(context.Background(), opts.req)
	if err != nil {
		fmt.Fprintf(stderr, "%s spawn: %v\n", prog, err)
		return 1
	}
	if err := writeSpawnResult(stdout, res, opts.asJSON); err != nil {
		fmt.Fprintf(stderr, "%s spawn: %v\n", prog, err)
		return 1
	}
	return 0
}

func parseSpawnFlags(prog string, args []string, stderr io.Writer) (spawnOptions, error) {
	var opts spawnOptions
	fs := flag.NewFlagSet(prog+" spawn", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.req.Role, "role", "", "role name (required)")
	fs.StringVar(&opts.req.Branch, "branch", "", "git branch / worktree to open (omit to split current pane)")
	fs.BoolVar(&opts.req.Create, "create", false, "create a new branch via wt switch --create")
	fs.StringVar(&opts.req.Kind, "kind", "", "agent kind when role has no default_kind (cannot override a pinned default_kind; supported: claude, agy, devin, droid, pi, pig, octet)")
	fs.StringVar(&opts.req.Model, "model", "", "model override")
	fs.StringVar(&opts.req.Effort, "effort", "", "effort/thinking/reasoning level override")
	fs.StringVar(&opts.req.Name, "name", "", "explicit Herdr agent name")
	fs.StringVar(&opts.req.Purpose, "purpose", "", "short purpose recorded in state.json")
	fs.StringVar(&opts.req.Task, "task", "", "initial task prompt (prepends role instructions)")
	fs.BoolVar(&opts.req.Wait, "wait", false, "wait for initial task completion")
	fs.BoolVar(&opts.req.DryRun, "dry-run", false, "print planned commands without executing")
	fs.BoolVar(&opts.asJSON, "json", false, "output JSON")
	fs.StringVar(&opts.rolesDir, "roles-dir", "", "override role directory")
	fs.StringVar(&opts.req.StateFile, "state-file", paddock.DefaultStatePath(), "path to state.json")
	if err := fs.Parse(args); err != nil {
		return spawnOptions{}, err
	}
	if opts.req.Role == "" {
		fmt.Fprintf(stderr, "%s spawn: --role is required\n", prog)
		return spawnOptions{}, flag.ErrHelp
	}
	opts.req.ExtraArgs = fs.Args()
	return opts, nil
}

func writeSpawnResult(w io.Writer, res paddock.SpawnResult, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	if res.DryRun {
		fmt.Fprintf(w, "dry-run: role=%s kind=%s launcher=%s\n", res.Role, res.Kind, res.Launcher)
		for _, c := range res.PlannedCommands {
			fmt.Fprintf(w, "  $ %s\n", escapeForTerminal(paddock.ShellJoin(c)))
		}
		return nil
	}
	fmt.Fprintf(w, "spawned role=%s kind=%s launcher=%s workspace=%s pane=%s agent=%s\n",
		res.Role, res.Kind, res.Launcher, dashIfEmpty(res.WorkspaceID), dashIfEmpty(res.PaneID), dashIfEmpty(res.AgentName))
	return nil
}
