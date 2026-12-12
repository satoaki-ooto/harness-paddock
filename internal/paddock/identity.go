package paddock

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"time"
)

// paddockIdentPattern is the shared identifier syntax for run, work item,
// attempt, workflow, and slot names.
const paddockIdentPattern = `^[a-z0-9][a-z0-9._-]{0,63}$`

var paddockIdentRe = regexp.MustCompile(paddockIdentPattern)

// ValidateIdentifier reports whether s is a valid paddock identifier.
func ValidateIdentifier(s string) error {
	if !paddockIdentRe.MatchString(s) {
		return fmt.Errorf("invalid identifier %q: must match %s", s, paddockIdentPattern)
	}
	return nil
}

// RunIdentity is the validated run-scoped identity recorded for one spawn.
type RunIdentity struct {
	RunID      string
	WorkItemID string
	AttemptID  string
	ParentRun  string
	Ref        string
	Mode       string
}

// resolveIdentity validates the identity flags on req and generates a fresh
// attempt ID whenever a run is active. It performs no I/O and is safe to run
// for both live and --dry-run spawns.
func resolveIdentity(req SpawnRequest) (RunIdentity, error) {
	id := RunIdentity{
		RunID:      req.RunID,
		WorkItemID: req.WorkItemID,
		ParentRun:  req.ParentRun,
		Ref:        req.Ref,
		Mode:       req.Mode,
	}
	for _, f := range []struct {
		flag string
		set  bool
		val  string
	}{
		{"--run", req.RunSet, id.RunID},
		{"--wi", req.WISet, id.WorkItemID},
		{"--parent-run", req.ParentRunSet, id.ParentRun},
	} {
		if f.set || f.val != "" {
			if err := ValidateIdentifier(f.val); err != nil {
				return RunIdentity{}, fmt.Errorf("%s: %w", f.flag, err)
			}
		}
	}
	if req.RefSet || id.Ref != "" {
		if err := validateRef(id.Ref); err != nil {
			return RunIdentity{}, err
		}
	}
	if (req.ModeSet || id.Mode != "") && id.Mode != "fleet" && id.Mode != "swarm" {
		return RunIdentity{}, fmt.Errorf("--mode must be \"fleet\" or \"swarm\", got %q", id.Mode)
	}
	if id.RunID == "" {
		if id.WorkItemID != "" || id.Ref != "" || id.ParentRun != "" || id.Mode != "" {
			return RunIdentity{}, errors.New("--wi, --ref, --parent-run, and --mode require an active run (--run or --workflow)")
		}
		return id, nil
	}
	attemptID, err := generateAttemptID()
	if err != nil {
		return RunIdentity{}, err
	}
	id.AttemptID = attemptID
	return id, nil
}

// validateRef enforces the opaque external reference rules: non-empty, at
// most 256 bytes, and no ASCII control characters. Called whenever --ref was
// explicitly provided, so an empty value fails fast.
func validateRef(ref string) error {
	if ref == "" {
		return errors.New("--ref must not be empty")
	}
	if len(ref) > 256 {
		return fmt.Errorf("--ref must be at most 256 bytes, got %d", len(ref))
	}
	for i := 0; i < len(ref); i++ {
		if b := ref[i]; b < 0x20 || b == 0x7f {
			return fmt.Errorf("--ref contains ASCII control character 0x%02x", b)
		}
	}
	return nil
}

// GenerateRunID returns a collision-safe run ID of the form
// run-<unix-hex>-<rand-hex>.
func GenerateRunID() (string, error) {
	return newPaddockID("run")
}

// generateAttemptID returns a collision-safe attempt ID of the form
// att-<unix-hex>-<rand-hex>.
func generateAttemptID() (string, error) {
	return newPaddockID("att")
}

// newPaddockID returns "<prefix>-<unix-hex>-<rand-hex>" where rand-hex is 4
// bytes from crypto/rand, keeping the result inside the identifier syntax.
func newPaddockID(prefix string) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate %s id: %w", prefix, err)
	}
	return fmt.Sprintf("%s-%x-%s", prefix, time.Now().Unix(), hex.EncodeToString(b[:])), nil
}

// roleMeta converts the identity into state metadata for the given role,
// purpose, and live terminal_id anchor.
func (id RunIdentity) roleMeta(role, purpose, terminalID string) RoleMeta {
	return RoleMeta{
		Role:       role,
		Purpose:    purpose,
		RunID:      id.RunID,
		WorkItemID: id.WorkItemID,
		AttemptID:  id.AttemptID,
		ParentRun:  id.ParentRun,
		Ref:        id.Ref,
		Mode:       id.Mode,
		TerminalID: terminalID,
	}
}

// applyToSpawnResult copies the identity fields onto a spawn result.
func (id RunIdentity) applyToSpawnResult(res *SpawnResult) {
	res.RunID = id.RunID
	res.WorkItemID = id.WorkItemID
	res.AttemptID = id.AttemptID
	res.ParentRun = id.ParentRun
	res.Ref = id.Ref
	res.Mode = id.Mode
}
