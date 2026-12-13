package paddock

import (
	"context"
	"fmt"
	"strings"
)

// NormalizeCommitSHA resolves rawSHA (HEAD, an abbreviated SHA, or a full
// SHA) to the full lowercase commit SHA for the repository containing dir,
// matching the repo's object format: 40 hex chars for SHA-1, 64 for SHA-256.
// Option-like inputs are rejected before invoking git, and the resolved
// object must peel to a commit.
func NormalizeCommitSHA(ctx context.Context, dir, rawSHA string) (string, error) {
	if rawSHA == "" {
		return "", fmt.Errorf("commit SHA is empty")
	}
	if strings.HasPrefix(rawSHA, "-") {
		return "", fmt.Errorf("commit SHA %q looks like a command-line option", rawSHA)
	}
	formatOut, err := runCmd(ctx, "git", "-C", dir, "rev-parse", "--show-object-format")
	if err != nil {
		return "", fmt.Errorf("resolve git object format for %s: %w", dir, err)
	}
	wantLen, err := commitSHAHexLen(strings.TrimSpace(string(formatOut)))
	if err != nil {
		return "", fmt.Errorf("resolve git object format for %s: %w", dir, err)
	}
	out, err := runCmd(ctx, "git", "-C", dir, "rev-parse", "--verify", "--end-of-options", rawSHA+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve commit %q in %s: %w", rawSHA, dir, err)
	}
	sha := strings.TrimSpace(string(out))
	if len(sha) != wantLen || !isLowerHexSHA(sha) {
		return "", fmt.Errorf("git resolved %q to unexpected commit SHA %q (want %d lowercase hex chars)", rawSHA, sha, wantLen)
	}
	return sha, nil
}

func commitSHAHexLen(objectFormat string) (int, error) {
	switch objectFormat {
	case "sha1":
		return 40, nil
	case "sha256":
		return 64, nil
	default:
		return 0, fmt.Errorf("unsupported git object format %q", objectFormat)
	}
}

func isLowerHexSHA(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
