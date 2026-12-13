package paddock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// HookPrePush is the only git hook name pdk manages.
	HookPrePush = "pre-push"
	// HookPrePushMarker is the sentinel line identifying a paddock-managed
	// hook script. It must appear as a whole line in the hook file.
	HookPrePushMarker = "# paddock-managed-hook: " + HookPrePush
)

// HookStatus reports the on-disk state of a managed hook for
// `pdk hook status --json`.
type HookStatus struct {
	Hook       string `json:"hook"`
	Path       string `json:"path"`
	Status     string `json:"status"` // "installed" | "not_installed" | "other"
	Managed    bool   `json:"managed"`
	Executable bool   `json:"executable"`
}

// ResolveHooksDir returns the hooks directory git itself uses for the
// repository containing cwd, via `git rev-parse --git-path hooks`. This
// honors the default .git/hooks, linked worktrees (which share the common
// dir's hooks), and relative or absolute core.hooksPath. A relative result
// is resolved against cwd because git emits it relative to the -C directory.
func ResolveHooksDir(ctx context.Context, cwd string) (string, error) {
	if cwd == "" {
		cwd = "."
	}
	out, err := runCmd(ctx, "git", "-C", cwd, "rev-parse", "--git-path", "hooks")
	if err != nil {
		return "", fmt.Errorf("resolve git hooks dir for %s: %w", cwd, err)
	}
	// Trim only the line ending git appends: a core.hooksPath value may
	// legitimately begin or end with whitespace, which TrimSpace would eat.
	raw := strings.TrimSuffix(strings.TrimSuffix(string(out), "\n"), "\r")
	if raw == "" {
		return "", fmt.Errorf("git rev-parse --git-path hooks for %s returned an empty path", cwd)
	}
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw), nil
	}
	return filepath.Clean(filepath.Join(cwd, raw)), nil
}

// InstallHook installs the paddock-managed hook script for hookName into the
// repository's hooks directory, creating the directory if needed. It refuses
// to overwrite anything that is not already a paddock-managed regular file —
// a non-paddock file, symlink, or directory is left untouched. The script is
// written atomically with 0o755 permissions so git can execute it.
func InstallHook(ctx context.Context, cwd, hookName string) error {
	hookPath, err := hookManageHookPath(ctx, cwd, hookName)
	if err != nil {
		return err
	}
	info, err := os.Lstat(hookPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect hook %s: %w", hookPath, err)
		}
	} else {
		managed, rerr := hookManageIsManagedFile(hookPath, info)
		if rerr != nil {
			return rerr
		}
		if !managed {
			return fmt.Errorf("refusing to overwrite non-paddock hook %s", hookPath)
		}
	}
	hooksDir := filepath.Dir(hookPath)
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		return fmt.Errorf("create hooks dir %s: %w", hooksDir, err)
	}
	return hookManageWriteExecutableAtomic(hooksDir, hookPath, []byte(hookManageScript(hookName)))
}

// UninstallHook removes the paddock-managed hook script for hookName. It
// refuses with an error naming hookPath when the hook is missing or is not a
// paddock-managed regular file (non-paddock file, symlink, or directory),
// leaving anything else untouched.
func UninstallHook(ctx context.Context, cwd, hookName string) error {
	hookPath, err := hookManageHookPath(ctx, cwd, hookName)
	if err != nil {
		return err
	}
	info, err := os.Lstat(hookPath)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot uninstall %s: hook does not exist", hookPath)
	}
	if err != nil {
		return fmt.Errorf("inspect hook %s: %w", hookPath, err)
	}
	managed, rerr := hookManageIsManagedFile(hookPath, info)
	if rerr != nil {
		return rerr
	}
	if !managed {
		return fmt.Errorf("refusing to remove non-paddock hook %s", hookPath)
	}
	if err := os.Remove(hookPath); err != nil {
		return fmt.Errorf("remove hook %s: %w", hookPath, err)
	}
	return nil
}

// GetHookStatus reports whether the hook for hookName is absent
// ("not_installed"), a paddock-managed file ("installed"), or anything else
// ("other": a non-paddock file, symlink, or directory).
func GetHookStatus(ctx context.Context, cwd, hookName string) (HookStatus, error) {
	hookPath, err := hookManageHookPath(ctx, cwd, hookName)
	if err != nil {
		return HookStatus{}, err
	}
	st := HookStatus{Hook: hookName, Path: hookPath, Status: "not_installed"}
	info, err := os.Lstat(hookPath)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return HookStatus{}, fmt.Errorf("inspect hook %s: %w", hookPath, err)
	}
	st.Executable = info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
	managed, rerr := hookManageIsManagedFile(hookPath, info)
	if rerr != nil {
		return HookStatus{}, rerr
	}
	if managed {
		st.Status = "installed"
		st.Managed = true
	} else {
		st.Status = "other"
	}
	return st, nil
}

// hookManageHookPath validates hookName and resolves the hook file path via
// ResolveHooksDir; the hooks directory is filepath.Dir of the result.
func hookManageHookPath(ctx context.Context, cwd, hookName string) (string, error) {
	if hookName != HookPrePush {
		return "", fmt.Errorf("%w: unsupported hook name %q (supported: %s)", ErrInvalidInput, hookName, HookPrePush)
	}
	hooksDir, err := ResolveHooksDir(ctx, cwd)
	if err != nil {
		return "", err
	}
	return filepath.Join(hooksDir, hookName), nil
}

// hookManageScript returns the hook script installed for hookName: a thin
// exec into `pdk hook run`, marked with the paddock sentinel line.
func hookManageScript(hookName string) string {
	return "#!/bin/sh\n" +
		HookPrePushMarker + "\n" +
		"exec pdk hook run " + hookName + " -- \"$@\"\n"
}

// hookManageIsManagedFile reports whether the Lstat'd path is a regular file
// containing HookPrePushMarker on its own line. Symlinks, directories, and
// other non-regular files are never managed; os.Lstat classifies the path
// itself rather than following a symlink to its target.
func hookManageIsManagedFile(path string, info os.FileInfo) (bool, error) {
	if !info.Mode().IsRegular() {
		return false, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("read hook %s: %w", path, err)
	}
	return hookManageHasMarker(data), nil
}

// hookManageHasMarker reports whether data contains HookPrePushMarker as a
// whole line (a trailing \r is tolerated for CRLF files). The marker inside
// a longer line or comment does not count.
func hookManageHasMarker(data []byte) bool {
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSuffix(line, "\r") == HookPrePushMarker {
			return true
		}
	}
	return false
}

// hookManageWriteExecutableAtomic writes data to path via a temp file in dir
// renamed into place, chmod'ed to 0o755 before the rename so the result is
// executable by git. state.go's writeFileAtomic cannot be reused: its temp
// files are 0o600, which git refuses to execute as a hook.
func hookManageWriteExecutableAtomic(dir, path string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".paddock-hook-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp hook file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) // no-op once renamed into place
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp hook file: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		tmp.Close()
		return fmt.Errorf("chmod temp hook file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp hook file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace hook %s: %w", path, err)
	}
	return nil
}
