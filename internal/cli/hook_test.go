package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"

	"paddock/internal/paddock"
)

// hookCLICapture invokes runHook in-process with injected stdin so tests can
// exercise `pdk hook` without a real git hook context.
func hookCLICapture(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := runHook("pdk", args, &stdout, &stderr, strings.NewReader(stdin))
	return code, stdout.String(), stderr.String()
}

// hookCLIEnv isolates every environment variable the hook run path can read,
// mirroring paddock's hookRunTestEnv: HERDR_*/PADDOCK_* cleared, XDG_*/HOME
// pointed into t.TempDir() so DefaultStatePath/DefaultLedgerRoot/
// DefaultWorkflowSources never touch the developer's real state. It returns
// the isolation root; the ledger dir is <root>/ledger.
func hookCLIEnv(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HERDR_PANE_ID", "")
	t.Setenv("PADDOCK_RUN_ID", "")
	t.Setenv("PADDOCK_STATE_FILE", filepath.Join(tmp, "state.json"))
	t.Setenv("PADDOCK_LEDGER_DIR", filepath.Join(tmp, "ledger"))
	t.Setenv("PADDOCK_WORKFLOWS_DIR", filepath.Join(tmp, "workflows"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "xdg-state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "xdg-config"))
	t.Setenv("HOME", filepath.Join(tmp, "home"))
	for _, dir := range []string{"ledger", "workflows", "xdg-state", "xdg-config", "home"} {
		if err := os.MkdirAll(filepath.Join(tmp, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return tmp
}

// hookCLIPrePushStdin renders one git pre-push ref line for a SHA-1 repo.
func hookCLIPrePushStdin(sha string) string {
	return "refs/heads/topic " + sha + " refs/heads/topic " + strings.Repeat("0", 40) + "\n"
}

func TestHookCLILifecycle(t *testing.T) {
	hookCLIEnv(t)
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	t.Setenv("HERDR_ENV", "")

	hookPath := filepath.Join(repo, ".git", "hooks", "pre-push")

	code, stdout, stderr := hookCLICapture(t, "", "install", "pre-push")
	if code != 0 {
		t.Fatalf("install exit = %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "installed") || !strings.Contains(stdout, hookPath) {
		t.Fatalf("install output = %q, want installed + path %s", stdout, hookPath)
	}
	info, err := os.Stat(hookPath)
	if err != nil {
		t.Fatalf("installed hook missing: %v", err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("hook mode = %o, want 0755", info.Mode().Perm())
	}
	data, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{paddock.HookPrePushMarker, "exec pdk hook run pre-push -- \"$@\""} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("installed hook missing %q:\n%s", want, data)
		}
	}

	code, stdout, stderr = hookCLICapture(t, "", "status", "pre-push")
	if code != 0 {
		t.Fatalf("status exit = %d\nstderr:\n%s", code, stderr)
	}
	for _, want := range []string{"status=installed", "managed=true", "executable=true", hookPath} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("status output missing %q:\n%s", want, stdout)
		}
	}

	code, stdout, stderr = hookCLICapture(t, "", "status", "--json", "pre-push")
	if code != 0 {
		t.Fatalf("status --json exit = %d\nstderr:\n%s", code, stderr)
	}
	var st map[string]any
	if err := json.Unmarshal([]byte(stdout), &st); err != nil {
		t.Fatalf("status --json is not JSON: %v\n%s", err, stdout)
	}
	wantJSON := map[string]any{
		"hook": "pre-push", "path": hookPath, "status": "installed",
		"managed": true, "executable": true,
	}
	if len(st) != len(wantJSON) {
		t.Fatalf("status --json keys = %v, want exactly %v", st, wantJSON)
	}
	for k, want := range wantJSON {
		if st[k] != want {
			t.Fatalf("status --json[%q] = %v, want %v\n%s", k, st[k], want, stdout)
		}
	}

	code, _, stderr = hookCLICapture(t, "", "install", "pre-push")
	if code != 0 {
		t.Fatalf("re-install exit = %d, want idempotent 0\nstderr:\n%s", code, stderr)
	}

	code, stdout, stderr = hookCLICapture(t, "", "uninstall", "pre-push")
	if code != 0 {
		t.Fatalf("uninstall exit = %d\nstderr:\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "uninstalled") {
		t.Fatalf("uninstall output = %q", stdout)
	}
	if _, err := os.Stat(hookPath); !os.IsNotExist(err) {
		t.Fatalf("hook still exists after uninstall: %v", err)
	}

	code, stdout, stderr = hookCLICapture(t, "", "status", "pre-push")
	if code != 0 {
		t.Fatalf("status after uninstall exit = %d\nstderr:\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "status=not_installed") || !strings.Contains(stdout, "managed=false") {
		t.Fatalf("status after uninstall = %q, want not_installed", stdout)
	}
}

func TestHookCLIUsageErrors(t *testing.T) {
	hookCLIEnv(t)
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)

	tests := []struct {
		name string
		args []string
	}{
		{"install missing name", []string{"install"}},
		{"install unsupported name", []string{"install", "pre-commit"}},
		{"install extra arg", []string{"install", "pre-push", "extra"}},
		{"install unknown flag", []string{"install", "pre-push", "--bogus"}},
		{"uninstall missing name", []string{"uninstall"}},
		{"uninstall unsupported name", []string{"uninstall", "pre-commit"}},
		{"uninstall extra arg", []string{"uninstall", "pre-push", "extra"}},
		{"status missing name", []string{"status"}},
		{"status unsupported name", []string{"status", "pre-commit"}},
		{"status extra arg", []string{"status", "pre-push", "extra"}},
		{"status unknown flag", []string{"status", "pre-push", "--bogus"}},
		{"run missing name", []string{"run"}},
		{"run unsupported name", []string{"run", "pre-commit"}},
		{"run excess positionals", []string{"run", "pre-push", "origin", "url", "extra"}},
		{"run unknown flag", []string{"run", "pre-push", "--bogus"}},
		{"unknown subcommand", []string{"bogus"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := hookCLICapture(t, "", tt.args...)
			if code != 2 {
				t.Fatalf("exit = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout on exit 2, got:\n%s", stdout)
			}
			if stderr == "" {
				t.Fatal("expected a stderr diagnostic")
			}
		})
	}
}

func TestHookCLINonPaddockHook(t *testing.T) {
	for _, kind := range []string{"file", "symlink", "dir"} {
		t.Run(kind, func(t *testing.T) {
			hookCLIEnv(t)
			repo := gateCLIInitRepo(t, "sha1")
			t.Chdir(repo)
			hooksDir := filepath.Join(repo, ".git", "hooks")
			if err := os.MkdirAll(hooksDir, 0o755); err != nil {
				t.Fatal(err)
			}
			hookPath := filepath.Join(hooksDir, "pre-push")
			target := filepath.Join(t.TempDir(), "user-hook.sh")
			if err := os.WriteFile(target, []byte("#!/bin/sh\necho user-hook\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "file":
				if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho user-hook\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Symlink(target, hookPath); err != nil {
					t.Fatal(err)
				}
			case "dir":
				if err := os.MkdirAll(hookPath, 0o755); err != nil {
					t.Fatal(err)
				}
			}

			code, _, stderr := hookCLICapture(t, "", "install", "pre-push")
			if code != 1 {
				t.Fatalf("install exit = %d, want 1\nstderr:\n%s", code, stderr)
			}
			if !strings.Contains(stderr, hookPath) {
				t.Fatalf("install stderr %q must name hook path %s", stderr, hookPath)
			}

			code, stdout, stderr := hookCLICapture(t, "", "status", "pre-push")
			if code != 0 {
				t.Fatalf("status exit = %d, want 0\nstderr:\n%s", code, stderr)
			}
			if !strings.Contains(stdout, "status=other") || !strings.Contains(stdout, "managed=false") {
				t.Fatalf("status = %q, want other/managed=false", stdout)
			}

			code, _, stderr = hookCLICapture(t, "", "uninstall", "pre-push")
			if code != 1 {
				t.Fatalf("uninstall exit = %d, want 1\nstderr:\n%s", code, stderr)
			}
			if !strings.Contains(stderr, hookPath) {
				t.Fatalf("uninstall stderr %q must name hook path %s", stderr, hookPath)
			}

			info, err := os.Lstat(hookPath)
			if err != nil {
				t.Fatalf("non-paddock hook was removed: %v", err)
			}
			switch kind {
			case "file":
				data, _ := os.ReadFile(hookPath)
				if string(data) != "#!/bin/sh\necho user-hook\n" {
					t.Fatalf("non-paddock file content changed:\n%s", data)
				}
			case "symlink":
				if info.Mode()&os.ModeSymlink == 0 {
					t.Fatal("symlink was replaced by a regular file")
				}
			case "dir":
				if !info.IsDir() {
					t.Fatal("directory was replaced")
				}
			}
		})
	}
}

func TestHookCLICoreHooksPath(t *testing.T) {
	hookCLIEnv(t)
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)

	t.Run("absolute", func(t *testing.T) {
		custom := filepath.Join(t.TempDir(), "custom-hooks")
		verdictGitRun(t, repo, "config", "core.hooksPath", custom)
		defer verdictGitRun(t, repo, "config", "--unset", "core.hooksPath")

		code, _, stderr := hookCLICapture(t, "", "install", "pre-push")
		if code != 0 {
			t.Fatalf("install exit = %d\nstderr:\n%s", code, stderr)
		}
		hookPath := filepath.Join(custom, "pre-push")
		if info, err := os.Stat(hookPath); err != nil || info.Mode().Perm() != 0o755 {
			t.Fatalf("hook at %s missing or wrong mode: %v", hookPath, err)
		}
		code, stdout, _ := hookCLICapture(t, "", "status", "pre-push")
		if code != 0 || !strings.Contains(stdout, hookPath) {
			t.Fatalf("status exit=%d output=%q, want path %s", code, stdout, hookPath)
		}
		code, _, stderr = hookCLICapture(t, "", "uninstall", "pre-push")
		if code != 0 {
			t.Fatalf("uninstall exit = %d\nstderr:\n%s", code, stderr)
		}
		if _, err := os.Stat(hookPath); !os.IsNotExist(err) {
			t.Fatalf("hook still exists after uninstall: %v", err)
		}
	})

	t.Run("relative", func(t *testing.T) {
		verdictGitRun(t, repo, "config", "core.hooksPath", ".githooks")
		defer verdictGitRun(t, repo, "config", "--unset", "core.hooksPath")

		code, _, stderr := hookCLICapture(t, "", "install", "pre-push")
		if code != 0 {
			t.Fatalf("install exit = %d\nstderr:\n%s", code, stderr)
		}
		hookPath := filepath.Join(repo, ".githooks", "pre-push")
		if _, err := os.Stat(hookPath); err != nil {
			t.Fatalf("relative core.hooksPath hook missing at %s: %v", hookPath, err)
		}
		code, stdout, _ := hookCLICapture(t, "", "status", "--json", "pre-push")
		if code != 0 {
			t.Fatalf("status --json exit = %d", code)
		}
		var st map[string]any
		if err := json.Unmarshal([]byte(stdout), &st); err != nil {
			t.Fatalf("status --json is not JSON: %v\n%s", err, stdout)
		}
		if st["path"] != hookPath {
			t.Fatalf("status path = %v, want %s", st["path"], hookPath)
		}
		code, _, stderr = hookCLICapture(t, "", "uninstall", "pre-push")
		if code != 0 {
			t.Fatalf("uninstall exit = %d\nstderr:\n%s", code, stderr)
		}
	})
}

func TestHookCLIEscapesPathsInTextOutput(t *testing.T) {
	hookCLIEnv(t)
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	// U+2028 LINE SEPARATOR is not unicode.IsGraphic, so escapeForTerminal
	// rewrites it as "\u2028" while encoding/json emits the raw UTF-8 bytes —
	// text and JSON output are distinguishable on this path.
	hooksDir := filepath.Join(t.TempDir(), "bad\u2028hooks")
	verdictGitRun(t, repo, "config", "core.hooksPath", hooksDir)
	hookPath := filepath.Join(hooksDir, "pre-push")

	assertEscaped := func(t *testing.T, label, stdout string) {
		t.Helper()
		if !strings.Contains(stdout, `\u2028`) {
			t.Fatalf("%s output missing escaped path: %q", label, stdout)
		}
		if strings.Contains(stdout, "\u2028") {
			t.Fatalf("%s output leaked raw U+2028: %q", label, stdout)
		}
	}

	code, stdout, stderr := hookCLICapture(t, "", "install", "pre-push")
	if code != 0 {
		t.Fatalf("install exit = %d\nstderr:\n%s", code, stderr)
	}
	assertEscaped(t, "install", stdout)

	code, stdout, stderr = hookCLICapture(t, "", "status", "pre-push")
	if code != 0 {
		t.Fatalf("status exit = %d\nstderr:\n%s", code, stderr)
	}
	assertEscaped(t, "status", stdout)

	// --json keeps the raw path value untouched.
	code, stdout, stderr = hookCLICapture(t, "", "status", "--json", "pre-push")
	if code != 0 {
		t.Fatalf("status --json exit = %d\nstderr:\n%s", code, stderr)
	}
	var st map[string]any
	if err := json.Unmarshal([]byte(stdout), &st); err != nil {
		t.Fatalf("status --json is not JSON: %v\n%s", err, stdout)
	}
	if st["path"] != hookPath {
		t.Fatalf("status --json path = %v, want raw %q", st["path"], hookPath)
	}

	code, stdout, stderr = hookCLICapture(t, "", "uninstall", "pre-push")
	if code != 0 {
		t.Fatalf("uninstall exit = %d\nstderr:\n%s", code, stderr)
	}
	assertEscaped(t, "uninstall", stdout)
}

func TestHookCLIOutsideGitRepo(t *testing.T) {
	hookCLIEnv(t)
	t.Chdir(t.TempDir())

	for _, args := range [][]string{
		{"install", "pre-push"},
		{"status", "pre-push"},
		{"uninstall", "pre-push"},
	} {
		code, stdout, stderr := hookCLICapture(t, "", args...)
		if code != 1 {
			t.Fatalf("%v exit = %d, want 1\nstdout:\n%s\nstderr:\n%s", args, code, stdout, stderr)
		}
		if stdout != "" {
			t.Fatalf("%v: expected empty stdout, got:\n%s", args, stdout)
		}
	}

	// `run` with no active run passes through even outside a git repo and
	// never reads stdin.
	code, stdout, stderr := hookCLICapture(t, "not a ref line\n", "run", "pre-push")
	if code != 0 {
		t.Fatalf("run pass-through exit = %d, want 0\nstderr:\n%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got:\n%s", stdout)
	}
}

func TestHookCLIRunPassThrough(t *testing.T) {
	hookCLIEnv(t)
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)

	// hookCLIEnv cleared HERDR_ENV/HERDR_PANE_ID/PADDOCK_RUN_ID; pass-through
	// must not even parse stdin, so malformed input still exits 0.
	code, stdout, stderr := hookCLICapture(t, "this is not a valid ref line\n", "run", "pre-push")
	if code != 0 {
		t.Fatalf("pass-through exit = %d, want 0\nstderr:\n%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got:\n%s", stdout)
	}
}

func TestHookCLIRunEnvRunID(t *testing.T) {
	tmp := hookCLIEnv(t)
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	ledgerDir := filepath.Join(tmp, "ledger")
	sha := gateCLIHeadSHA(t, repo)
	repoKey := gateCLIRepoKey(t, repo)
	stdin := hookCLIPrePushStdin(sha)

	t.Run("verified verdict passes", func(t *testing.T) {
		t.Setenv("PADDOCK_RUN_ID", "run-1")
		gateCLIWriteEvent(t, ledgerDir, repoKey, "run-1",
			gateCLIVerdict("evt-1-aaaa", "2026-12-13T10:00:00Z", "reviewer", "pass", "wi-1", sha))
		code, stdout, stderr := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 0 {
			t.Fatalf("exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
	})

	t.Run("flags and -- positionals honored", func(t *testing.T) {
		t.Setenv("PADDOCK_RUN_ID", "run-1")
		// --ledger-dir pointing at an empty dir proves the flag wins over the
		// env-configured ledger (which holds the run-1 verdict): gate fails.
		emptyLedger := t.TempDir()
		code, _, _ := hookCLICapture(t, stdin,
			"run", "--ledger-dir", emptyLedger, "pre-push", "--", "origin", "https://example.com/repo.git")
		if code != 3 {
			t.Fatalf("empty --ledger-dir exit = %d, want 3", code)
		}
		code, _, stderr := hookCLICapture(t, stdin,
			"run", "--ledger-dir", ledgerDir, "pre-push", "--", "origin", "https://example.com/repo.git")
		if code != 0 {
			t.Fatalf("exit = %d, want 0\nstderr:\n%s", code, stderr)
		}
	})

	t.Run("missing verdict fails gate", func(t *testing.T) {
		t.Setenv("PADDOCK_RUN_ID", "run-2")
		code, _, stderr := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 3 {
			t.Fatalf("exit = %d, want 3\nstderr:\n%s", code, stderr)
		}
		if !strings.Contains(stderr, "gate check FAILED") {
			t.Fatalf("stderr %q must report gate failure", stderr)
		}
	})

	t.Run("asserted-only verdict rejected", func(t *testing.T) {
		t.Setenv("PADDOCK_RUN_ID", "run-3")
		ev := gateCLIVerdict("evt-3-cccc", "2026-12-13T10:00:00Z", "reviewer", "pass", "wi-1", sha)
		ev.RunID = "run-3"
		ev.Provenance = "asserted"
		gateCLIWriteEvent(t, ledgerDir, repoKey, "run-3", ev)
		code, _, _ := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 3 {
			t.Fatalf("exit = %d, want 3", code)
		}
	})

	t.Run("invalid run id exits 2", func(t *testing.T) {
		t.Setenv("PADDOCK_RUN_ID", "Bad Run!")
		code, stdout, stderr := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 2 {
			t.Fatalf("exit = %d, want 2\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
	})

	t.Run("malformed stdin exits 1", func(t *testing.T) {
		t.Setenv("PADDOCK_RUN_ID", "run-1")
		code, _, _ := hookCLICapture(t, "refs/heads/topic "+sha+"\n", "run", "pre-push")
		if code != 1 {
			t.Fatalf("exit = %d, want 1", code)
		}
	})

	t.Run("deletion-only stdin passes", func(t *testing.T) {
		// run-9 has no verdicts, but an all-zero local SHA is a deletion and
		// is skipped before gate evaluation.
		t.Setenv("PADDOCK_RUN_ID", "run-9")
		delStdin := "refs/heads/old " + strings.Repeat("0", 40) + " refs/heads/old " + sha + "\n"
		code, _, stderr := hookCLICapture(t, delStdin, "run", "pre-push")
		if code != 0 {
			t.Fatalf("exit = %d, want 0\nstderr:\n%s", code, stderr)
		}
	})
}

func TestHookCLIRunVerifiedPane(t *testing.T) {
	tmp := hookCLIEnv(t)
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	ledgerDir := filepath.Join(tmp, "ledger")
	sha := gateCLIHeadSHA(t, repo)
	repoKey := gateCLIRepoKey(t, repo)
	stdin := hookCLIPrePushStdin(sha)

	gateCLIWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCLIVerdict("evt-1-aaaa", "2026-12-13T10:00:00Z", "reviewer", "pass", "wi-1", sha))
	herdrDir := installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")

	anchoredState := `{"by_pane_id": {"w1:p1": {"role": "coder", "run_id": "run-1", "terminal_id": "term-live-1"}}}`

	t.Run("verified pane passes", func(t *testing.T) {
		t.Setenv("PADDOCK_STATE_FILE", writeContextStateFile(t, anchoredState))
		code, _, stderr := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 0 {
			t.Fatalf("exit = %d, want 0\nstderr:\n%s", code, stderr)
		}
		if log := fakeHerdrLog(t, herdrDir); !strings.Contains(log, "api snapshot") {
			t.Fatalf("verified pane must fetch snapshot, herdr log:\n%s", log)
		}
	})

	t.Run("matching PADDOCK_RUN_ID passes", func(t *testing.T) {
		t.Setenv("PADDOCK_STATE_FILE", writeContextStateFile(t, anchoredState))
		t.Setenv("PADDOCK_RUN_ID", "run-1")
		code, _, stderr := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 0 {
			t.Fatalf("exit = %d, want 0\nstderr:\n%s", code, stderr)
		}
	})

	t.Run("mismatched PADDOCK_RUN_ID exits 1", func(t *testing.T) {
		t.Setenv("PADDOCK_STATE_FILE", writeContextStateFile(t, anchoredState))
		t.Setenv("PADDOCK_RUN_ID", "run-2")
		code, _, stderr := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 1 {
			t.Fatalf("exit = %d, want 1\nstderr:\n%s", code, stderr)
		}
	})

	t.Run("stale anchor exits 1", func(t *testing.T) {
		t.Setenv("PADDOCK_STATE_FILE", writeContextStateFile(t,
			`{"by_pane_id": {"w1:p1": {"role": "coder", "run_id": "run-1", "terminal_id": "term-old"}}}`))
		code, _, _ := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 1 {
			t.Fatalf("exit = %d, want 1", code)
		}
	})

	t.Run("SetRole-cleared anchor exits 1", func(t *testing.T) {
		// run_id present but terminal_id cleared (as pdk role set does when
		// the role changes): must fail closed, not pass through.
		t.Setenv("PADDOCK_STATE_FILE", writeContextStateFile(t,
			`{"by_pane_id": {"w1:p1": {"role": "reviewer", "run_id": "run-1", "wi_id": "wi-1"}}}`))
		code, _, _ := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 1 {
			t.Fatalf("exit = %d, want 1", code)
		}
	})

	t.Run("snapshot failure exits 1", func(t *testing.T) {
		t.Setenv("PADDOCK_STATE_FILE", writeContextStateFile(t, anchoredState))
		t.Setenv("PATH", hookBareFailHerdr(t)+string(os.PathListSeparator)+os.Getenv("PATH"))
		code, _, _ := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 1 {
			t.Fatalf("exit = %d, want 1", code)
		}
	})

	t.Run("pane absent from snapshot exits 1", func(t *testing.T) {
		t.Setenv("PADDOCK_STATE_FILE", writeContextStateFile(t, anchoredState))
		installContextHerdr(t, contextSnapshotNoPaneJSON)
		code, _, _ := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 1 {
			t.Fatalf("exit = %d, want 1", code)
		}
	})
}

func TestHookCLIRunWorkflowGate(t *testing.T) {
	tmp := hookCLIEnv(t)
	repo := gateCLIInitRepo(t, "sha1")
	t.Chdir(repo)
	ledgerDir := filepath.Join(tmp, "ledger")
	workflowsDir := filepath.Join(tmp, "workflows")
	sha := gateCLIHeadSHA(t, repo)
	repoKey := gateCLIRepoKey(t, repo)
	stdin := hookCLIPrePushStdin(sha)

	gateCLIWriteWorkflow(t, workflowsDir, "gated", `gate_push = ["reviewer:pass", "tech-lead:pass"]`)
	gateCLIWriteWorkflow(t, workflowsDir, "ungated")
	gateCLIWriteEvent(t, ledgerDir, repoKey, "run-1",
		gateCLIVerdict("evt-1-aaaa", "2026-12-13T10:00:00Z", "reviewer", "pass", "wi-1", sha))

	installContextHerdr(t, contextSnapshotJSON)
	t.Setenv("HERDR_PANE_ID", "w1:p1")
	stateWith := func(workflow string) string {
		return writeContextStateFile(t, fmt.Sprintf(
			`{"by_pane_id": {"w1:p1": {"role": "coder", "workflow": %q, "run_id": "run-1", "terminal_id": "term-live-1"}}}`,
			workflow))
	}

	t.Run("gate_push enforced then satisfied", func(t *testing.T) {
		t.Setenv("PADDOCK_STATE_FILE", stateWith("gated"))
		// reviewer:pass alone is insufficient: gate_push also requires
		// tech-lead:pass, so the push is rejected with exit 3.
		code, _, stderr := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 3 {
			t.Fatalf("exit = %d, want 3\nstderr:\n%s", code, stderr)
		}
		if !strings.Contains(stderr, "tech-lead") {
			t.Fatalf("stderr %q must name the missing tech-lead requirement", stderr)
		}
		gateCLIWriteEvent(t, ledgerDir, repoKey, "run-1",
			gateCLIVerdict("evt-2-bbbb", "2026-12-13T10:01:00Z", "tech-lead", "pass", "wi-1", sha))
		code, _, stderr = hookCLICapture(t, stdin, "run", "pre-push")
		if code != 0 {
			t.Fatalf("exit = %d, want 0 after tech-lead verdict\nstderr:\n%s", code, stderr)
		}
	})

	t.Run("workflow without gate_push falls back", func(t *testing.T) {
		t.Setenv("PADDOCK_STATE_FILE", stateWith("ungated"))
		code, _, stderr := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 0 {
			t.Fatalf("exit = %d, want 0 (reviewer:pass fallback)\nstderr:\n%s", code, stderr)
		}
	})

	t.Run("unknown workflow falls back", func(t *testing.T) {
		t.Setenv("PADDOCK_STATE_FILE", stateWith("ghost"))
		code, _, stderr := hookCLICapture(t, stdin, "run", "pre-push")
		if code != 0 {
			t.Fatalf("exit = %d, want 0 (reviewer:pass fallback)\nstderr:\n%s", code, stderr)
		}
	})
}

// ---------------------------------------------------------------------------
// Bare-repository git push integration tests (task 3.2)
// ---------------------------------------------------------------------------

// hookPdkOnce builds ./cmd/pdk once per test process so bare-repo push tests
// exercise the real installed-hook -> `pdk hook run` path.
var (
	hookPdkOnce sync.Once
	hookPdkBin  string
	hookPdkErr  error
)

func hookPdkBinary(t *testing.T) string {
	t.Helper()
	hookPdkOnce.Do(func() {
		dir, err := os.MkdirTemp("", "pdk-hook-bin")
		if err != nil {
			hookPdkErr = err
			return
		}
		bin := filepath.Join(dir, "pdk")
		_, self, _, ok := runtime.Caller(0)
		if !ok {
			hookPdkErr = errors.New("runtime.Caller failed")
			return
		}
		cmd := exec.Command("go", "build", "-o", bin, "../../cmd/pdk")
		cmd.Dir = filepath.Dir(self)
		out, err := cmd.CombinedOutput()
		if err != nil {
			hookPdkErr = fmt.Errorf("go build ../../cmd/pdk: %w\n%s", err, out)
			return
		}
		hookPdkBin = bin
	})
	if hookPdkErr != nil {
		t.Fatalf("build pdk: %v", hookPdkErr)
	}
	return hookPdkBin
}

// hookBareEnvIsolated is the per-fixture root every hook/git child env points
// at, keeping ledger, state, workflows, XDG and HOME fully offline.
type hookBareEnvIsolated struct {
	stateFile    string
	ledgerDir    string
	workflowsDir string
	xdgState     string
	xdgConfig    string
	home         string
	path         string
}

func newHookBareEnvIsolated(t *testing.T, extraPathDirs ...string) *hookBareEnvIsolated {
	t.Helper()
	root := t.TempDir()
	e := &hookBareEnvIsolated{
		stateFile:    filepath.Join(root, "state", "state.json"),
		ledgerDir:    filepath.Join(root, "ledger"),
		workflowsDir: filepath.Join(root, "workflows"),
		xdgState:     filepath.Join(root, "xdg-state"),
		xdgConfig:    filepath.Join(root, "xdg-config"),
		home:         filepath.Join(root, "home"),
	}
	for _, d := range []string{filepath.Dir(e.stateFile), e.ledgerDir, e.workflowsDir, e.xdgState, e.xdgConfig, e.home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dirs := append([]string{filepath.Dir(hookPdkBinary(t))}, extraPathDirs...)
	e.path = strings.Join(append(dirs, os.Getenv("PATH")), string(os.PathListSeparator))
	return e
}

// env builds the child environment: the host env minus every variable the
// hook or git fixture can read (all HERDR_*/PADDOCK_* dropped, then the
// isolation dirs and PATH re-added explicitly), git fixture config pinned
// hermetic, and the caller's per-row overrides applied last.
func (e *hookBareEnvIsolated) env(set map[string]string) []string {
	drop := func(key string) bool {
		return key == "GIT_CONFIG_GLOBAL" || key == "GIT_CONFIG_NOSYSTEM" ||
			key == "GIT_CONFIG_COUNT" || key == "GIT_CONFIG_PARAMETERS" ||
			key == "GIT_CONFIG_SYSTEM" || key == "GIT_DIR" ||
			key == "GIT_WORK_TREE" || key == "GIT_COMMON_DIR" ||
			strings.HasPrefix(key, "GIT_CONFIG_KEY_") ||
			strings.HasPrefix(key, "GIT_CONFIG_VALUE_") ||
			strings.HasPrefix(key, "HERDR_") || strings.HasPrefix(key, "PADDOCK_") ||
			key == "XDG_STATE_HOME" || key == "XDG_CONFIG_HOME" ||
			key == "HOME" || key == "PATH"
	}
	env := make([]string, 0, len(os.Environ())+16+len(set))
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if !drop(key) {
			env = append(env, kv)
		}
	}
	env = append(env,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"HOME="+e.home,
		"XDG_STATE_HOME="+e.xdgState,
		"XDG_CONFIG_HOME="+e.xdgConfig,
		"PADDOCK_STATE_FILE="+e.stateFile,
		"PADDOCK_LEDGER_DIR="+e.ledgerDir,
		"PADDOCK_WORKFLOWS_DIR="+e.workflowsDir,
		"PATH="+e.path,
	)
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, k+"="+set[k])
	}
	return env
}

// hookBareRun executes a child process with dir as cwd and env as its entire
// environment. Non-zero exits are reported via the exit code, not fatal, so
// tests can assert hook/git failures.
func hookBareRun(t *testing.T, dir string, env []string, name string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("%s %s: %v", name, strings.Join(args, " "), err)
	}
	return exitErr.ExitCode(), stdout.String(), stderr.String()
}

func hookGit(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	code, out, errOut := hookBareRun(t, dir, env, "git", args...)
	if code != 0 {
		t.Fatalf("git %s (dir %s): exit %d\nstderr:\n%s", strings.Join(args, " "), dir, code, errOut)
	}
	return strings.TrimSpace(out)
}

// hookBareFixture is one hermetic work repo + bare remote pair.
type hookBareFixture struct {
	env    *hookBareEnvIsolated
	work   string
	remote string
}

func hookBareNewRepo(t *testing.T, objectFormat string, extraPathDirs ...string) *hookBareFixture {
	t.Helper()
	f := &hookBareFixture{env: newHookBareEnvIsolated(t, extraPathDirs...)}
	base := t.TempDir()
	f.work = filepath.Join(base, "work")
	f.remote = filepath.Join(base, "remote.git")
	env := f.env.env(nil)
	hookGit(t, base, env, "init", "--object-format="+objectFormat, f.work)
	hookGit(t, f.work, env, "config", "user.name", "Paddock Test")
	hookGit(t, f.work, env, "config", "user.email", "paddock-test@example.com")
	hookGit(t, f.work, env, "config", "commit.gpgsign", "false")
	hookGit(t, base, env, "init", "--bare", "--object-format="+objectFormat, f.remote)
	hookGit(t, f.work, env, "remote", "add", "origin", f.remote)
	hookGit(t, f.work, env, "commit", "--allow-empty", "-m", "initial")
	return f
}

func hookBareHeadSHA(t *testing.T, f *hookBareFixture) string {
	t.Helper()
	return hookGit(t, f.work, f.env.env(nil), "rev-parse", "HEAD")
}

func hookBareCommit(t *testing.T, f *hookBareFixture, msg string) {
	t.Helper()
	hookGit(t, f.work, f.env.env(nil), "commit", "--allow-empty", "-m", msg)
}

// hookBarePdk runs the compiled `pdk hook ...` binary as a child process.
func hookBarePdk(t *testing.T, f *hookBareFixture, set map[string]string, args ...string) (int, string, string) {
	t.Helper()
	full := append([]string{"hook"}, args...)
	return hookBareRun(t, f.work, f.env.env(set), hookPdkBinary(t), full...)
}

func hookBareInstall(t *testing.T, f *hookBareFixture) {
	t.Helper()
	code, stdout, stderr := hookBarePdk(t, f, nil, "install", "pre-push")
	if code != 0 {
		t.Fatalf("pdk hook install exit = %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
}

func hookBarePush(t *testing.T, f *hookBareFixture, set map[string]string, refspecs ...string) (int, string, string) {
	t.Helper()
	args := append([]string{"push", "origin"}, refspecs...)
	return hookBareRun(t, f.work, f.env.env(set), "git", args...)
}

// hookBareRefs returns the remote's advertised refs via ls-remote.
func hookBareRefs(t *testing.T, f *hookBareFixture) string {
	t.Helper()
	return hookGit(t, f.work, f.env.env(nil), "ls-remote", "origin")
}

// hookBareWriteState writes a raw state.json into the fixture's isolated
// PADDOCK_STATE_FILE path.
func hookBareWriteState(t *testing.T, f *hookBareFixture, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(f.env.stateFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.env.stateFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// hookBareVerdict writes a verdict fixture directly into the fixture's
// isolated ledger dir (provenance "verified"/"asserted" as given) so pushes
// never depend on `pdk verdict record` or --allow-asserted.
func hookBareVerdict(t *testing.T, f *hookBareFixture, eventID, runID, role, sha, provenance string) {
	t.Helper()
	repoKey, err := paddock.ResolveRepoKey(context.Background(), f.work)
	if err != nil {
		t.Fatalf("ResolveRepoKey(%q): %v", f.work, err)
	}
	ev := gateCLIVerdict(eventID, "2026-12-13T10:00:00Z", role, "pass", "wi-1", sha)
	ev.RunID = runID
	ev.Provenance = provenance
	gateCLIWriteEvent(t, f.env.ledgerDir, repoKey, runID, ev)
}

// hookBareFailHerdr writes a `herdr` shim that logs invocations and always
// exits 1, simulating a snapshot outage. Returns the shim dir for PATH.
func hookBareFailHerdr(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "herdr.log")
	script := "#!/bin/sh\n" +
		"echo \"herdr $*\" >> '" + logPath + "'\n" +
		"echo \"fake herdr: snapshot unavailable\" >&2\n" +
		"exit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "herdr"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

const hookBareAnchoredState = `{"by_pane_id": {"w1:p1": {"role": "coder", "run_id": "run-1", "terminal_id": "term-live-1"}}}`

func TestHookBareRepoLifecycle(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			f := hookBareNewRepo(t, format)

			code, stdout, stderr := hookBarePdk(t, f, nil, "install", "pre-push")
			if code != 0 {
				t.Fatalf("install exit = %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if !strings.Contains(stdout, "installed pre-push hook:") {
				t.Fatalf("install output = %q", stdout)
			}
			hookPath := filepath.Join(f.work, ".git", "hooks", "pre-push")
			info, err := os.Stat(hookPath)
			if err != nil {
				t.Fatalf("installed hook missing: %v", err)
			}
			if info.Mode().Perm() != 0o755 {
				t.Fatalf("hook mode = %o, want 0755", info.Mode().Perm())
			}
			data, err := os.ReadFile(hookPath)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), paddock.HookPrePushMarker) {
				t.Fatalf("hook missing paddock marker:\n%s", data)
			}

			code, stdout, stderr = hookBarePdk(t, f, nil, "status", "pre-push")
			if code != 0 {
				t.Fatalf("status exit = %d\nstderr:\n%s", code, stderr)
			}
			for _, want := range []string{"status=installed", "managed=true", "executable=true"} {
				if !strings.Contains(stdout, want) {
					t.Fatalf("status output missing %q:\n%s", want, stdout)
				}
			}

			code, stdout, stderr = hookBarePdk(t, f, nil, "status", "--json", "pre-push")
			if code != 0 {
				t.Fatalf("status --json exit = %d\nstderr:\n%s", code, stderr)
			}
			var st map[string]any
			if err := json.Unmarshal([]byte(stdout), &st); err != nil {
				t.Fatalf("status --json is not JSON: %v\n%s", err, stdout)
			}
			for k, want := range map[string]any{
				"hook": "pre-push", "status": "installed", "managed": true, "executable": true,
			} {
				if st[k] != want {
					t.Fatalf("status --json[%q] = %v, want %v\n%s", k, st[k], want, stdout)
				}
			}
			if st["path"] != hookPath {
				t.Fatalf("status --json path = %v, want %s", st["path"], hookPath)
			}

			code, _, stderr = hookBarePdk(t, f, nil, "install", "pre-push")
			if code != 0 {
				t.Fatalf("re-install exit = %d, want idempotent 0\nstderr:\n%s", code, stderr)
			}

			code, stdout, stderr = hookBarePdk(t, f, nil, "uninstall", "pre-push")
			if code != 0 {
				t.Fatalf("uninstall exit = %d\nstderr:\n%s", code, stderr)
			}
			if !strings.Contains(stdout, "uninstalled") {
				t.Fatalf("uninstall output = %q", stdout)
			}

			code, stdout, _ = hookBarePdk(t, f, nil, "status", "pre-push")
			if code != 0 || !strings.Contains(stdout, "status=not_installed") {
				t.Fatalf("status after uninstall exit=%d output=%q", code, stdout)
			}
		})
	}
}

func TestHookBareRepoHookConflicts(t *testing.T) {
	for _, kind := range []string{"file", "symlink", "dir"} {
		t.Run(kind, func(t *testing.T) {
			f := hookBareNewRepo(t, "sha1")
			hooksDir := filepath.Join(f.work, ".git", "hooks")
			if err := os.MkdirAll(hooksDir, 0o755); err != nil {
				t.Fatal(err)
			}
			hookPath := filepath.Join(hooksDir, "pre-push")
			target := filepath.Join(t.TempDir(), "user-hook.sh")
			if err := os.WriteFile(target, []byte("#!/bin/sh\necho user-hook\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "file":
				if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho user-hook\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Symlink(target, hookPath); err != nil {
					t.Fatal(err)
				}
			case "dir":
				if err := os.MkdirAll(hookPath, 0o755); err != nil {
					t.Fatal(err)
				}
			}

			code, _, stderr := hookBarePdk(t, f, nil, "install", "pre-push")
			if code != 1 {
				t.Fatalf("install exit = %d, want 1\nstderr:\n%s", code, stderr)
			}
			if !strings.Contains(stderr, hookPath) {
				t.Fatalf("install stderr %q must name hook path %s", stderr, hookPath)
			}
			code, stdout, _ := hookBarePdk(t, f, nil, "status", "pre-push")
			if code != 0 || !strings.Contains(stdout, "status=other") {
				t.Fatalf("status exit=%d output=%q, want other", code, stdout)
			}
			code, _, stderr = hookBarePdk(t, f, nil, "uninstall", "pre-push")
			if code != 1 {
				t.Fatalf("uninstall exit = %d, want 1\nstderr:\n%s", code, stderr)
			}
			if _, err := os.Lstat(hookPath); err != nil {
				t.Fatalf("non-paddock hook was removed: %v", err)
			}
		})
	}

	t.Run("core.hooksPath absolute", func(t *testing.T) {
		f := hookBareNewRepo(t, "sha1")
		custom := filepath.Join(t.TempDir(), "custom-hooks")
		hookGit(t, f.work, f.env.env(nil), "config", "core.hooksPath", custom)

		code, _, stderr := hookBarePdk(t, f, nil, "install", "pre-push")
		if code != 0 {
			t.Fatalf("install exit = %d\nstderr:\n%s", code, stderr)
		}
		hookPath := filepath.Join(custom, "pre-push")
		if info, err := os.Stat(hookPath); err != nil || info.Mode().Perm() != 0o755 {
			t.Fatalf("hook at %s missing or wrong mode: %v", hookPath, err)
		}
		code, stdout, _ := hookBarePdk(t, f, nil, "status", "--json", "pre-push")
		if code != 0 {
			t.Fatalf("status --json exit = %d", code)
		}
		var st map[string]any
		if err := json.Unmarshal([]byte(stdout), &st); err != nil {
			t.Fatalf("status --json is not JSON: %v\n%s", err, stdout)
		}
		if st["path"] != hookPath {
			t.Fatalf("status path = %v, want %s", st["path"], hookPath)
		}
		code, _, stderr = hookBarePdk(t, f, nil, "uninstall", "pre-push")
		if code != 0 {
			t.Fatalf("uninstall exit = %d\nstderr:\n%s", code, stderr)
		}
		if _, err := os.Stat(hookPath); !os.IsNotExist(err) {
			t.Fatalf("hook still exists after uninstall: %v", err)
		}
	})

	t.Run("core.hooksPath relative", func(t *testing.T) {
		f := hookBareNewRepo(t, "sha1")
		hookGit(t, f.work, f.env.env(nil), "config", "core.hooksPath", ".githooks")

		code, _, stderr := hookBarePdk(t, f, nil, "install", "pre-push")
		if code != 0 {
			t.Fatalf("install exit = %d\nstderr:\n%s", code, stderr)
		}
		hookPath := filepath.Join(f.work, ".githooks", "pre-push")
		if _, err := os.Stat(hookPath); err != nil {
			t.Fatalf("relative core.hooksPath hook missing at %s: %v", hookPath, err)
		}
		code, _, stderr = hookBarePdk(t, f, nil, "uninstall", "pre-push")
		if code != 0 {
			t.Fatalf("uninstall exit = %d\nstderr:\n%s", code, stderr)
		}
	})
}

func TestHookBareRepoPassThrough(t *testing.T) {
	rows := []struct {
		name  string
		set   map[string]string
		state string // "" leaves the state file absent
	}{
		{"outside herdr", map[string]string{"HERDR_PANE_ID": "w1:p1"}, ""},
		{"empty pane id", map[string]string{"HERDR_ENV": "1", "HERDR_PANE_ID": ""}, ""},
		{"untracked pane by_agent_name only", map[string]string{"HERDR_ENV": "1", "HERDR_PANE_ID": "w1:p9"},
			`{"by_agent_name": {"coder-1": {"role": "coder"}}}`},
		{"untracked pane missing state file", map[string]string{"HERDR_ENV": "1", "HERDR_PANE_ID": "w1:p9"}, ""},
		{"tracked pane empty run_id", map[string]string{"HERDR_ENV": "1", "HERDR_PANE_ID": "w1:p1"},
			`{"by_pane_id": {"w1:p1": {"role": "reviewer", "purpose": "human"}}}`},
	}
	for _, format := range []string{"sha1", "sha256"} {
		for _, row := range rows {
			t.Run(format+"/"+row.name, func(t *testing.T) {
				shimDir := writeFakeHerdrSnapshot(t, contextSnapshotJSON)
				f := hookBareNewRepo(t, format, shimDir)
				hookBareInstall(t, f)
				if row.state != "" {
					hookBareWriteState(t, f, row.state)
				}

				code, _, stderr := hookBarePush(t, f, row.set, "HEAD:refs/heads/topic")
				if code != 0 {
					t.Fatalf("push exit = %d, want 0 pass-through\nstderr:\n%s", code, stderr)
				}
				refs := hookBareRefs(t, f)
				if !strings.Contains(refs, "refs/heads/topic") {
					t.Fatalf("remote missing refs/heads/topic:\n%s", refs)
				}
				// Pass-through rows must not consult the live snapshot.
				if log := fakeHerdrLog(t, shimDir); log != "" {
					t.Fatalf("pass-through must not fetch snapshot, herdr log:\n%s", log)
				}
			})
		}
	}
}

func TestHookBareRepoFailClosed(t *testing.T) {
	rows := []struct {
		name     string
		snapshot string // "" means the herdr shim fails every call
		state    string
		extraSet map[string]string
	}{
		{"stale terminal_id anchor", contextSnapshotJSON,
			`{"by_pane_id": {"w1:p1": {"role": "coder", "run_id": "run-1", "terminal_id": "term-old"}}}`, nil},
		{"missing anchor after SetRole", contextSnapshotJSON,
			`{"by_pane_id": {"w1:p1": {"role": "reviewer", "run_id": "run-1", "wi_id": "wi-1"}}}`, nil},
		{"snapshot failure", "", hookBareAnchoredState, nil},
		{"run_id mismatch", contextSnapshotJSON, hookBareAnchoredState,
			map[string]string{"PADDOCK_RUN_ID": "run-2"}},
		{"pane absent from snapshot", contextSnapshotNoPaneJSON, hookBareAnchoredState, nil},
	}
	for _, format := range []string{"sha1", "sha256"} {
		for _, row := range rows {
			t.Run(format+"/"+row.name, func(t *testing.T) {
				var shimDir string
				if row.snapshot == "" {
					shimDir = hookBareFailHerdr(t)
				} else {
					shimDir = writeFakeHerdrSnapshot(t, row.snapshot)
				}
				f := hookBareNewRepo(t, format, shimDir)
				hookBareInstall(t, f)
				hookBareWriteState(t, f, row.state)

				set := map[string]string{"HERDR_ENV": "1", "HERDR_PANE_ID": "w1:p1"}
				for k, v := range row.extraSet {
					set[k] = v
				}
				code, _, stderr := hookBarePush(t, f, set, "HEAD:refs/heads/topic")
				if code == 0 {
					t.Fatalf("push exit = 0, want non-zero fail-closed\nstderr:\n%s", stderr)
				}
				if refs := hookBareRefs(t, f); strings.Contains(refs, "refs/heads/") {
					t.Fatalf("remote must stay empty after fail-closed push:\n%s", refs)
				}
				if stderr == "" {
					t.Fatal("expected hook/git diagnostics on stderr")
				}
			})
		}
	}
}

func TestHookBareRepoActiveRunGate(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format+"/blocked without verified verdict", func(t *testing.T) {
			f := hookBareNewRepo(t, format)
			hookBareInstall(t, f)
			sha := hookBareHeadSHA(t, f)

			code, _, stderr := hookBarePush(t, f,
				map[string]string{"PADDOCK_RUN_ID": "run-1"}, "HEAD:refs/heads/topic")
			if code == 0 {
				t.Fatalf("push exit = 0, want gate failure\nstderr:\n%s", stderr)
			}
			if !strings.Contains(stderr, "gate check FAILED") {
				t.Fatalf("stderr %q must report gate failure for %s", stderr, sha)
			}
			if refs := hookBareRefs(t, f); strings.Contains(refs, "refs/heads/") {
				t.Fatalf("remote must stay empty:\n%s", refs)
			}
		})

		t.Run(format+"/asserted-only verdict rejected", func(t *testing.T) {
			f := hookBareNewRepo(t, format)
			hookBareInstall(t, f)
			sha := hookBareHeadSHA(t, f)
			hookBareVerdict(t, f, "evt-asserted-1", "run-1", "reviewer", sha, "asserted")

			code, _, stderr := hookBarePush(t, f,
				map[string]string{"PADDOCK_RUN_ID": "run-1"}, "HEAD:refs/heads/topic")
			if code == 0 {
				t.Fatalf("push exit = 0, want asserted-only rejection\nstderr:\n%s", stderr)
			}
			if refs := hookBareRefs(t, f); strings.Contains(refs, "refs/heads/") {
				t.Fatalf("remote must stay empty:\n%s", refs)
			}
		})

		t.Run(format+"/verified fleet pass on tip with unreviewed ancestor", func(t *testing.T) {
			f := hookBareNewRepo(t, format)
			hookBareInstall(t, f)
			// Second commit: tip is reviewed, the initial commit is not —
			// only the pushed tip SHA is gate-evaluated.
			hookBareCommit(t, f, "second")
			sha := hookBareHeadSHA(t, f)
			hookBareVerdict(t, f, "evt-verified-1", "run-1", "reviewer", sha, "verified")

			code, _, stderr := hookBarePush(t, f,
				map[string]string{"PADDOCK_RUN_ID": "run-1"}, "HEAD:refs/heads/topic")
			if code != 0 {
				t.Fatalf("push exit = %d, want 0\nstderr:\n%s", code, stderr)
			}
			if refs := hookBareRefs(t, f); !strings.Contains(refs, "refs/heads/topic") {
				t.Fatalf("remote missing refs/heads/topic:\n%s", refs)
			}
		})
	}
}

func TestHookBareRepoBranchDeletion(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			f := hookBareNewRepo(t, format)
			hookBareInstall(t, f)

			// Seed the remote branch with a pass-through push (no active run).
			code, _, stderr := hookBarePush(t, f, nil, "HEAD:refs/heads/topic")
			if code != 0 {
				t.Fatalf("seed push exit = %d\nstderr:\n%s", code, stderr)
			}
			if refs := hookBareRefs(t, f); !strings.Contains(refs, "refs/heads/topic") {
				t.Fatalf("seed push did not create refs/heads/topic:\n%s", refs)
			}

			// With an active run and no verdicts, deleting the branch must
			// still succeed: the all-zero local SHA is skipped before gate
			// evaluation (40 zeros for SHA-1, 64 for SHA-256).
			code, _, stderr = hookBarePush(t, f,
				map[string]string{"PADDOCK_RUN_ID": "run-1"}, ":refs/heads/topic")
			if code != 0 {
				t.Fatalf("delete push exit = %d, want 0\nstderr:\n%s", code, stderr)
			}
			if refs := hookBareRefs(t, f); strings.Contains(refs, "refs/heads/topic") {
				t.Fatalf("refs/heads/topic still present after delete:\n%s", refs)
			}
		})
	}
}

func TestHookBareRepoWorkflowGate(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format+"/gate_push enforced then satisfied", func(t *testing.T) {
			shimDir := writeFakeHerdrSnapshot(t, contextSnapshotJSON)
			f := hookBareNewRepo(t, format, shimDir)
			hookBareInstall(t, f)
			gateCLIWriteWorkflow(t, f.env.workflowsDir, "gated",
				`gate_push = ["reviewer:pass", "tech-lead:pass"]`)
			hookBareWriteState(t, f,
				`{"by_pane_id": {"w1:p1": {"role": "coder", "workflow": "gated", "run_id": "run-1", "terminal_id": "term-live-1"}}}`)
			sha := hookBareHeadSHA(t, f)
			hookBareVerdict(t, f, "evt-rev-1", "run-1", "reviewer", sha, "verified")

			set := map[string]string{"HERDR_ENV": "1", "HERDR_PANE_ID": "w1:p1"}
			// reviewer:pass alone cannot satisfy gate_push: tech-lead is
			// also required, so the push aborts and the remote stays empty.
			code, _, stderr := hookBarePush(t, f, set, "HEAD:refs/heads/topic")
			if code == 0 {
				t.Fatalf("push exit = 0, want gate_push enforcement\nstderr:\n%s", stderr)
			}
			if refs := hookBareRefs(t, f); strings.Contains(refs, "refs/heads/") {
				t.Fatalf("remote must stay empty:\n%s", refs)
			}

			hookBareVerdict(t, f, "evt-tech-1", "run-1", "tech-lead", sha, "verified")
			code, _, stderr = hookBarePush(t, f, set, "HEAD:refs/heads/topic")
			if code != 0 {
				t.Fatalf("push exit = %d after tech-lead verdict, want 0\nstderr:\n%s", code, stderr)
			}
			if refs := hookBareRefs(t, f); !strings.Contains(refs, "refs/heads/topic") {
				t.Fatalf("remote missing refs/heads/topic:\n%s", refs)
			}
		})

		t.Run(format+"/fallback reviewer pass", func(t *testing.T) {
			shimDir := writeFakeHerdrSnapshot(t, contextSnapshotJSON)
			f := hookBareNewRepo(t, format, shimDir)
			hookBareInstall(t, f)
			// "ungated" exists but declares no gate_push; "ghost" is absent
			// entirely. Both must fall back to the default reviewer:pass.
			gateCLIWriteWorkflow(t, f.env.workflowsDir, "ungated")
			sha := hookBareHeadSHA(t, f)
			hookBareVerdict(t, f, "evt-rev-1", "run-1", "reviewer", sha, "verified")
			set := map[string]string{"HERDR_ENV": "1", "HERDR_PANE_ID": "w1:p1"}

			for i, workflow := range []string{"ungated", "ghost"} {
				hookBareWriteState(t, f, fmt.Sprintf(
					`{"by_pane_id": {"w1:p1": {"role": "coder", "workflow": %q, "run_id": "run-1", "terminal_id": "term-live-1"}}}`,
					workflow))
				branch := fmt.Sprintf("refs/heads/wf-%d", i)
				code, _, stderr := hookBarePush(t, f, set, "HEAD:"+branch)
				if code != 0 {
					t.Fatalf("workflow %q push exit = %d, want 0 fallback\nstderr:\n%s", workflow, code, stderr)
				}
			}
			refs := hookBareRefs(t, f)
			for _, want := range []string{"refs/heads/wf-0", "refs/heads/wf-1"} {
				if !strings.Contains(refs, want) {
					t.Fatalf("remote missing %s:\n%s", want, refs)
				}
			}
		})
	}
}

func TestHookBareRepoMultiRef(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			f := hookBareNewRepo(t, format)
			hookBareInstall(t, f)

			// Two commits on separate branches: only the first is reviewed.
			shaA := hookBareHeadSHA(t, f)
			hookGit(t, f.work, f.env.env(nil), "branch", "reviewed", shaA)
			hookBareCommit(t, f, "second")
			shaB := hookBareHeadSHA(t, f)
			hookGit(t, f.work, f.env.env(nil), "branch", "unreviewed", shaB)
			hookBareVerdict(t, f, "evt-verified-1", "run-1", "reviewer", shaA, "verified")

			// One push carrying both refs: shaA passes, shaB fails, so the
			// whole push must abort and neither ref may land on the remote.
			code, _, stderr := hookBarePush(t, f,
				map[string]string{"PADDOCK_RUN_ID": "run-1"}, "reviewed", "unreviewed")
			if code == 0 {
				t.Fatalf("push exit = 0, want multi-ref abort\nstderr:\n%s", stderr)
			}
			if !strings.Contains(stderr, "gate check FAILED") {
				t.Fatalf("stderr %q must report gate failure", stderr)
			}
			if !strings.Contains(stderr, "unreviewed") {
				t.Fatalf("stderr %q must name the failing ref", stderr)
			}
			if refs := hookBareRefs(t, f); strings.Contains(refs, "refs/heads/") {
				t.Fatalf("remote must stay empty after aborted multi-ref push:\n%s", refs)
			}
		})
	}
}

func TestHookBareRepoAnnotatedTag(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			f := hookBareNewRepo(t, format)
			hookBareInstall(t, f)
			env := f.env.env(nil)
			set := map[string]string{"PADDOCK_RUN_ID": "run-1"}

			// The reviewed initial commit gets an annotated tag; git feeds
			// the hook the tag OBJECT id as the local SHA on pre-push stdin,
			// which must be peeled to the commit before the gate runs.
			shaA := hookBareHeadSHA(t, f)
			hookGit(t, f.work, env, "tag", "-a", "v-good", "-m", "release", shaA)
			hookBareVerdict(t, f, "evt-tag-1", "run-1", "reviewer", shaA, "verified")

			code, _, stderr := hookBarePush(t, f, set, "refs/tags/v-good")
			if code != 0 {
				t.Fatalf("reviewed tag push exit = %d, want 0\nstderr:\n%s", code, stderr)
			}
			if refs := hookBareRefs(t, f); !strings.Contains(refs, "refs/tags/v-good") {
				t.Fatalf("remote missing refs/tags/v-good:\n%s", refs)
			}

			// A second, unreviewed commit gets its own annotated tag: the
			// peeled commit has no verdict, so the push must abort.
			hookBareCommit(t, f, "unreviewed")
			shaB := hookBareHeadSHA(t, f)
			hookGit(t, f.work, env, "tag", "-a", "v-bad", "-m", "release", shaB)

			code, _, stderr = hookBarePush(t, f, set, "refs/tags/v-bad")
			if code == 0 {
				t.Fatalf("unreviewed tag push exit = 0, want gate failure\nstderr:\n%s", stderr)
			}
			if !strings.Contains(stderr, "gate check FAILED") {
				t.Fatalf("stderr %q must report gate failure", stderr)
			}
			refs := hookBareRefs(t, f)
			if !strings.Contains(refs, "refs/tags/v-good") {
				t.Fatalf("reviewed tag lost after blocked push:\n%s", refs)
			}
			if strings.Contains(refs, "refs/tags/v-bad") {
				t.Fatalf("unreviewed tag reached remote:\n%s", refs)
			}
		})
	}
}
