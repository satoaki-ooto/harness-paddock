package paddock

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// approvalRepoHMACDomain separates the approval correlation digest from any
// other HMAC use of the same per-ledger-root secret.
const approvalRepoHMACDomain = "paddock-approval-repo-v1\x00"

// approvalRepoSecretRe validates the on-disk secret body: 64 lowercase hex
// characters (32 random bytes). Anything else is corrupt and fails closed.
var approvalRepoSecretRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ApprovalRepoCorrelationKey returns the opaque repository correlation key
// ("rc1-" + 32 lowercase hex) for the git repository containing dir, scoped
// to ledgerRoot. The canonical git common dir is resolved first, so calling
// this outside Git performs no filesystem I/O at all. The key is
// HMAC-SHA256(secret, domain + canonicalCommonDir) truncated to 16 bytes,
// where secret is a per-ledger-root random value stored at
// <ledgerRoot>/approvals/repo-correlation.key. Linked worktrees share one
// common dir and therefore one key; different ledger roots hold different
// secrets and therefore different keys. The result never contains the
// repository name, any path, or the name-bearing Phase 2a <repo-key>.
func ApprovalRepoCorrelationKey(ctx context.Context, ledgerRoot, dir string) (string, error) {
	if ledgerRoot == "" {
		return "", errors.New("ledger root is empty")
	}
	canonical, err := resolveCanonicalGitCommonDir(ctx, dir, runCmd)
	if err != nil {
		return "", err
	}
	secret, err := approvalRepoCorrelationSecret(ledgerRoot)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(approvalRepoHMACDomain))
	mac.Write([]byte(canonical))
	sum := mac.Sum(nil)
	return "rc1-" + hex.EncodeToString(sum[:16]), nil
}

// approvalRepoCorrelationSecret returns the decoded 32-byte HMAC secret for
// ledgerRoot, creating <ledgerRoot>/approvals/repo-correlation.key when
// absent. A corrupt or unreadable existing key is an error and is never
// regenerated, since regeneration would silently split correlation.
func approvalRepoCorrelationSecret(ledgerRoot string) ([]byte, error) {
	approvalsDir := filepath.Join(ledgerRoot, "approvals")
	if err := os.MkdirAll(approvalsDir, 0o700); err != nil {
		return nil, fmt.Errorf("create approvals directory: %w", err)
	}
	keyPath := filepath.Join(approvalsDir, "repo-correlation.key")
	secret, err := approvalRepoReadSecret(keyPath)
	if err == nil {
		return secret, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return approvalRepoCreateSecret(approvalsDir, keyPath)
}

// approvalRepoReadSecret reads and validates the secret file at keyPath.
func approvalRepoReadSecret(keyPath string) ([]byte, error) {
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, err
	}
	return approvalRepoParseSecret(data)
}

// approvalRepoParseSecret decodes a secret file body. The file holds 64
// lowercase hex characters plus a trailing newline; surrounding whitespace
// is tolerated but any other deviation is rejected.
func approvalRepoParseSecret(data []byte) ([]byte, error) {
	text := strings.TrimSpace(string(data))
	if !approvalRepoSecretRe.MatchString(text) {
		return nil, errors.New("approval repo correlation key is malformed")
	}
	secret, err := hex.DecodeString(text)
	if err != nil {
		return nil, fmt.Errorf("decode approval repo correlation key: %w", err)
	}
	return secret, nil
}

// approvalRepoCreateSecret publishes a fresh secret at keyPath using a
// same-directory temp file plus os.Link so concurrent first callers can
// never observe a partial key: link(2) fails with EEXIST for the loser,
// which then reads the winner's file. A pre-existing corrupt key still
// fails closed on the read-back.
func approvalRepoCreateSecret(approvalsDir, keyPath string) ([]byte, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, fmt.Errorf("generate approval repo correlation secret: %w", err)
	}

	tmp, err := os.CreateTemp(approvalsDir, ".key-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("create approval repo correlation key temp file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.WriteString(hex.EncodeToString(raw[:]) + "\n"); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return nil, fmt.Errorf("write approval repo correlation key temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return nil, fmt.Errorf("close approval repo correlation key temp file: %w", err)
	}

	linkErr := os.Link(tmpPath, keyPath)
	os.Remove(tmpPath)
	if linkErr != nil && !errors.Is(linkErr, fs.ErrExist) {
		return nil, fmt.Errorf("publish approval repo correlation key: %w", linkErr)
	}
	return approvalRepoReadSecret(keyPath)
}
