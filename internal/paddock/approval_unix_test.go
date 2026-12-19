//go:build unix

package paddock

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestApprovalUnixOwnerOnlyPermissions verifies Paddock-created approval
// directories are 0700 and event files are 0600 even under umask 000, and
// that pre-existing directories are not re-moded. Umask is process-global,
// so this test must not call t.Parallel().
func TestApprovalUnixOwnerOnlyPermissions(t *testing.T) {
	old := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(old) })

	root := filepath.Join(t.TempDir(), "ledger")
	stored, err := WriteApproval(root, approvalTestEvent())
	if err != nil {
		t.Fatalf("WriteApproval failed: %v", err)
	}

	for _, dir := range []string{
		filepath.Join(root, "approvals"),
		filepath.Join(root, "approvals", "events"),
	} {
		fi, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat %s: %v", dir, err)
		}
		if perm := fi.Mode().Perm(); perm != 0o700 {
			t.Fatalf("%s mode = %o, want 700", dir, perm)
		}
	}

	path := filepath.Join(root, "approvals", "events",
		strings.TrimPrefix(stored.EventID, "apv-")+".json")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("%s mode = %o, want 600", path, perm)
	}

	// Pre-existing directories keep their mode; only what Paddock creates
	// is guaranteed owner-only.
	root2 := filepath.Join(t.TempDir(), "ledger2")
	preExisting := filepath.Join(root2, "approvals", "events")
	if err := os.MkdirAll(preExisting, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteApproval(root2, approvalTestEvent()); err != nil {
		t.Fatalf("WriteApproval failed: %v", err)
	}
	fi, err = os.Stat(preExisting)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o755 {
		t.Fatalf("pre-existing dir mode = %o, want unchanged 755", perm)
	}
}

// TestApprovalUnixLoadApprovalsRejectsNonRegular verifies the loader rejects
// .json entries that are not regular files before opening them: a FIFO must
// error promptly instead of blocking inside os.ReadFile, a symlink to a
// directory must error instead of slipping past the subdirectory skip, and
// an over-cap regular file must error on size before being read.
func TestApprovalUnixLoadApprovalsRejectsNonRegular(t *testing.T) {
	t.Run("fifo errors promptly", func(t *testing.T) {
		root := t.TempDir()
		dir := approvalTestEventsDir(t, root)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(filepath.Join(dir, "1-aaaaaaaaaaaaaaaa.json"), 0o600); err != nil {
			t.Fatalf("mkfifo: %v", err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := LoadApprovals(root)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("LoadApprovals succeeded on a FIFO, want error")
			}
			if !strings.Contains(err.Error(), "not a regular file") {
				t.Fatalf("error %q does not report a non-regular file", err.Error())
			}
		case <-time.After(10 * time.Second):
			t.Fatal("LoadApprovals hung on a FIFO .json entry")
		}
	})

	t.Run("symlink to directory errors", func(t *testing.T) {
		root := t.TempDir()
		dir := approvalTestEventsDir(t, root)
		target := filepath.Join(dir, "realdir")
		if err := os.MkdirAll(target, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "1-bbbbbbbbbbbbbbbb.json")); err != nil {
			t.Fatal(err)
		}
		_, err := LoadApprovals(root)
		if err == nil {
			t.Fatal("LoadApprovals succeeded on a symlinked directory, want error")
		}
		if !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("error %q does not report a non-regular file", err.Error())
		}
	})

	t.Run("oversize file errors on size", func(t *testing.T) {
		root := t.TempDir()
		dir := approvalTestEventsDir(t, root)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		big := filepath.Join(dir, "1-cccccccccccccccc.json")
		if err := os.WriteFile(big, make([]byte, approvalMaxPayloadBytes+1), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadApprovals(root)
		if err == nil {
			t.Fatal("LoadApprovals succeeded on an oversized file, want error")
		}
		if !strings.Contains(err.Error(), "exceeds 65536 bytes") {
			t.Fatalf("error %q does not report the size cap", err.Error())
		}
		if strings.Contains(err.Error(), "invalid payload") {
			t.Fatalf("error %q came from payload decoding, not the pre-read size guard", err.Error())
		}
	})
}
