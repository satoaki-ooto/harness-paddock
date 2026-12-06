package paddock

import (
	"context"
	"errors"
	"testing"
)

func stubRunCmd(t *testing.T, fn func(ctx context.Context, name string, args ...string) ([]byte, error)) {
	t.Helper()
	orig := runCmd
	runCmd = fn
	t.Cleanup(func() { runCmd = orig })
}

// stubFetchSnapshot replaces fetchSnapshot with a stub returning *snap.
// Passing nil makes any call fail the test, for paths that must not fetch.
func stubFetchSnapshot(t *testing.T, snap *Snapshot) {
	t.Helper()
	orig := fetchSnapshot
	fetchSnapshot = func(context.Context) (Snapshot, error) {
		if snap == nil {
			t.Error("fetchSnapshot called unexpectedly")
			return Snapshot{}, errors.New("unexpected fetchSnapshot call")
		}
		return *snap, nil
	}
	t.Cleanup(func() { fetchSnapshot = orig })
}

func strPtr(s string) *string {
	return &s
}
