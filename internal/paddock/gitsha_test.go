package paddock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeCommitSHAResolves(t *testing.T) {
	ctx := context.Background()
	for _, objectFormat := range []string{"sha1", "sha256"} {
		t.Run(objectFormat, func(t *testing.T) {
			repo := initTestGitRepo(t, objectFormat)
			wantLen := 40
			if objectFormat == "sha256" {
				wantLen = 64
			}
			full := gitRun(t, repo, "rev-parse", "HEAD")
			if len(full) != wantLen {
				t.Fatalf("fixture HEAD SHA %q has length %d, want %d", full, len(full), wantLen)
			}

			for _, in := range []string{"HEAD", full[:12], full} {
				got, err := NormalizeCommitSHA(ctx, repo, in)
				if err != nil {
					t.Fatalf("NormalizeCommitSHA(%q) failed: %v", in, err)
				}
				if got != full {
					t.Fatalf("NormalizeCommitSHA(%q) = %q, want %q", in, got, full)
				}
			}
		})
	}
}

func TestNormalizeCommitSHAResolvesFromSubdir(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	sub := filepath.Join(repo, "sub", "dir")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	full := gitRun(t, repo, "rev-parse", "HEAD")
	got, err := NormalizeCommitSHA(context.Background(), sub, "HEAD")
	if err != nil {
		t.Fatalf("NormalizeCommitSHA from subdir failed: %v", err)
	}
	if got != full {
		t.Fatalf("NormalizeCommitSHA(subdir) = %q, want %q", got, full)
	}
}

func TestNormalizeCommitSHARejectsInvalidInput(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()

	// Option-like and empty inputs must be rejected before any git call.
	stubRunCmd(t, func(context.Context, string, ...string) ([]byte, error) {
		t.Error("runCmd called for input that must be rejected up front")
		return nil, errors.New("unexpected runCmd call")
	})
	for _, in := range []string{"", "--all", "-foo", "-"} {
		if _, err := NormalizeCommitSHA(ctx, repo, in); err == nil {
			t.Fatalf("NormalizeCommitSHA(%q) succeeded, want error", in)
		}
	}
}

func TestNormalizeCommitSHARejectsNonCommitObjects(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()

	tree := gitRun(t, repo, "rev-parse", "HEAD^{tree}")
	blob := gitRun(t, repo, "rev-parse", "HEAD:README.md")
	for _, in := range []string{tree, blob, "no-such-ref", strings.Repeat("0", 40)} {
		if _, err := NormalizeCommitSHA(ctx, repo, in); err == nil {
			t.Fatalf("NormalizeCommitSHA(%q) succeeded, want error", in)
		}
	}
}

func TestNormalizeCommitSHARejectsNonGitDir(t *testing.T) {
	dir := t.TempDir()
	if _, err := NormalizeCommitSHA(context.Background(), dir, "HEAD"); err == nil {
		t.Fatal("NormalizeCommitSHA succeeded outside a git repository")
	}
}
