package cli

import (
	"flag"
	"fmt"
	"io"

	"paddock/internal/paddock"
)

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
	fmt.Fprintf(w, "Usage:\n  %s skill print\n  %s skill install [--dir DIR]\n  %s skill uninstall [--dir DIR]\n", prog, prog, prog)
}

func runSkillInstall(prog string, args []string, stdout, stderr io.Writer) int {
	dir, err := parseSkillDirFlag(prog+" skill install", args, stderr)
	if err != nil {
		return 2
	}
	target, err := paddock.InstallSkill(dir)
	if err != nil {
		fmt.Fprintf(stderr, "%s skill install: %v\n", prog, err)
		return 1
	}
	fmt.Fprintf(stdout, "installed %s\n", target)
	return 0
}

func runSkillUninstall(prog string, args []string, stdout, stderr io.Writer) int {
	dir, err := parseSkillDirFlag(prog+" skill uninstall", args, stderr)
	if err != nil {
		return 2
	}
	target, err := paddock.UninstallSkill(dir)
	if err != nil {
		fmt.Fprintf(stderr, "%s skill uninstall: %v\n", prog, err)
		return 1
	}
	fmt.Fprintf(stdout, "removed %s\n", target)
	return 0
}

func parseSkillDirFlag(name string, args []string, stderr io.Writer) (string, error) {
	var dir string
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&dir, "dir", paddock.DefaultSkillDir(), "target skill directory")
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	return dir, nil
}
