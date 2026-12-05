package cli

import (
	"flag"
	"fmt"
	"io"
	"os"

	"paddock/internal/paddock"
)

type skillTargetOptions struct {
	agent string
	dir   string
}

func runSkill(prog string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printSkillUsage(prog, stdout)
		return 0
	}
	switch args[0] {
	case "print":
		_, err := stdout.Write(paddock.EmbeddedSkill())
		if err != nil {
			fmt.Fprintf(stderr, "%s skill print: %v\n", prog, err)
			return 1
		}
		return 0
	case "install":
		return runSkillInstall(prog, args[1:], stdout, stderr)
	case "uninstall":
		return runSkillUninstall(prog, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "%s skill: unknown subcommand %q\n", prog, args[0])
		printSkillUsage(prog, stderr)
		return 2
	}
}

func printSkillUsage(prog string, w io.Writer) {
	fmt.Fprintf(w, "Usage:\n  %s skill print\n  %s skill install [--agent NAME[,NAME...]] [--dir DIR]\n  %s skill uninstall [--agent NAME[,NAME...]] [--dir DIR]\n", prog, prog, prog)
}

func runSkillInstall(prog string, args []string, stdout, stderr io.Writer) int {
	dirs, code := parseAndResolveSkillDirs(prog+" skill install", args, stderr)
	if code != 0 {
		return code
	}
	for _, dir := range dirs {
		target, err := paddock.InstallSkill(dir)
		if err != nil {
			fmt.Fprintf(stderr, "%s skill install: %v\n", prog, err)
			return 1
		}
		fmt.Fprintf(stdout, "installed %s\n", target)
	}
	return 0
}

func runSkillUninstall(prog string, args []string, stdout, stderr io.Writer) int {
	dirs, code := parseAndResolveSkillDirs(prog+" skill uninstall", args, stderr)
	if code != 0 {
		return code
	}
	for _, dir := range dirs {
		target, err := paddock.UninstallSkill(dir)
		if err != nil {
			fmt.Fprintf(stderr, "%s skill uninstall: %v\n", prog, err)
			return 1
		}
		fmt.Fprintf(stdout, "removed %s\n", target)
	}
	return 0
}

func parseAndResolveSkillDirs(name string, args []string, stderr io.Writer) ([]string, int) {
	var opts skillTargetOptions
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.agent, "agent", "", "target agent(s): agents, claude, agy, devin, droid, pi, pig, octet (comma-separated)")
	fs.StringVar(&opts.dir, "dir", "", "explicit target skill directory")
	if err := fs.Parse(args); err != nil {
		return nil, 2
	}
	home, _ := os.UserHomeDir()
	dirs, err := paddock.ResolveSkillDirs(home, opts.agent, opts.dir)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return nil, 1
	}
	return dirs, 0
}
