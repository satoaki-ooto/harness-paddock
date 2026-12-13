package paddock

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// commitSHAHexRe matches the only accepted commit references besides the
// literal "HEAD": a lowercase hex SHA prefix of 4-64 characters (abbreviated
// or full SHA). Branch/tag names, ref expressions like HEAD~1 or HEAD^{tree},
// uppercase hex, and option-like inputs are rejected before any git call.
var commitSHAHexRe = regexp.MustCompile(`^[0-9a-f]{4,64}$`)

// NormalizeCommitSHA resolves rawSHA ("HEAD" or a lowercase hex SHA prefix)
// to the full lowercase commit SHA for the repository containing dir,
// matching the repo's object format: 40 hex chars for SHA-1, 64 for SHA-256.
// Input that is not "HEAD" or a hex prefix fails with ErrInvalidInput, as
// does a hex prefix longer than the repo's full SHA length.
//
// For hex prefixes the resolved object must begin with the input: git's ref
// lookup runs before object-name disambiguation, so a branch or tag named
// like an abbreviated SHA silently wins and resolves to a different commit.
// That shadowing is reported as a plain error naming the resolved SHA.
// Deliberate edge case: when two commits share the same abbreviated prefix
// and a same-named ref points at one of them, git's own ambiguity rules
// decide which object `rev-parse` returns; the HasPrefix check then either
// accepts it (the intended commit won) or rejects the shadowed resolution.
// We do not re-implement git's object-object disambiguation.
func NormalizeCommitSHA(ctx context.Context, dir, rawSHA string) (string, error) {
	hexInput := commitSHAHexRe.MatchString(rawSHA)
	if rawSHA != "HEAD" && !hexInput {
		return "", fmt.Errorf("commit SHA %q must be \"HEAD\" or a lowercase hex SHA prefix of 4-64 chars: %w", rawSHA, ErrInvalidInput)
	}
	formatOut, err := runCmd(ctx, "git", "-C", dir, "rev-parse", "--show-object-format")
	if err != nil {
		return "", fmt.Errorf("resolve git object format for %s: %w", dir, err)
	}
	objectFormat := strings.TrimSpace(string(formatOut))
	wantLen, err := commitSHAHexLen(objectFormat)
	if err != nil {
		return "", fmt.Errorf("resolve git object format for %s: %w", dir, err)
	}
	if hexInput && len(rawSHA) > wantLen {
		return "", fmt.Errorf("commit SHA %q is longer than the %s object format (%d hex chars): %w", rawSHA, objectFormat, wantLen, ErrInvalidInput)
	}
	out, err := runCmd(ctx, "git", "-C", dir, "rev-parse", "--verify", "--end-of-options", rawSHA+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve commit %q in %s: %w", rawSHA, dir, err)
	}
	sha := strings.TrimSpace(string(out))
	if len(sha) != wantLen || !isLowerHexSHA(sha) {
		return "", fmt.Errorf("git resolved %q to unexpected commit SHA %q (want %d lowercase hex chars)", rawSHA, sha, wantLen)
	}
	if hexInput && !strings.HasPrefix(sha, rawSHA) {
		return "", fmt.Errorf("abbreviated SHA %q is shadowed by a same-named ref (resolved to %s); pass the full SHA", rawSHA, sha)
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
