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
	"testing"
)

// gitFixtureEnv returns a hermetic environment for fixture git commands:
// global and system config are disabled and ambient GIT_DIR /
// GIT_WORK_TREE / GIT_COMMON_DIR pointers are removed so tests never touch
// the developer's repository, user config, or injected config pairs.
func gitFixtureEnv() []string {
	skip := map[string]bool{
		"GIT_CONFIG_GLOBAL":   true,
		"GIT_CONFIG_NOSYSTEM": true,
		"GIT_CONFIG_COUNT":    true,
		"GIT_DIR":             true,
		"GIT_WORK_TREE":       true,
		"GIT_COMMON_DIR":      true,
	}
	env := make([]string, 0, len(os.Environ())+2)
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if skip[key] || strings.HasPrefix(key, "GIT_CONFIG_KEY_") || strings.HasPrefix(key, "GIT_CONFIG_VALUE_") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = gitFixtureEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %s (dir %s): %v\nstderr: %s", strings.Join(args, " "), dir, err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String())
}

// initGitRepoAt creates a git repository at dir with the given object format
// ("sha1" or "sha256"), repo-local identity config, and one initial commit.
func initGitRepoAt(t *testing.T, dir, objectFormat string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "init", "--object-format="+objectFormat)
	gitRun(t, dir, "config", "user.name", "Paddock Test")
	gitRun(t, dir, "config", "user.email", "paddock-test@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "README.md")
	gitRun(t, dir, "commit", "-m", "initial commit")
}

// initBareRepoAt creates a bare git repository at dir.
func initBareRepoAt(t *testing.T, dir, objectFormat string) {
	t.Helper()
	gitRun(t, t.TempDir(), "init", "--bare", "--object-format="+objectFormat, dir)
}

// initTestGitRepo creates a hermetic git repository with one initial commit
// inside t.TempDir() and returns its path. objectFormat is "sha1" or
// "sha256" (empty defaults to "sha1").
func initTestGitRepo(t *testing.T, objectFormat string) string {
	t.Helper()
	if objectFormat == "" {
		objectFormat = "sha1"
	}
	repo := filepath.Join(t.TempDir(), "repo")
	initGitRepoAt(t, repo, objectFormat)
	return repo
}

// wantCanonicalRepoKey computes the expected "<name>-<sha256[:12]>" key for a
// canonical (symlink-resolved) git common dir, mirroring the spec without
// reusing the implementation under test.
func wantCanonicalRepoKey(t *testing.T, name, commonDir string) string {
	t.Helper()
	canonical, err := filepath.EvalSymlinks(commonDir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", commonDir, err)
	}
	sum := sha256.Sum256([]byte(canonical))
	return fmt.Sprintf("%s-%s", name, hex.EncodeToString(sum[:])[:12])
}

func TestResolveRepoKeyNormalRepo(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()

	key, err := ResolveRepoKey(ctx, repo)
	if err != nil {
		t.Fatalf("ResolveRepoKey failed: %v", err)
	}
	want := wantCanonicalRepoKey(t, "repo", filepath.Join(repo, ".git"))
	if key != want {
		t.Fatalf("ResolveRepoKey = %q, want %q", key, want)
	}

	// Resolving from a nested subdirectory yields the same key.
	sub := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	keySub, err := ResolveRepoKey(ctx, sub)
	if err != nil {
		t.Fatalf("ResolveRepoKey from subdir failed: %v", err)
	}
	if keySub != key {
		t.Fatalf("subdir key %q != repo key %q", keySub, key)
	}
}

func TestResolveRepoKeyLinkedWorktree(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	wt := filepath.Join(t.TempDir(), "linked-wt")
	gitRun(t, repo, "worktree", "add", "--detach", wt)

	ctx := context.Background()
	keyRepo, err := ResolveRepoKey(ctx, repo)
	if err != nil {
		t.Fatalf("ResolveRepoKey(repo) failed: %v", err)
	}
	keyWt, err := ResolveRepoKey(ctx, wt)
	if err != nil {
		t.Fatalf("ResolveRepoKey(worktree) failed: %v", err)
	}
	if keyRepo != keyWt {
		t.Fatalf("linked worktree key %q != main repo key %q", keyWt, keyRepo)
	}
}

func TestResolveRepoKeyBareRepo(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "My.Repo.git")
	initBareRepoAt(t, bare, "sha1")

	key, err := ResolveRepoKey(context.Background(), bare)
	if err != nil {
		t.Fatalf("ResolveRepoKey failed: %v", err)
	}
	want := wantCanonicalRepoKey(t, "my.repo", bare)
	if key != want {
		t.Fatalf("ResolveRepoKey = %q, want %q (trailing .git stripped before sanitize)", key, want)
	}
}

func TestResolveRepoKeySanitizedNames(t *testing.T) {
	cases := []struct {
		dirName  string
		wantName string
	}{
		{"My Repo日本", "my-repo--"},
		{".hidden", "hidden"},
		{"...", "repo"},
		{"MiXeD!Name#", "mixed-name-"},
		{"under_score-dash.dot", "under_score-dash.dot"},
		{strings.Repeat("a", 100), strings.Repeat("a", 64)},
	}
	for _, tc := range cases {
		t.Run(tc.dirName, func(t *testing.T) {
			repo := filepath.Join(t.TempDir(), tc.dirName)
			initGitRepoAt(t, repo, "sha1")
			key, err := ResolveRepoKey(context.Background(), repo)
			if err != nil {
				t.Fatalf("ResolveRepoKey failed: %v", err)
			}
			want := wantCanonicalRepoKey(t, tc.wantName, filepath.Join(repo, ".git"))
			if key != want {
				t.Fatalf("ResolveRepoKey = %q, want %q", key, want)
			}
		})
	}
}

func TestResolveRepoKeySymlinkedPath(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	link := filepath.Join(t.TempDir(), "repo-link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	keyRepo, err := ResolveRepoKey(ctx, repo)
	if err != nil {
		t.Fatalf("ResolveRepoKey(repo) failed: %v", err)
	}
	keyLink, err := ResolveRepoKey(ctx, link)
	if err != nil {
		t.Fatalf("ResolveRepoKey(symlink) failed: %v", err)
	}
	if keyRepo != keyLink {
		t.Fatalf("symlinked path key %q != real path key %q", keyLink, keyRepo)
	}
}

func TestResolveRepoKeyNonGit(t *testing.T) {
	for _, dir := range []string{t.TempDir(), filepath.Join(t.TempDir(), "missing")} {
		if _, err := ResolveRepoKey(context.Background(), dir); err == nil {
			t.Fatalf("ResolveRepoKey(%s) succeeded outside a git repository", dir)
		}
	}
}

func TestFormatRepoKey(t *testing.T) {
	canonical := "/canonical/git-common-dir"
	sum := sha256.Sum256([]byte(canonical))
	suffix := hex.EncodeToString(sum[:])[:12]
	cases := []struct {
		rawName  string
		wantName string
	}{
		{"My Repo日本", "my-repo--"},
		{"Simple", "simple"},
		{".hidden", "hidden"},
		{"..double..dots..", "double..dots.."},
		{"...", "repo"},
		{"", "repo"},
		{"MiXeD!Name#", "mixed-name-"},
		{"under_score-dash.dot", "under_score-dash.dot"},
		{strings.Repeat("a", 100), strings.Repeat("a", 64)},
		{"trailing.dot.", "trailing.dot."},
	}
	for _, tc := range cases {
		want := tc.wantName + "-" + suffix
		if got := FormatRepoKey(tc.rawName, canonical); got != want {
			t.Errorf("FormatRepoKey(%q, %q) = %q, want %q", tc.rawName, canonical, got, want)
		}
	}
}
