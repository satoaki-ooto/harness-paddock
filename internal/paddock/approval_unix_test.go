//go:build unix

package paddock

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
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
