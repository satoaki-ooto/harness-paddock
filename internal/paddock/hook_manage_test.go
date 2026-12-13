package paddock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hookManageTestWantScript is the exact hook script InstallHook must write,
// kept as a literal so the test does not mirror the implementation's consts.
const hookManageTestWantScript = "#!/bin/sh\n" +
	"# paddock-managed-hook: pre-push\n" +
	"exec pdk hook run pre-push -- \"$@\"\n"

// hookManageTestGitEnv isolates tests from the developer's global and system
// git config (e.g. a global core.hooksPath) and injected GIT_CONFIG_KEY_*
// pairs, because runCmd inherits the process environment.
func hookManageTestGitEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
}

func hookManageTestReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func hookManageTestPerm(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat %s: %v", path, err)
	}
	return info.Mode().Perm()
}

func hookManageTestHookPath(repo string) string {
	return filepath.Join(repo, ".git", "hooks", HookPrePush)
}

func TestHookManageInstallStatusUninstall(t *testing.T) {
	hookManageTestGitEnv(t)
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()
	hookPath := hookManageTestHookPath(repo)

	dir, err := ResolveHooksDir(ctx, repo)
	if err != nil {
		t.Fatalf("ResolveHooksDir failed: %v", err)
	}
	if want := filepath.Join(repo, ".git", "hooks"); dir != want {
		t.Fatalf("ResolveHooksDir = %q, want %q", dir, want)
	}

	st, err := GetHookStatus(ctx, repo, HookPrePush)
	if err != nil {
		t.Fatalf("GetHookStatus before install failed: %v", err)
	}
	if st.Status != "not_installed" || st.Managed || st.Executable {
		t.Fatalf("status before install = %+v, want not_installed/unmanaged/non-executable", st)
	}
	if st.Hook != HookPrePush || st.Path != hookPath {
		t.Fatalf("status identity = %+v, want hook=%q path=%q", st, HookPrePush, hookPath)
	}

	if err := InstallHook(ctx, repo, HookPrePush); err != nil {
		t.Fatalf("InstallHook failed: %v", err)
	}
	if got := hookManageTestReadFile(t, hookPath); got != hookManageTestWantScript {
		t.Fatalf("installed hook content = %q, want %q", got, hookManageTestWantScript)
	}
	if perm := hookManageTestPerm(t, hookPath); perm != 0o755 {
		t.Fatalf("installed hook perm = %o, want 755", perm)
	}

	st, err = GetHookStatus(ctx, repo, HookPrePush)
	if err != nil {
		t.Fatalf("GetHookStatus after install failed: %v", err)
	}
	if st.Status != "installed" || !st.Managed || !st.Executable {
		t.Fatalf("status after install = %+v, want installed/managed/executable", st)
	}
	if st.Path != hookPath {
		t.Fatalf("status path = %q, want %q", st.Path, hookPath)
	}

	// Re-install is idempotent: it rewrites a drifted managed file back to
	// the canonical script and restores 0o755.
	if err := os.Chmod(hookPath, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hookPath, []byte(hookManageTestWantScript+"# drift\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := InstallHook(ctx, repo, HookPrePush); err != nil {
		t.Fatalf("idempotent InstallHook failed: %v", err)
	}
	if got := hookManageTestReadFile(t, hookPath); got != hookManageTestWantScript {
		t.Fatalf("re-installed hook content = %q, want %q", got, hookManageTestWantScript)
	}
	if perm := hookManageTestPerm(t, hookPath); perm != 0o755 {
		t.Fatalf("re-installed hook perm = %o, want 755", perm)
	}

	if err := UninstallHook(ctx, repo, HookPrePush); err != nil {
		t.Fatalf("UninstallHook failed: %v", err)
	}
	if _, err := os.Lstat(hookPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("hook still exists after uninstall (lstat err = %v)", err)
	}
	st, err = GetHookStatus(ctx, repo, HookPrePush)
	if err != nil {
		t.Fatalf("GetHookStatus after uninstall failed: %v", err)
	}
	if st.Status != "not_installed" || st.Managed {
		t.Fatalf("status after uninstall = %+v, want not_installed/unmanaged", st)
	}

	if err := UninstallHook(ctx, repo, HookPrePush); err == nil || !strings.Contains(err.Error(), hookPath) {
		t.Fatalf("UninstallHook on missing hook error = %v, want error naming %s", err, hookPath)
	}
}

func TestHookManageLinkedWorktree(t *testing.T) {
	hookManageTestGitEnv(t)
	repo := initTestGitRepo(t, "sha1")
	wt := filepath.Join(t.TempDir(), "linked-wt")
	gitRun(t, repo, "worktree", "add", "--detach", wt)
	ctx := context.Background()

	dirRepo, err := ResolveHooksDir(ctx, repo)
	if err != nil {
		t.Fatalf("ResolveHooksDir(repo) failed: %v", err)
	}
	dirWt, err := ResolveHooksDir(ctx, wt)
	if err != nil {
		t.Fatalf("ResolveHooksDir(worktree) failed: %v", err)
	}
	if dirRepo != dirWt {
		t.Fatalf("worktree hooks dir %q != main repo hooks dir %q", dirWt, dirRepo)
	}

	if err := InstallHook(ctx, wt, HookPrePush); err != nil {
		t.Fatalf("InstallHook in linked worktree failed: %v", err)
	}
	hookPath := filepath.Join(dirWt, HookPrePush)
	if got := hookManageTestReadFile(t, hookPath); got != hookManageTestWantScript {
		t.Fatalf("worktree hook content = %q, want %q", got, hookManageTestWantScript)
	}
	st, err := GetHookStatus(ctx, wt, HookPrePush)
	if err != nil {
		t.Fatalf("GetHookStatus in worktree failed: %v", err)
	}
	if st.Status != "installed" || st.Path != hookPath {
		t.Fatalf("worktree status = %+v, want installed at %q", st, hookPath)
	}

	if err := UninstallHook(ctx, wt, HookPrePush); err != nil {
		t.Fatalf("UninstallHook in linked worktree failed: %v", err)
	}
	if _, err := os.Lstat(hookPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("shared hook still exists after worktree uninstall (lstat err = %v)", err)
	}
}

func TestHookManageCoreHooksPath(t *testing.T) {
	hookManageTestGitEnv(t)
	ctx := context.Background()

	t.Run("relative path", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		gitRun(t, repo, "config", "core.hooksPath", ".custom-hooks")

		dir, err := ResolveHooksDir(ctx, repo)
		if err != nil {
			t.Fatalf("ResolveHooksDir failed: %v", err)
		}
		want := filepath.Join(repo, ".custom-hooks")
		if dir != want {
			t.Fatalf("ResolveHooksDir = %q, want %q", dir, want)
		}

		if err := InstallHook(ctx, repo, HookPrePush); err != nil {
			t.Fatalf("InstallHook failed: %v", err)
		}
		hookPath := filepath.Join(want, HookPrePush)
		if got := hookManageTestReadFile(t, hookPath); got != hookManageTestWantScript {
			t.Fatalf("hook content = %q, want %q", got, hookManageTestWantScript)
		}
		st, err := GetHookStatus(ctx, repo, HookPrePush)
		if err != nil {
			t.Fatalf("GetHookStatus failed: %v", err)
		}
		if st.Status != "installed" || st.Path != hookPath {
			t.Fatalf("status = %+v, want installed at %q", st, hookPath)
		}
	})

	t.Run("absolute path with missing dir", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		hooksDir := filepath.Join(t.TempDir(), "not-yet-created", "hooks")
		gitRun(t, repo, "config", "core.hooksPath", hooksDir)

		dir, err := ResolveHooksDir(ctx, repo)
		if err != nil {
			t.Fatalf("ResolveHooksDir failed: %v", err)
		}
		if dir != hooksDir {
			t.Fatalf("ResolveHooksDir = %q, want %q", dir, hooksDir)
		}

		if err := InstallHook(ctx, repo, HookPrePush); err != nil {
			t.Fatalf("InstallHook failed: %v", err)
		}
		hookPath := filepath.Join(hooksDir, HookPrePush)
		if got := hookManageTestReadFile(t, hookPath); got != hookManageTestWantScript {
			t.Fatalf("hook content = %q, want %q", got, hookManageTestWantScript)
		}
		if perm := hookManageTestPerm(t, hookPath); perm != 0o755 {
			t.Fatalf("hook perm = %o, want 755", perm)
		}
	})

	t.Run("hooksPath surrounding whitespace preserved", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		// Trailing whitespace in core.hooksPath is significant: trimming the
		// rev-parse output with TrimSpace would silently strip it and install
		// into a different directory than git itself uses.
		hooksDir := filepath.Join(t.TempDir(), "my hooks ")
		gitRun(t, repo, "config", "core.hooksPath", hooksDir)

		dir, err := ResolveHooksDir(ctx, repo)
		if err != nil {
			t.Fatalf("ResolveHooksDir failed: %v", err)
		}
		if dir != hooksDir {
			t.Fatalf("ResolveHooksDir = %q, want whitespace-preserved %q", dir, hooksDir)
		}

		if err := InstallHook(ctx, repo, HookPrePush); err != nil {
			t.Fatalf("InstallHook failed: %v", err)
		}
		hookPath := filepath.Join(hooksDir, HookPrePush)
		if got := hookManageTestReadFile(t, hookPath); got != hookManageTestWantScript {
			t.Fatalf("hook content = %q, want %q", got, hookManageTestWantScript)
		}
		st, err := GetHookStatus(ctx, repo, HookPrePush)
		if err != nil {
			t.Fatalf("GetHookStatus failed: %v", err)
		}
		if st.Status != "installed" || st.Path != hookPath {
			t.Fatalf("status = %+v, want installed at %q", st, hookPath)
		}
	})

	t.Run("relative path from subdirectory", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		gitRun(t, repo, "config", "core.hooksPath", ".custom-hooks")
		sub := filepath.Join(repo, "a", "b")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}

		dir, err := ResolveHooksDir(ctx, sub)
		if err != nil {
			t.Fatalf("ResolveHooksDir(subdir) failed: %v", err)
		}
		want := filepath.Join(repo, ".custom-hooks")
		if dir != want {
			t.Fatalf("ResolveHooksDir(subdir) = %q, want %q", dir, want)
		}

		if err := InstallHook(ctx, sub, HookPrePush); err != nil {
			t.Fatalf("InstallHook from subdir failed: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(want, HookPrePush)); err != nil {
			t.Fatalf("hook not installed at %s: %v", filepath.Join(want, HookPrePush), err)
		}
	})
}

func TestHookManageRefusesNonPaddockHooks(t *testing.T) {
	hookManageTestGitEnv(t)
	ctx := context.Background()

	t.Run("install refuses unmanaged regular file", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		hookPath := hookManageTestHookPath(repo)
		if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
			t.Fatal(err)
		}
		want := "#!/bin/sh\necho custom\n"
		if err := os.WriteFile(hookPath, []byte(want), 0o744); err != nil {
			t.Fatal(err)
		}

		err := InstallHook(ctx, repo, HookPrePush)
		if err == nil || !strings.Contains(err.Error(), hookPath) {
			t.Fatalf("InstallHook error = %v, want error naming %s", err, hookPath)
		}
		if got := hookManageTestReadFile(t, hookPath); got != want {
			t.Fatalf("existing hook modified: content = %q, want %q", got, want)
		}
		if perm := hookManageTestPerm(t, hookPath); perm != 0o744 {
			t.Fatalf("existing hook perm = %o, want 744 (untouched)", perm)
		}
		st, err := GetHookStatus(ctx, repo, HookPrePush)
		if err != nil {
			t.Fatalf("GetHookStatus failed: %v", err)
		}
		if st.Status != "other" || st.Managed {
			t.Fatalf("status = %+v, want other/unmanaged", st)
		}
		if !st.Executable {
			t.Fatalf("status executable = false for 0o744 file, want true")
		}
	})

	t.Run("install refuses marker as substring only", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		hookPath := hookManageTestHookPath(repo)
		if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
			t.Fatal(err)
		}
		content := "#!/bin/sh\n# managed by: " + HookPrePushMarker + "\n"
		if err := os.WriteFile(hookPath, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := InstallHook(ctx, repo, HookPrePush); err == nil {
			t.Fatal("InstallHook succeeded on file with marker only as substring")
		}
		if got := hookManageTestReadFile(t, hookPath); got != content {
			t.Fatal("existing hook modified")
		}
	})

	t.Run("install refuses symlink", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		hookPath := hookManageTestHookPath(repo)
		if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "user-hook.sh")
		if err := os.WriteFile(target, []byte("#!/bin/sh\necho user\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, hookPath); err != nil {
			t.Fatal(err)
		}

		err := InstallHook(ctx, repo, HookPrePush)
		if err == nil || !strings.Contains(err.Error(), hookPath) {
			t.Fatalf("InstallHook error = %v, want error naming %s", err, hookPath)
		}
		info, err := os.Lstat(hookPath)
		if err != nil {
			t.Fatalf("lstat hook: %v", err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			t.Fatal("symlink was replaced by a regular file")
		}
		st, err := GetHookStatus(ctx, repo, HookPrePush)
		if err != nil {
			t.Fatalf("GetHookStatus failed: %v", err)
		}
		if st.Status != "other" || st.Managed || st.Executable {
			t.Fatalf("status = %+v, want other/unmanaged/non-executable for symlink", st)
		}
	})

	t.Run("install refuses directory", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		hookPath := hookManageTestHookPath(repo)
		if err := os.MkdirAll(hookPath, 0o755); err != nil {
			t.Fatal(err)
		}

		err := InstallHook(ctx, repo, HookPrePush)
		if err == nil || !strings.Contains(err.Error(), hookPath) {
			t.Fatalf("InstallHook error = %v, want error naming %s", err, hookPath)
		}
		info, err := os.Lstat(hookPath)
		if err != nil {
			t.Fatalf("lstat hook: %v", err)
		}
		if !info.IsDir() {
			t.Fatal("directory was replaced")
		}
	})

	t.Run("uninstall refuses unmanaged regular file", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		hookPath := hookManageTestHookPath(repo)
		if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(hookPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}

		err := UninstallHook(ctx, repo, HookPrePush)
		if err == nil || !strings.Contains(err.Error(), hookPath) {
			t.Fatalf("UninstallHook error = %v, want error naming %s", err, hookPath)
		}
		if _, err := os.Lstat(hookPath); err != nil {
			t.Fatalf("non-paddock hook was removed: %v", err)
		}
	})

	t.Run("uninstall refuses symlink even to managed content", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		hookPath := hookManageTestHookPath(repo)
		if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "managed-looking.sh")
		if err := os.WriteFile(target, []byte(hookManageTestWantScript), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, hookPath); err != nil {
			t.Fatal(err)
		}

		err := UninstallHook(ctx, repo, HookPrePush)
		if err == nil || !strings.Contains(err.Error(), hookPath) {
			t.Fatalf("UninstallHook error = %v, want error naming %s", err, hookPath)
		}
		info, err := os.Lstat(hookPath)
		if err != nil {
			t.Fatalf("lstat hook: %v", err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			t.Fatal("symlink was removed or replaced")
		}
		if _, err := os.Lstat(target); err != nil {
			t.Fatalf("symlink target was removed: %v", err)
		}
	})

	t.Run("uninstall refuses directory", func(t *testing.T) {
		repo := initTestGitRepo(t, "sha1")
		hookPath := hookManageTestHookPath(repo)
		if err := os.MkdirAll(hookPath, 0o755); err != nil {
			t.Fatal(err)
		}

		err := UninstallHook(ctx, repo, HookPrePush)
		if err == nil || !strings.Contains(err.Error(), hookPath) {
			t.Fatalf("UninstallHook error = %v, want error naming %s", err, hookPath)
		}
		info, err := os.Lstat(hookPath)
		if err != nil {
			t.Fatalf("lstat hook: %v", err)
		}
		if !info.IsDir() {
			t.Fatal("directory was removed")
		}
	})
}

func TestHookManageUnsupportedHookName(t *testing.T) {
	hookManageTestGitEnv(t)
	ctx := context.Background()
	repo := initTestGitRepo(t, "sha1")

	for _, name := range []string{"", "pre-commit", "commit-msg", "PRE-PUSH"} {
		if _, err := GetHookStatus(ctx, repo, name); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("GetHookStatus(%q) error = %v, want ErrInvalidInput", name, err)
		}
		if err := InstallHook(ctx, repo, name); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("InstallHook(%q) error = %v, want ErrInvalidInput", name, err)
		}
		if err := UninstallHook(ctx, repo, name); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("UninstallHook(%q) error = %v, want ErrInvalidInput", name, err)
		}
	}

	// Name validation precedes git resolution, so a bad name is a usage
	// error even outside a repository.
	if err := InstallHook(ctx, t.TempDir(), "pre-commit"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("InstallHook outside repo error = %v, want ErrInvalidInput", err)
	}
	for _, name := range []string{"pre-commit", "commit-msg"} {
		if _, err := os.Lstat(filepath.Join(repo, ".git", "hooks", name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected hook file created for %q", name)
		}
	}
}

func TestHookManageNonGitDir(t *testing.T) {
	hookManageTestGitEnv(t)
	dir := t.TempDir()
	ceilingGitDiscovery(t, dir)
	ctx := context.Background()

	if _, err := ResolveHooksDir(ctx, dir); err == nil {
		t.Fatal("ResolveHooksDir succeeded outside a git repository")
	} else if errors.Is(err, ErrInvalidInput) {
		t.Fatalf("ResolveHooksDir error %v must not be ErrInvalidInput (exit 1)", err)
	}
	if err := InstallHook(ctx, dir, HookPrePush); err == nil {
		t.Fatal("InstallHook succeeded outside a git repository")
	} else if errors.Is(err, ErrInvalidInput) {
		t.Fatalf("InstallHook error %v must not be ErrInvalidInput (exit 1)", err)
	}
	if err := UninstallHook(ctx, dir, HookPrePush); err == nil {
		t.Fatal("UninstallHook succeeded outside a git repository")
	} else if errors.Is(err, ErrInvalidInput) {
		t.Fatalf("UninstallHook error %v must not be ErrInvalidInput (exit 1)", err)
	}
	if _, err := GetHookStatus(ctx, dir, HookPrePush); err == nil {
		t.Fatal("GetHookStatus succeeded outside a git repository")
	} else if errors.Is(err, ErrInvalidInput) {
		t.Fatalf("GetHookStatus error %v must not be ErrInvalidInput (exit 1)", err)
	}
}

func TestHookManageHasMarker(t *testing.T) {
	marker := HookPrePushMarker
	cases := []struct {
		name string
		data string
		want bool
	}{
		{"installed script", "#!/bin/sh\n" + marker + "\nexec pdk hook run pre-push -- \"$@\"\n", true},
		{"marker only, no trailing newline", marker, true},
		{"crlf line endings", "#!/bin/sh\r\n" + marker + "\r\nexec pdk hook run pre-push\r\n", true},
		{"marker with trailing text", marker + " extra\n", false},
		{"marker as substring of longer line", "# note: " + marker + "\n", false},
		{"missing space after colon", "# paddock-managed-hook:pre-push\n", false},
		{"marker for different hook", "# paddock-managed-hook: pre-commit\n", false},
		{"empty file", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hookManageHasMarker([]byte(tc.data)); got != tc.want {
				t.Fatalf("hookManageHasMarker(%q) = %v, want %v", tc.data, got, tc.want)
			}
		})
	}
}
