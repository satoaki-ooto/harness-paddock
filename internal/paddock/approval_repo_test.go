package paddock

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

var approvalRepoKeyFormatRe = regexp.MustCompile(`^rc1-[0-9a-f]{32}$`)

// approvalRepoTestKeyPath returns the per-ledger-root secret file path.
func approvalRepoTestKeyPath(ledgerRoot string) string {
	return filepath.Join(ledgerRoot, "approvals", "repo-correlation.key")
}

// approvalRepoTestKey is a shorthand for ApprovalRepoCorrelationKey that
// fails the test on error.
func approvalRepoTestKey(t *testing.T, ctx context.Context, ledgerRoot, dir string) string {
	t.Helper()
	key, err := ApprovalRepoCorrelationKey(ctx, ledgerRoot, dir)
	if err != nil {
		t.Fatalf("ApprovalRepoCorrelationKey(ledgerRoot=%s, dir=%s) failed: %v", ledgerRoot, dir, err)
	}
	return key
}

// approvalRepoTestPerm returns the permission bits of path.
func approvalRepoTestPerm(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return info.Mode().Perm()
}

// approvalRepoTestSanitizeGitEnv clears ambient Git environment variables
// for the duration of the test so ApprovalRepoCorrelationKey's git calls can
// never resolve a repository through GIT_DIR, GIT_WORK_TREE, GIT_COMMON_DIR,
// GIT_INDEX_FILE, or injected GIT_CONFIG_* pairs. Git config file discovery is
// pinned off instead of unset: GIT_CONFIG_GLOBAL points at os.DevNull and
// GIT_CONFIG_NOSYSTEM disables the system config, so ambient user/system
// gitconfig files cannot leak in either. t.Setenv registers the restore of
// each original value; os.Unsetenv removes the variable for the test body.
// Tests calling this must not use t.Parallel().
func approvalRepoTestSanitizeGitEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	keys := []string{
		"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
		"GIT_CONFIG_COUNT",
	}
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "GIT_CONFIG_KEY_") || strings.HasPrefix(key, "GIT_CONFIG_VALUE_") {
			keys = append(keys, key)
		}
	}
	for _, k := range keys {
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatalf("unset %s: %v", k, err)
		}
	}
}

func TestApprovalRepoCorrelationKeyLinkedWorktrees(t *testing.T) {
	approvalRepoTestSanitizeGitEnv(t)
	ctx := context.Background()
	repo := initTestGitRepo(t, "sha1")
	ledgerRoot := t.TempDir()

	keyRepo := approvalRepoTestKey(t, ctx, ledgerRoot, repo)
	if !approvalRepoKeyFormatRe.MatchString(keyRepo) {
		t.Fatalf("key %q does not match %s", keyRepo, approvalRepoKeyFormatRe)
	}

	wt := filepath.Join(t.TempDir(), "linked-wt")
	gitRun(t, repo, "worktree", "add", "--detach", wt)
	keyWt := approvalRepoTestKey(t, ctx, ledgerRoot, wt)
	if keyWt != keyRepo {
		t.Fatalf("linked worktree key %q != primary checkout key %q", keyWt, keyRepo)
	}
}

func TestApprovalRepoCorrelationKeyDistinct(t *testing.T) {
	approvalRepoTestSanitizeGitEnv(t)
	ctx := context.Background()
	repoA := initTestGitRepo(t, "sha1")
	repoB := filepath.Join(t.TempDir(), "other-repo")
	initGitRepoAt(t, repoB, "sha1")
	ledgerRoot := t.TempDir()

	keyA := approvalRepoTestKey(t, ctx, ledgerRoot, repoA)
	keyB := approvalRepoTestKey(t, ctx, ledgerRoot, repoB)
	if keyA == keyB {
		t.Fatalf("unrelated repositories produced the same key %q", keyA)
	}

	otherLedgerRoot := t.TempDir()
	keyAOtherRoot := approvalRepoTestKey(t, ctx, otherLedgerRoot, repoA)
	if keyAOtherRoot == keyA {
		t.Fatalf("different ledger root produced the same key %q", keyA)
	}
}

func TestApprovalRepoCorrelationKeyFormatAndOpacity(t *testing.T) {
	approvalRepoTestSanitizeGitEnv(t)
	ctx := context.Background()
	// A hex-looking directory name makes a leak into the 32-hex key body
	// detectable rather than structurally impossible.
	repo := filepath.Join(t.TempDir(), "c0ffee1234567890")
	initGitRepoAt(t, repo, "sha1")
	ledgerRoot := t.TempDir()

	key := approvalRepoTestKey(t, ctx, ledgerRoot, repo)
	if !approvalRepoKeyFormatRe.MatchString(key) {
		t.Fatalf("key %q does not match %s", key, approvalRepoKeyFormatRe)
	}

	canonical, err := resolveCanonicalGitCommonDir(ctx, repo, runCmd)
	if err != nil {
		t.Fatalf("resolveCanonicalGitCommonDir failed: %v", err)
	}
	for _, leak := range []string{"c0ffee1234567890", repo, canonical} {
		if strings.Contains(key, leak) {
			t.Fatalf("key %q leaks %q", key, leak)
		}
	}

	// The correlation key must not be or contain the name-bearing Phase 2a
	// <repo-key>.
	repoKey, err := ResolveRepoKey(ctx, repo)
	if err != nil {
		t.Fatalf("ResolveRepoKey failed: %v", err)
	}
	if key == repoKey || strings.Contains(key, repoKey) {
		t.Fatalf("correlation key %q exposes repo key %q", key, repoKey)
	}

	// Independently recompute the expected key from the on-disk secret and
	// the canonical common dir to lock the HMAC contract.
	secretData, err := os.ReadFile(approvalRepoTestKeyPath(ledgerRoot))
	if err != nil {
		t.Fatalf("read correlation secret: %v", err)
	}
	secret, err := hex.DecodeString(strings.TrimSpace(string(secretData)))
	if err != nil {
		t.Fatalf("decode correlation secret: %v", err)
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("paddock-approval-repo-v1\x00"))
	mac.Write([]byte(canonical))
	want := "rc1-" + hex.EncodeToString(mac.Sum(nil)[:16])
	if key != want {
		t.Fatalf("key %q != independently computed %q", key, want)
	}
}

func TestApprovalRepoCorrelationKeyNonGit(t *testing.T) {
	approvalRepoTestSanitizeGitEnv(t)
	ctx := context.Background()
	ledgerRoot := t.TempDir()
	dir := t.TempDir()
	ceilingGitDiscovery(t, dir)

	if _, err := ApprovalRepoCorrelationKey(ctx, ledgerRoot, dir); err == nil {
		t.Fatal("ApprovalRepoCorrelationKey succeeded outside a git repository")
	}

	// The canonical common dir must be resolved before any filesystem
	// side effect: a non-Git failure leaves no approvals/ dir or key file.
	if _, err := os.Stat(filepath.Join(ledgerRoot, "approvals")); !os.IsNotExist(err) {
		t.Fatalf("approvals dir exists or stat failed after non-Git call: %v", err)
	}
}

func TestApprovalRepoCorrelationKeyEmptyLedgerRoot(t *testing.T) {
	approvalRepoTestSanitizeGitEnv(t)
	ctx := context.Background()
	repo := initTestGitRepo(t, "sha1")
	if _, err := ApprovalRepoCorrelationKey(ctx, "", repo); err == nil {
		t.Fatal("ApprovalRepoCorrelationKey succeeded with an empty ledger root")
	}
}

func TestApprovalRepoCorrelationKeySecretFile(t *testing.T) {
	approvalRepoTestSanitizeGitEnv(t)
	ctx := context.Background()
	repo := initTestGitRepo(t, "sha1")
	ledgerRoot := t.TempDir()

	approvalRepoTestKey(t, ctx, ledgerRoot, repo)

	keyPath := approvalRepoTestKeyPath(ledgerRoot)
	if perm := approvalRepoTestPerm(t, keyPath); perm != 0o600 {
		t.Fatalf("correlation key mode = %o, want 600", perm)
	}
	if perm := approvalRepoTestPerm(t, filepath.Join(ledgerRoot, "approvals")); perm != 0o700 {
		t.Fatalf("approvals dir mode = %o, want 700", perm)
	}
	data, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read correlation key: %v", err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}\n$`).Match(data) {
		t.Fatalf("correlation key body %q is not 64 lowercase hex chars plus newline", data)
	}
}

func TestApprovalRepoCorrelationKeyReusesExistingSecret(t *testing.T) {
	approvalRepoTestSanitizeGitEnv(t)
	ctx := context.Background()
	repo := initTestGitRepo(t, "sha1")
	ledgerRoot := t.TempDir()
	approvalsDir := filepath.Join(ledgerRoot, "approvals")
	if err := os.MkdirAll(approvalsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	seed := strings.Repeat("0f", 32) + "\n"
	keyPath := approvalRepoTestKeyPath(ledgerRoot)
	if err := os.WriteFile(keyPath, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	key1 := approvalRepoTestKey(t, ctx, ledgerRoot, repo)
	key2 := approvalRepoTestKey(t, ctx, ledgerRoot, repo)
	if key1 != key2 {
		t.Fatalf("key changed across calls: %q vs %q", key1, key2)
	}
	data, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read correlation key: %v", err)
	}
	if string(data) != seed {
		t.Fatalf("existing secret was regenerated: got %q, want %q", data, seed)
	}
}

func TestApprovalRepoCorrelationKeyCorruptSecret(t *testing.T) {
	approvalRepoTestSanitizeGitEnv(t)
	ctx := context.Background()
	repo := initTestGitRepo(t, "sha1")

	cases := []struct {
		name  string
		write func(t *testing.T, keyPath string)
	}{
		{"garbage content", func(t *testing.T, keyPath string) {
			if err := os.WriteFile(keyPath, []byte("not-hex-at-all\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"empty file", func(t *testing.T, keyPath string) {
			if err := os.WriteFile(keyPath, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"uppercase hex", func(t *testing.T, keyPath string) {
			if err := os.WriteFile(keyPath, []byte(strings.Repeat("AB", 32)+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"short hex", func(t *testing.T, keyPath string) {
			if err := os.WriteFile(keyPath, []byte(strings.Repeat("ab", 16)+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ledgerRoot := t.TempDir()
			approvalsDir := filepath.Join(ledgerRoot, "approvals")
			if err := os.MkdirAll(approvalsDir, 0o700); err != nil {
				t.Fatal(err)
			}
			keyPath := approvalRepoTestKeyPath(ledgerRoot)
			tc.write(t, keyPath)

			before, err := os.ReadFile(keyPath)
			if err != nil {
				t.Fatalf("read seeded key: %v", err)
			}
			if _, err := ApprovalRepoCorrelationKey(ctx, ledgerRoot, repo); err == nil {
				t.Fatal("ApprovalRepoCorrelationKey succeeded with a corrupt secret")
			}

			// Fail closed: the corrupt key must never be regenerated.
			after, err := os.ReadFile(keyPath)
			if err != nil {
				t.Fatalf("read correlation key after failure: %v", err)
			}
			if string(after) != string(before) {
				t.Fatalf("corrupt key was regenerated: got %q, want %q", after, before)
			}
		})
	}
}

func TestApprovalRepoCorrelationKeySecretPathIsDir(t *testing.T) {
	approvalRepoTestSanitizeGitEnv(t)
	ctx := context.Background()
	repo := initTestGitRepo(t, "sha1")
	ledgerRoot := t.TempDir()
	keyPath := approvalRepoTestKeyPath(ledgerRoot)
	if err := os.MkdirAll(keyPath, 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := ApprovalRepoCorrelationKey(ctx, ledgerRoot, repo); err == nil {
		t.Fatal("ApprovalRepoCorrelationKey succeeded with the key path as a directory")
	}
	if info, err := os.Stat(keyPath); err != nil || !info.IsDir() {
		t.Fatalf("key path directory was replaced: %v", err)
	}
}

func TestApprovalRepoCorrelationKeyConcurrent(t *testing.T) {
	approvalRepoTestSanitizeGitEnv(t)
	ctx := context.Background()
	repo := initTestGitRepo(t, "sha1")
	ledgerRoot := t.TempDir()

	const n = 16
	keys := make([]string, n)
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			keys[i], errs[i] = ApprovalRepoCorrelationKey(ctx, ledgerRoot, repo)
		}(i)
	}
	close(start)
	wg.Wait()

	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("goroutine %d failed: %v", i, errs[i])
		}
		if keys[i] != keys[0] {
			t.Fatalf("goroutine %d key %q != %q", i, keys[i], keys[0])
		}
	}

	approvalsDir := filepath.Join(ledgerRoot, "approvals")
	entries, err := os.ReadDir(approvalsDir)
	if err != nil {
		t.Fatalf("read approvals dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "repo-correlation.key" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("approvals dir entries = %v, want exactly [repo-correlation.key]", names)
	}
	info, err := entries[0].Info()
	if err != nil {
		t.Fatalf("stat key file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("key file mode = %o, want 600", perm)
	}
	if perm := approvalRepoTestPerm(t, approvalsDir); perm != 0o700 {
		t.Fatalf("approvals dir mode = %o, want 700", perm)
	}
}

// TestApprovalRepoGitCommonDirTrailingSpace verifies the git common dir
// resolution keeps a trailing space in the path: only the newline git
// appends is trimmed, so a repository whose common dir ends in whitespace
// still resolves to the correct canonical directory.
func TestApprovalRepoGitCommonDirTrailingSpace(t *testing.T) {
	tmp := t.TempDir()
	plain := filepath.Join(tmp, "a.git")
	spaced := plain + " "
	for _, dir := range []string{plain, spaced} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	runner := func(context.Context, string, ...string) ([]byte, error) {
		return []byte(spaced + "\n"), nil
	}
	got, err := resolveCanonicalGitCommonDir(context.Background(), tmp, runner)
	if err != nil {
		t.Fatalf("resolveCanonicalGitCommonDir failed: %v", err)
	}
	want, err := filepath.EvalSymlinks(spaced)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", spaced, err)
	}
	if got != want {
		t.Fatalf("resolveCanonicalGitCommonDir = %q, want %q", got, want)
	}
}
