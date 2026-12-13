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

// gitshaSecondCommit adds one more commit and returns (first, second) full
// SHAs so tests can build same-prefix ref/branch fixtures.
func gitshaSecondCommit(t *testing.T, repo string) (string, string) {
	t.Helper()
	c1 := gitRun(t, repo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(repo, "second.txt"), []byte("second\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", "second.txt")
	gitRun(t, repo, "commit", "-m", "second commit")
	return c1, gitRun(t, repo, "rev-parse", "HEAD")
}

func TestNormalizeCommitSHARejectsInvalidInput(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()

	// Inputs that are not "HEAD" or a 4-64 char lowercase hex prefix must be
	// rejected before any git call.
	stubRunCmd(t, func(context.Context, string, ...string) ([]byte, error) {
		t.Error("runCmd called for input that must be rejected up front")
		return nil, errors.New("unexpected runCmd call")
	})
	for _, in := range []string{
		"", "--all", "-foo", "-", "main", "HEAD~1", "HEAD^{tree}",
		"no-such-ref", "abc", strings.ToUpper(strings.Repeat("a", 8)),
	} {
		_, err := NormalizeCommitSHA(ctx, repo, in)
		if err == nil {
			t.Fatalf("NormalizeCommitSHA(%q) succeeded, want error", in)
		}
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("NormalizeCommitSHA(%q) error %v is not ErrInvalidInput", in, err)
		}
	}
}

func TestNormalizeCommitSHARejectsOverlongHex(t *testing.T) {
	ctx := context.Background()
	for _, objectFormat := range []string{"sha1", "sha256"} {
		t.Run(objectFormat, func(t *testing.T) {
			repo := initTestGitRepo(t, objectFormat)
			wantLen := 40
			if objectFormat == "sha256" {
				wantLen = 64
			}
			// wantLen+1 hex chars: within the 4-64 regex for sha1 (caught by
			// the length check after --show-object-format) and beyond 64 for
			// sha256 (caught by the regex itself). Both must be ErrInvalidInput.
			in := strings.Repeat("a", wantLen+1)
			if _, err := NormalizeCommitSHA(ctx, repo, in); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("NormalizeCommitSHA(%d-char hex) error = %v, want ErrInvalidInput", wantLen+1, err)
			}
		})
	}
}

func TestNormalizeCommitSHARejectsNonCommitObjects(t *testing.T) {
	repo := initTestGitRepo(t, "sha1")
	ctx := context.Background()

	tree := gitRun(t, repo, "rev-parse", "HEAD^{tree}")
	blob := gitRun(t, repo, "rev-parse", "HEAD:README.md")
	for _, in := range []string{tree, blob, strings.Repeat("0", 40)} {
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

// TestNormalizeCommitSHAShadowedByRef covers git's ref-before-object lookup:
// a branch or lightweight tag named like C1's abbreviated SHA resolves to
// C2, and the HasPrefix guard must reject that resolution instead of
// returning C2.
func TestNormalizeCommitSHAShadowedByRef(t *testing.T) {
	ctx := context.Background()
	for _, objectFormat := range []string{"sha1", "sha256"} {
		t.Run(objectFormat+"/branch", func(t *testing.T) {
			repo := initTestGitRepo(t, objectFormat)
			c1, c2 := gitshaSecondCommit(t, repo)
			abbrev := c1[:7]
			gitRun(t, repo, "branch", abbrev, c2)

			got, err := NormalizeCommitSHA(ctx, repo, abbrev)
			if err == nil {
				t.Fatalf("NormalizeCommitSHA(%q) = %q, want shadowed-ref error (must not return %s)", abbrev, got, c2)
			}
			if errors.Is(err, ErrInvalidInput) {
				t.Fatalf("shadowed abbrev error %v must not be ErrInvalidInput", err)
			}
			if !strings.Contains(err.Error(), "shadowed") {
				t.Fatalf("error %q should explain the ref shadowing", err)
			}
		})
		t.Run(objectFormat+"/tag", func(t *testing.T) {
			repo := initTestGitRepo(t, objectFormat)
			c1, c2 := gitshaSecondCommit(t, repo)
			abbrev := c1[:7]
			gitRun(t, repo, "tag", abbrev, c2)

			if _, err := NormalizeCommitSHA(ctx, repo, abbrev); err == nil {
				t.Fatalf("NormalizeCommitSHA(%q) with shadowing tag succeeded, want error", abbrev)
			}
		})
		t.Run(objectFormat+"/full-sha-still-resolves", func(t *testing.T) {
			repo := initTestGitRepo(t, objectFormat)
			c1, c2 := gitshaSecondCommit(t, repo)
			// A branch named exactly C1's full SHA pointing at C2 must not
			// hijack the full-SHA lookup: git resolves full hex to the object.
			gitRun(t, repo, "branch", c1, c2)

			got, err := NormalizeCommitSHA(ctx, repo, c1)
			if err != nil {
				t.Fatalf("NormalizeCommitSHA(full sha) failed: %v", err)
			}
			if got != c1 {
				t.Fatalf("NormalizeCommitSHA(%q) = %q, want %q", c1, got, c1)
			}
		})
	}
}

func TestNormalizeCommitSHAShortPrefix(t *testing.T) {
	ctx := context.Background()
	for _, objectFormat := range []string{"sha1", "sha256"} {
		t.Run(objectFormat, func(t *testing.T) {
			repo := initTestGitRepo(t, objectFormat)
			full := gitRun(t, repo, "rev-parse", "HEAD")
			got, err := NormalizeCommitSHA(ctx, repo, full[:4])
			if err != nil {
				t.Fatalf("NormalizeCommitSHA(4-char prefix) failed: %v", err)
			}
			if got != full {
				t.Fatalf("NormalizeCommitSHA(%q) = %q, want %q", full[:4], got, full)
			}
		})
	}
}
