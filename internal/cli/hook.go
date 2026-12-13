package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"paddock/internal/paddock"
)

// runHook dispatches `pdk hook <install|uninstall|status|run>`. stdin carries
// git's pre-push ref lines for `run`; os.Stdin is passed by Run.
func runHook(prog string, args []string, stdout, stderr io.Writer, stdin io.Reader) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printHookUsage(prog, stdout)
		return 0
	}
	switch args[0] {
	case "install":
		return runHookInstall(prog, args[1:], stdout, stderr)
	case "uninstall":
		return runHookUninstall(prog, args[1:], stdout, stderr)
	case "status":
		return runHookStatus(prog, args[1:], stdout, stderr)
	case "run":
		return runHookRun(prog, args[1:], stdout, stderr, stdin)
	default:
		fmt.Fprintf(stderr, "%s hook: unknown subcommand %q\n", prog, args[0])
		printHookUsage(prog, stderr)
		return 2
	}
}

func printHookUsage(prog string, w io.Writer) {
	fmt.Fprintf(w, "Usage:\n  %s hook install <hook-name>\n  %s hook uninstall <hook-name>\n  %s hook status <hook-name> [--json]\n  %s hook run <hook-name> [--state-file PATH] [--ledger-dir DIR] [--workflows-dir DIR] [-- <remote-name> [<remote-url>]]\n\nSupported hook names: %s\n", prog, prog, prog, prog, paddock.HookPrePush)
}

// parseHookLifecycleArgs parses the shared single <hook-name> positional for
// install/uninstall/status. fs carries any subcommand flags (e.g. --json on
// status) and may declare none.
func parseHookLifecycleArgs(prog, action string, fs *flag.FlagSet, args []string, stderr io.Writer) (string, error) {
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return "", err
	}
	if len(pos) == 0 {
		fmt.Fprintf(stderr, "%s hook %s: hook name is required (supported: %s)\n", prog, action, paddock.HookPrePush)
		return "", flag.ErrHelp
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "%s hook %s: unexpected argument %q\n", prog, action, pos[1])
		return "", flag.ErrHelp
	}
	return pos[0], nil
}

func hookLifecycleCWD() string {
	cwd, _ := os.Getwd()
	return cwd
}

// hookErrorExit maps a paddock hook error to the CLI contract: usage and
// validation failures (ErrInvalidInput) exit 2, everything else 1.
func hookErrorExit(prog, action string, err error, stderr io.Writer) int {
	fmt.Fprintf(stderr, "%s hook %s: %v\n", prog, action, err)
	if errors.Is(err, paddock.ErrInvalidInput) {
		return 2
	}
	return 1
}

func runHookInstall(prog string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(prog+" hook install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	hookName, err := parseHookLifecycleArgs(prog, "install", fs, args, stderr)
	if err != nil {
		return 2
	}
	cwd := hookLifecycleCWD()
	ctx := context.Background()
	if err := paddock.InstallHook(ctx, cwd, hookName); err != nil {
		return hookErrorExit(prog, "install", err, stderr)
	}
	if st, serr := paddock.GetHookStatus(ctx, cwd, hookName); serr == nil {
		fmt.Fprintf(stdout, "installed %s hook: %s\n", st.Hook, escapeForTerminal(st.Path))
	} else {
		fmt.Fprintf(stdout, "installed %s hook\n", hookName)
	}
	return 0
}

func runHookUninstall(prog string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(prog+" hook uninstall", flag.ContinueOnError)
	fs.SetOutput(stderr)
	hookName, err := parseHookLifecycleArgs(prog, "uninstall", fs, args, stderr)
	if err != nil {
		return 2
	}
	cwd := hookLifecycleCWD()
	ctx := context.Background()
	if err := paddock.UninstallHook(ctx, cwd, hookName); err != nil {
		return hookErrorExit(prog, "uninstall", err, stderr)
	}
	if st, serr := paddock.GetHookStatus(ctx, cwd, hookName); serr == nil {
		fmt.Fprintf(stdout, "uninstalled %s hook: %s\n", st.Hook, escapeForTerminal(st.Path))
	} else {
		fmt.Fprintf(stdout, "uninstalled %s hook\n", hookName)
	}
	return 0
}

func runHookStatus(prog string, args []string, stdout, stderr io.Writer) int {
	var asJSON bool
	fs := flag.NewFlagSet(prog+" hook status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	hookName, err := parseHookLifecycleArgs(prog, "status", fs, args, stderr)
	if err != nil {
		return 2
	}
	st, err := paddock.GetHookStatus(context.Background(), hookLifecycleCWD(), hookName)
	if err != nil {
		return hookErrorExit(prog, "status", err, stderr)
	}
	if err := writeHookStatus(stdout, st, asJSON); err != nil {
		fmt.Fprintf(stderr, "%s hook status: %v\n", prog, err)
		return 1
	}
	return 0
}

func writeHookStatus(w io.Writer, st paddock.HookStatus, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(st)
	}
	fmt.Fprintf(w, "hook=%s\npath=%s\nstatus=%s\nmanaged=%t\nexecutable=%t\n",
		st.Hook, escapeForTerminal(st.Path), st.Status, st.Managed, st.Executable)
	return nil
}

type hookRunOptions struct {
	stateFile    string
	ledgerDir    string
	workflowsDir string
}

func runHookRun(prog string, args []string, stdout, stderr io.Writer, stdin io.Reader) int {
	opts, err := parseHookRunFlags(prog, args, stderr)
	if err != nil {
		return 2
	}
	res, err := paddock.RunPrePushHook(context.Background(), paddock.HookRunOptions{
		Context: paddock.HookRunContextOptions{
			HerdrEnv:  os.Getenv("HERDR_ENV"),
			PaneID:    os.Getenv("HERDR_PANE_ID"),
			EnvRunID:  os.Getenv("PADDOCK_RUN_ID"),
			StatePath: opts.stateFile,
		},
		LedgerDir:    opts.ledgerDir,
		WorkflowsDir: opts.workflowsDir,
		CWD:          hookLifecycleCWD(),
		Stdin:        stdin,
	})
	if err != nil {
		return hookErrorExit(prog, "run", err, stderr)
	}
	if len(res.Failed) > 0 {
		for _, f := range res.Failed {
			writeHookRunRefFailure(stderr, prog, res.RunID, f)
		}
		return 3
	}
	return 0
}

func parseHookRunFlags(prog string, args []string, stderr io.Writer) (hookRunOptions, error) {
	var opts hookRunOptions
	fs := flag.NewFlagSet(prog+" hook run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.stateFile, "state-file", paddock.DefaultStatePath(), "path to state.json")
	fs.StringVar(&opts.ledgerDir, "ledger-dir", "", "override ledger root directory")
	fs.StringVar(&opts.workflowsDir, "workflows-dir", "", "override workflow directory (skips project/global merge)")
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return hookRunOptions{}, err
	}
	if len(pos) == 0 {
		fmt.Fprintf(stderr, "%s hook run: hook name is required (supported: %s)\n", prog, paddock.HookPrePush)
		return hookRunOptions{}, flag.ErrHelp
	}
	if pos[0] != paddock.HookPrePush {
		fmt.Fprintf(stderr, "%s hook run: unsupported hook name %q (supported: %s)\n", prog, pos[0], paddock.HookPrePush)
		return hookRunOptions{}, flag.ErrHelp
	}
	// Git invokes the hook as `pre-push <remote-name> <remote-url>`; at most
	// those two trailing positionals are accepted after the hook name.
	if len(pos) > 3 {
		fmt.Fprintf(stderr, "%s hook run: unexpected argument %q (expected at most <remote-name> and <remote-url> after %s)\n", prog, pos[3], paddock.HookPrePush)
		return hookRunOptions{}, flag.ErrHelp
	}
	return opts, nil
}

// writeHookRunRefFailure prints one failing pushed ref's gate diagnostics to
// stderr so every rejected ref is visible before the push aborts.
func writeHookRunRefFailure(w io.Writer, prog, runID string, f paddock.HookRunRefFailure) {
	fmt.Fprintf(w, "%s hook run: gate check FAILED for %s @ %s (run %s)\n",
		prog, f.Ref.LocalRef, f.Ref.LocalSHA, runID)
	for _, fail := range f.Result.Failures {
		fmt.Fprintf(w, "%s hook run:   failure %s: required=%s reason=%s\n",
			prog, fail.Role, fail.Required, fail.Reason)
	}
}
