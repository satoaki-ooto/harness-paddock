package paddock

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// cmdRunner is the exec seam shared by ResolveRepoKey and
// ResolveRepoKeyOrCWD; it matches the signature of runCmd in spawn.go.
type cmdRunner func(ctx context.Context, name string, args ...string) ([]byte, error)

// ResolveRepoKey resolves the canonical "<repo-key>" for the git repository
// containing dir. It works identically for normal repositories, linked
// `git worktree` checkouts, and bare repositories because it keys on the
// symlink-resolved absolute git common dir.
func ResolveRepoKey(ctx context.Context, dir string) (string, error) {
	return resolveRepoKeyWith(ctx, dir, runCmd)
}

// ResolveRepoKeyOrCWD resolves the canonical "<repo-key>" like
// ResolveRepoKey, but falls back to a key derived from the symlink-resolved
// absolute working directory when dir is simply not inside a git repository.
// The fallback applies only to git's "not a git repository (or any of the
// parent directories)" discovery failure with a live context and no
// GIT_DIR override; every other error (corrupt .git, dangling .git gitfile,
// invalid GIT_DIR, dubious ownership, missing git binary, cancelled ctx,
// symlink resolution failure) is returned as-is so a misconfigured git
// environment never silently degrades to a cwd-derived key.
func ResolveRepoKeyOrCWD(ctx context.Context, dir string) (string, error) {
	if dir == "" {
		dir = "."
	}
	key, err := resolveRepoKeyWith(ctx, dir, repoKeyGitCmd)
	if err == nil {
		return key, nil
	}
	if ctx.Err() != nil || os.Getenv("GIT_DIR") != "" ||
		!strings.Contains(strings.ToLower(err.Error()), "not a git repository (or any") {
		return "", err
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve absolute path for %s: %w", dir, err)
	}
	canonical, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return "", fmt.Errorf("resolve symlinks for %s: %w", absDir, err)
	}
	return FormatRepoKey(filepath.Base(canonical), canonical), nil
}

// resolveRepoKeyWith runs `git rev-parse --git-common-dir` via runner and
// formats the canonical "<repo-key>" for the result.
func resolveRepoKeyWith(ctx context.Context, dir string, runner cmdRunner) (string, error) {
	out, err := runner(ctx, "git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("resolve git common dir for %s: %w", dir, err)
	}
	commonDir := strings.TrimSpace(string(out))
	canonical, err := filepath.EvalSymlinks(commonDir)
	if err != nil {
		return "", fmt.Errorf("resolve symlinks for git common dir %s: %w", commonDir, err)
	}
	return FormatRepoKey(repoKeyRawName(canonical), canonical), nil
}

// repoKeyGitCmd is the git runner used by ResolveRepoKeyOrCWD. It forces the
// C locale so git's "not a git repository" diagnostic is never localized,
// which the cwd fallback detection depends on. Like runCmd, errors carry the
// command's stderr so callers can inspect git's message.
var repoKeyGitCmd cmdRunner = func(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANGUAGE=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// FormatRepoKey builds "<sanitized-name>-<sha256[:12]>" where the hash is
// computed from canonicalPath before rawName is sanitized. rawName is
// lowercased, every rune outside [a-z0-9._-] becomes '-', leading '.'
// characters are stripped (an empty result falls back to "repo"), and the
// name is truncated to at most 64 characters.
func FormatRepoKey(rawName, canonicalPath string) string {
	name := sanitizeRepoKeyName(rawName)
	sum := sha256.Sum256([]byte(canonicalPath))
	return name + "-" + hex.EncodeToString(sum[:])[:12]
}

// repoKeyRawName derives the pre-sanitization repository name from the
// canonical git common dir: the parent directory name for a standard
// "<repo>/.git" layout, or the bare directory name minus a trailing ".git".
func repoKeyRawName(canonicalCommonDir string) string {
	base := filepath.Base(canonicalCommonDir)
	if base == ".git" {
		return filepath.Base(filepath.Dir(canonicalCommonDir))
	}
	return strings.TrimSuffix(base, ".git")
}

func sanitizeRepoKeyName(rawName string) string {
	lowered := strings.ToLower(rawName)
	var b strings.Builder
	b.Grow(len(lowered))
	for _, r := range lowered {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9',
			r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	name := strings.TrimLeft(b.String(), ".")
	if name == "" {
		name = "repo"
	}
	if len(name) > 64 {
		name = name[:64]
	}
	return name
}
