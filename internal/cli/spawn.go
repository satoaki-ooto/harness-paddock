package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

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
	opts.req.CallerWorkspaceID = strings.TrimSpace(os.Getenv("HERDR_WORKSPACE_ID"))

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
	fs.StringVar(&opts.req.Branch, "branch", "", "git branch / worktree to open (cannot be combined with --target, --tab, --tab-label, or --direction)")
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
	var target, tab, tabLabel, direction string
	fs.StringVar(&target, "target", "pane", "placement target: pane (split current pane) or tab (create new tab)")
	fs.StringVar(&tab, "tab", "", "existing tab ID or exact label in current workspace to split")
	fs.StringVar(&tabLabel, "tab-label", "", "display label for new tab (requires --target tab)")
	fs.StringVar(&direction, "direction", "right", "split direction: right or down")
	fs.StringVar(&opts.rolesDir, "roles-dir", "", "override role directory")
	fs.StringVar(&opts.req.StateFile, "state-file", paddock.DefaultStatePath(), "path to state.json")
	if err := fs.Parse(args); err != nil {
		return spawnOptions{}, err
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "target":
			opts.req.Target = &target
		case "tab":
			opts.req.Tab = &tab
		case "tab-label":
			opts.req.TabLabel = &tabLabel
		case "direction":
			opts.req.Direction = &direction
		}
	})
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
	fmt.Fprintf(w, "spawned role=%s kind=%s launcher=%s workspace=%s tab=%s pane=%s agent=%s",
		res.Role, res.Kind, res.Launcher, dashIfEmpty(res.WorkspaceID), dashIfEmpty(res.TabID), dashIfEmpty(res.PaneID), dashIfEmpty(res.AgentName))
	if res.TabLabel != "" {
		fmt.Fprintf(w, " tab_label=%s", escapeForTerminal(res.TabLabel))
	}
	fmt.Fprintln(w)
	return nil
}
