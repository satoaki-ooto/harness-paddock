package paddock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
)

// ResolveRepoKey resolves the canonical "<repo-key>" for the git repository
// containing dir. It works identically for normal repositories, linked
// `git worktree` checkouts, and bare repositories because it keys on the
// symlink-resolved absolute git common dir.
func ResolveRepoKey(ctx context.Context, dir string) (string, error) {
	out, err := runCmd(ctx, "git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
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
