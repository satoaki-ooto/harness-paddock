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

// stubRepoKeyGitCmd replaces the repoKeyGitCmd seam for the duration of a
// test, mirroring stubRunCmd in seam_test.go.
func stubRepoKeyGitCmd(t *testing.T, fn cmdRunner) {
	t.Helper()
	orig := repoKeyGitCmd
	repoKeyGitCmd = fn
	t.Cleanup(func() { repoKeyGitCmd = orig })
}

// ceilingGitDiscovery confines git's upward repository discovery to each
// dir's parent so non-git fixtures can never resolve a key from an ancestor
// repository of the test environment.
func ceilingGitDiscovery(t *testing.T, dirs ...string) {
	t.Helper()
	parents := make([]string, 0, len(dirs))
	for _, d := range dirs {
		parents = append(parents, filepath.Dir(d))
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", strings.Join(parents, string(os.PathListSeparator)))
}

// wantCWDRepoKey computes the expected cwd-fallback "<name>-<sha256[:12]>"
// key for a directory, mirroring ResolveRepoKeyOrCWD without reusing it.
func wantCWDRepoKey(t *testing.T, dir string) string {
	t.Helper()
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatalf("Abs(%s): %v", dir, err)
	}
	canonical, err := filepath.EvalSymlinks(abs)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", abs, err)
	}
	return FormatRepoKey(filepath.Base(canonical), canonical)
}

func TestResolveRepoKeyOrCWDGitRepos(t *testing.T) {
	ctx := context.Background()

	t.Run("normal repo", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		key, err := ResolveRepoKeyOrCWD(ctx, repo)
		if err != nil {
			t.Fatalf("ResolveRepoKeyOrCWD failed: %v", err)
		}
		want, err := ResolveRepoKey(ctx, repo)
		if err != nil {
			t.Fatalf("ResolveRepoKey failed: %v", err)
		}
		if key != want {
			t.Fatalf("ResolveRepoKeyOrCWD = %q, want git key %q", key, want)
		}
	})

	t.Run("linked worktree", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		wt := filepath.Join(t.TempDir(), "linked-wt")
		gitRun(t, repo, "worktree", "add", "--detach", wt)
		keyRepo, err := ResolveRepoKeyOrCWD(ctx, repo)
		if err != nil {
			t.Fatalf("ResolveRepoKeyOrCWD(repo) failed: %v", err)
		}
		keyWt, err := ResolveRepoKeyOrCWD(ctx, wt)
		if err != nil {
			t.Fatalf("ResolveRepoKeyOrCWD(worktree) failed: %v", err)
		}
		if keyRepo != keyWt {
			t.Fatalf("worktree key %q != main repo key %q", keyWt, keyRepo)
		}
	})

	t.Run("bare repo", func(t *testing.T) {
		bare := filepath.Join(t.TempDir(), "My.Repo.git")
		initBareRepoAt(t, bare, "sha1")
		key, err := ResolveRepoKeyOrCWD(ctx, bare)
		if err != nil {
			t.Fatalf("ResolveRepoKeyOrCWD failed: %v", err)
		}
		want, err := ResolveRepoKey(ctx, bare)
		if err != nil {
			t.Fatalf("ResolveRepoKey failed: %v", err)
		}
		if key != want {
			t.Fatalf("ResolveRepoKeyOrCWD = %q, want git key %q", key, want)
		}
	})
}

func TestResolveRepoKeyOrCWDNonGit(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	ctx := context.Background()

	t.Run("plain directory", func(t *testing.T) {
		dir := t.TempDir()
		ceilingGitDiscovery(t, dir)
		key, err := ResolveRepoKeyOrCWD(ctx, dir)
		if err != nil {
			t.Fatalf("ResolveRepoKeyOrCWD failed: %v", err)
		}
		if want := wantCWDRepoKey(t, dir); key != want {
			t.Fatalf("ResolveRepoKeyOrCWD = %q, want cwd key %q", key, want)
		}
	})

	t.Run("empty dir defaults to cwd", func(t *testing.T) {
		dir := t.TempDir()
		ceilingGitDiscovery(t, dir)
		t.Chdir(dir)
		key, err := ResolveRepoKeyOrCWD(ctx, "")
		if err != nil {
			t.Fatalf("ResolveRepoKeyOrCWD failed: %v", err)
		}
		if want := wantCWDRepoKey(t, dir); key != want {
			t.Fatalf("ResolveRepoKeyOrCWD = %q, want cwd key %q", key, want)
		}
	})

	t.Run("symlinked directory resolves to target key", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "real-dir")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(t.TempDir(), "link-dir")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		ceilingGitDiscovery(t, target, link)
		keyTarget, err := ResolveRepoKeyOrCWD(ctx, target)
		if err != nil {
			t.Fatalf("ResolveRepoKeyOrCWD(target) failed: %v", err)
		}
		keyLink, err := ResolveRepoKeyOrCWD(ctx, link)
		if err != nil {
			t.Fatalf("ResolveRepoKeyOrCWD(link) failed: %v", err)
		}
		if keyLink != keyTarget {
			t.Fatalf("symlink key %q != target key %q", keyLink, keyTarget)
		}
	})

	t.Run("special directory names", func(t *testing.T) {
		for _, name := range []string{"My Repo日本", ".hidden", "...", strings.Repeat("a", 100)} {
			dir := filepath.Join(t.TempDir(), name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			ceilingGitDiscovery(t, dir)
			key, err := ResolveRepoKeyOrCWD(ctx, dir)
			if err != nil {
				t.Fatalf("ResolveRepoKeyOrCWD(%q) failed: %v", name, err)
			}
			if want := wantCWDRepoKey(t, dir); key != want {
				t.Fatalf("ResolveRepoKeyOrCWD(%q) = %q, want %q", name, key, want)
			}
		}
	})

	t.Run("non-english locale still falls back", func(t *testing.T) {
		t.Setenv("LC_ALL", "ja_JP.UTF-8")
		t.Setenv("LANGUAGE", "ja")
		dir := t.TempDir()
		ceilingGitDiscovery(t, dir)
		key, err := ResolveRepoKeyOrCWD(ctx, dir)
		if err != nil {
			t.Fatalf("ResolveRepoKeyOrCWD failed under ja locale: %v", err)
		}
		if want := wantCWDRepoKey(t, dir); key != want {
			t.Fatalf("ResolveRepoKeyOrCWD = %q, want cwd key %q", key, want)
		}
	})

	t.Run("stub runner discovery error still falls back", func(t *testing.T) {
		dir := t.TempDir()
		ceilingGitDiscovery(t, dir)
		stubRepoKeyGitCmd(t, func(context.Context, string, ...string) ([]byte, error) {
			return nil, fmt.Errorf("git: exit status 128: fatal: not a git repository (or any of the parent directories): .git")
		})
		key, err := ResolveRepoKeyOrCWD(ctx, dir)
		if err != nil {
			t.Fatalf("ResolveRepoKeyOrCWD failed: %v", err)
		}
		if want := wantCWDRepoKey(t, dir); key != want {
			t.Fatalf("ResolveRepoKeyOrCWD = %q, want cwd key %q", key, want)
		}
	})
}

func TestResolveRepoKeyOrCWDErrors(t *testing.T) {
	t.Setenv("HERDR_ENV", "")
	ctx := context.Background()

	t.Run("corrupt gitfile does not fall back", func(t *testing.T) {
		dir := t.TempDir()
		ceilingGitDiscovery(t, dir)
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("garbage\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveRepoKeyOrCWD(ctx, dir); err == nil {
			t.Fatal("ResolveRepoKeyOrCWD succeeded with corrupt .git, want error")
		} else if !strings.Contains(err.Error(), "invalid gitfile format") {
			t.Fatalf("error %q does not surface git's corrupt-.git diagnostic", err)
		}
	})

	t.Run("dangling gitfile does not fall back", func(t *testing.T) {
		dir := t.TempDir()
		ceilingGitDiscovery(t, dir)
		gitdir := filepath.Join(t.TempDir(), "missing-git-dir")
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+gitdir+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := ResolveRepoKeyOrCWD(ctx, dir)
		if err == nil {
			t.Fatal("ResolveRepoKeyOrCWD fell back on a dangling .git gitfile")
		}
		// git's diagnostic wording differs across versions ("not a git
		// repository: <path>" vs "gitfile does not point to a valid
		// repository"), so accept the resolve wrapper plus any git failure
		// marker rather than one exact message.
		msg := err.Error()
		gitFailed := strings.Contains(msg, "not a git repository") ||
			strings.Contains(msg, "gitfile does not point to a valid repository") ||
			strings.Contains(msg, "exit status 128") ||
			strings.Contains(msg, "fatal:")
		if !strings.Contains(msg, "resolve git common dir") || !gitFailed {
			t.Fatalf("error %q does not surface git's dangling-gitfile diagnostic", err)
		}
	})

	t.Run("dir named like git diagnostic does not false-positive", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "not a git repository (or any parent dirs)")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		ceilingGitDiscovery(t, dir)
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("garbage\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveRepoKeyOrCWD(ctx, dir); err == nil {
			t.Fatal("ResolveRepoKeyOrCWD fell back; the dir path phrase must not match git stderr")
		}
	})

	t.Run("gitfile pointing at non-repo dir does not fall back", func(t *testing.T) {
		dir := t.TempDir()
		ceilingGitDiscovery(t, dir)
		target := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+target+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveRepoKeyOrCWD(ctx, dir); err == nil {
			t.Fatal("ResolveRepoKeyOrCWD fell back on a .git gitfile targeting a non-repo dir")
		}
	})

	t.Run("invalid GIT_DIR does not fall back", func(t *testing.T) {
		dir := t.TempDir()
		ceilingGitDiscovery(t, dir)
		t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "not-a-repo"))
		if _, err := ResolveRepoKeyOrCWD(ctx, dir); err == nil {
			t.Fatal("ResolveRepoKeyOrCWD fell back with an invalid GIT_DIR")
		}
	})

	t.Run("GIT_DIR suppresses fallback even on discovery message", func(t *testing.T) {
		dir := t.TempDir()
		ceilingGitDiscovery(t, dir)
		t.Setenv("GIT_DIR", "/nonexistent-git-dir")
		stubRepoKeyGitCmd(t, func(context.Context, string, ...string) ([]byte, error) {
			return nil, fmt.Errorf("git: exit status 128: fatal: not a git repository (or any of the parent directories): .git")
		})
		if _, err := ResolveRepoKeyOrCWD(ctx, dir); err == nil {
			t.Fatal("ResolveRepoKeyOrCWD fell back despite GIT_DIR being set")
		}
	})

	t.Run("cancelled context does not fall back", func(t *testing.T) {
		dir := t.TempDir()
		ceilingGitDiscovery(t, dir)
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := ResolveRepoKeyOrCWD(cancelled, dir); err == nil {
			t.Fatal("ResolveRepoKeyOrCWD succeeded with cancelled context")
		}
	})

	t.Run("dubious ownership runner error does not fall back", func(t *testing.T) {
		dir := t.TempDir()
		ceilingGitDiscovery(t, dir)
		stubRepoKeyGitCmd(t, func(context.Context, string, ...string) ([]byte, error) {
			return nil, fmt.Errorf("git -C %s rev-parse: exit status 128: fatal: detected dubious ownership in repository", dir)
		})
		if _, err := ResolveRepoKeyOrCWD(ctx, dir); err == nil {
			t.Fatal("ResolveRepoKeyOrCWD fell back on a non-'not a git repository' error")
		}
	})

	t.Run("cancelled context suppresses fallback even on git message", func(t *testing.T) {
		dir := t.TempDir()
		ceilingGitDiscovery(t, dir)
		stubRepoKeyGitCmd(t, func(context.Context, string, ...string) ([]byte, error) {
			return nil, fmt.Errorf("git: exit status 128: fatal: not a git repository")
		})
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := ResolveRepoKeyOrCWD(cancelled, dir); err == nil {
			t.Fatal("ResolveRepoKeyOrCWD fell back despite cancelled context")
		}
	})
}

func TestRepoKeyGitCmdForcesCLocale(t *testing.T) {
	t.Setenv("LC_ALL", "ja_JP.UTF-8")
	t.Setenv("LANGUAGE", "ja")
	out, err := repoKeyGitCmd(context.Background(), "sh", "-c", "printf '%s|%s' \"$LC_ALL\" \"$LANGUAGE\"")
	if err != nil {
		t.Fatalf("repoKeyGitCmd failed: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != "C|C" {
		t.Fatalf("subprocess locale = %q, want %q", got, "C|C")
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
