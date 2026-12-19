package paddock

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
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
	if ctx.Err() != nil || os.Getenv("GIT_DIR") != "" || !isNotGitRepositoryError(err) {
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

// resolveRepoKeyWith formats the canonical "<repo-key>" for the git common
// dir containing dir.
func resolveRepoKeyWith(ctx context.Context, dir string, runner cmdRunner) (string, error) {
	canonical, err := resolveCanonicalGitCommonDir(ctx, dir, runner)
	if err != nil {
		return "", err
	}
	return FormatRepoKey(repoKeyRawName(canonical), canonical), nil
}

// resolveCanonicalGitCommonDir runs `git rev-parse --git-common-dir` via
// runner and returns the symlink-resolved absolute common dir.
func resolveCanonicalGitCommonDir(ctx context.Context, dir string, runner cmdRunner) (string, error) {
	out, err := runner(ctx, "git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("resolve git common dir for %s: %w", dir, err)
	}
	commonDir := strings.TrimSuffix(string(out), "\n")
	canonical, err := filepath.EvalSymlinks(commonDir)
	if err != nil {
		return "", fmt.Errorf("resolve symlinks for git common dir %s: %w", commonDir, err)
	}
	return canonical, nil
}

// isNotGitRepositoryError reports whether err is git's upward-discovery
// failure ("not a git repository (or any ...)"). repoKeyGitCmd errors are
// matched against stderr alone so a directory path containing the phrase
// cannot false-positive the cwd fallback; other runners (e.g. test stubs)
// are matched on the unwrapped runner error, which never carries the
// resolveRepoKeyWith wrapper's dir argument.
func isNotGitRepositoryError(err error) bool {
	var gitErr *repoKeyGitError
	if errors.As(err, &gitErr) {
		return isGitDiscoveryStderr(gitErr.stderr)
	}
	if u := errors.Unwrap(err); u != nil {
		err = u
	}
	return strings.Contains(strings.ToLower(err.Error()), "not a git repository (or any")
}

// isGitDiscoveryStderr reports whether git's stderr is the upward-discovery
// failure. The phrase must begin a "fatal:" line: other diagnostics echo
// paths (e.g. "invalid gitfile format: <dir>/.git"), so a directory named
// like the diagnostic must not match when it appears inside such a path.
func isGitDiscoveryStderr(stderr string) bool {
	for _, line := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(line, "fatal: not a git repository (or any") {
			return true
		}
	}
	return false
}

// repoKeyGitError is the error repoKeyGitCmd returns when the git command
// fails. stderr is kept separate from the formatted message so the
// discovery diagnostic can be matched against git's own output only.
type repoKeyGitError struct {
	stderr string
	msg    string
	err    error
}

func (e *repoKeyGitError) Error() string { return e.msg }
func (e *repoKeyGitError) Unwrap() error { return e.err }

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
		trimmed := strings.TrimSpace(stderr.String())
		return nil, &repoKeyGitError{
			stderr: trimmed,
			msg:    fmt.Sprintf("%s %s: %v: %s", name, strings.Join(args, " "), err, trimmed),
			err:    err,
		}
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
