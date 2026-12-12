package paddock

import (
	"regexp"
	"strings"
	"testing"
)

func TestValidateIdentityIdentifierSyntax(t *testing.T) {
	valid := []string{
		"run-1", "a", "0", "att-1a2b3c4d-0123abcd",
		"run.1", "run_1", "run-1.x_y-z9", strings.Repeat("a", 64),
	}
	for _, s := range valid {
		if err := ValidateIdentifier(s); err != nil {
			t.Errorf("ValidateIdentifier(%q) = %v, want nil", s, err)
		}
	}
	invalid := []string{
		"", "../escape", "/abs", ".hidden", "-lead", "_lead",
		"Run-1", "run 1", "run\t1", "run\n1", "run\x00id",
		strings.Repeat("a", 65), "日本語",
	}
	for _, s := range invalid {
		if err := ValidateIdentifier(s); err == nil {
			t.Errorf("ValidateIdentifier(%q) = nil, want error", s)
		}
	}
}

func TestValidateIdentityResolveValid(t *testing.T) {
	req := SpawnRequest{
		RunID:      "run-1",
		WorkItemID: "wi-1",
		Ref:        "gh:org/repo#12",
		ParentRun:  "run-0",
		Mode:       "fleet",
	}
	id, err := resolveIdentity(req)
	if err != nil {
		t.Fatalf("resolveIdentity failed: %v", err)
	}
	if id.RunID != "run-1" || id.WorkItemID != "wi-1" || id.ParentRun != "run-0" ||
		id.Ref != "gh:org/repo#12" || id.Mode != "fleet" {
		t.Fatalf("unexpected identity: %+v", id)
	}
	if id.AttemptID == "" {
		t.Fatal("expected generated attempt_id")
	}
	if err := ValidateIdentifier(id.AttemptID); err != nil {
		t.Fatalf("attempt_id %q fails identifier syntax: %v", id.AttemptID, err)
	}

	swarm := SpawnRequest{RunID: "run-2", Mode: "swarm"}
	id, err = resolveIdentity(swarm)
	if err != nil {
		t.Fatalf("resolveIdentity swarm failed: %v", err)
	}
	if id.Mode != "swarm" || id.AttemptID == "" {
		t.Fatalf("unexpected swarm identity: %+v", id)
	}
}

func TestValidateIdentityRejectsBadFields(t *testing.T) {
	tests := []struct {
		name string
		req  SpawnRequest
		want string
	}{
		{"run path traversal", SpawnRequest{RunID: "../escape"}, "--run"},
		{"run uppercase", SpawnRequest{RunID: "Run-1"}, "--run"},
		{"wi space", SpawnRequest{RunID: "run-1", WorkItemID: "wi 1"}, "--wi"},
		{"parent run bad", SpawnRequest{RunID: "run-1", ParentRun: "bad/id"}, "--parent-run"},
		{"ref newline", SpawnRequest{RunID: "run-1", Ref: "line1\nline2"}, "--ref"},
		{"ref nul", SpawnRequest{RunID: "run-1", Ref: "a\x00b"}, "--ref"},
		{"ref too long", SpawnRequest{RunID: "run-1", Ref: strings.Repeat("x", 257)}, "--ref"},
		{"ref del char", SpawnRequest{RunID: "run-1", Ref: "a\x7fb"}, "--ref"},
		{"mode invalid", SpawnRequest{RunID: "run-1", Mode: "bogus"}, "--mode"},
		{"mode uppercase", SpawnRequest{RunID: "run-1", Mode: "Fleet"}, "--mode"},
		{"wi orphan", SpawnRequest{WorkItemID: "wi-1"}, "require an active run"},
		{"ref orphan", SpawnRequest{Ref: "gh:x#1"}, "require an active run"},
		{"parent run orphan", SpawnRequest{ParentRun: "run-0"}, "require an active run"},
		{"mode orphan", SpawnRequest{Mode: "fleet"}, "require an active run"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, err := resolveIdentity(tt.req)
			if err == nil {
				t.Fatalf("resolveIdentity(%+v) = %+v, want error", tt.req, id)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not mention %q", err, tt.want)
			}
			if id.AttemptID != "" {
				t.Fatalf("failed validation must not generate attempt_id: %+v", id)
			}
		})
	}
}

func TestValidateIdentityNoRunNoIdentity(t *testing.T) {
	id, err := resolveIdentity(SpawnRequest{})
	if err != nil {
		t.Fatalf("resolveIdentity empty failed: %v", err)
	}
	if id != (RunIdentity{}) {
		t.Fatalf("expected zero identity, got %+v", id)
	}

	id, err = resolveIdentity(SpawnRequest{RunID: "run-ok"})
	if err != nil {
		t.Fatalf("resolveIdentity run-only failed: %v", err)
	}
	if id.RunID != "run-ok" || id.AttemptID == "" || id.WorkItemID != "" || id.Mode != "" {
		t.Fatalf("unexpected run-only identity: %+v", id)
	}
}

func TestGenerateRunIDFormat(t *testing.T) {
	re := regexp.MustCompile(`^run-[0-9a-f]+-[0-9a-f]{8}$`)
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		id, err := GenerateRunID()
		if err != nil {
			t.Fatalf("GenerateRunID failed: %v", err)
		}
		if !re.MatchString(id) {
			t.Fatalf("run_id %q does not match run-<unix-hex>-<rand-hex>", id)
		}
		if err := ValidateIdentifier(id); err != nil {
			t.Fatalf("run_id %q fails identifier syntax: %v", id, err)
		}
		if seen[id] {
			t.Fatalf("duplicate run_id %q", id)
		}
		seen[id] = true
	}
}

func TestGenerateAttemptIDFormat(t *testing.T) {
	re := regexp.MustCompile(`^att-[0-9a-f]+-[0-9a-f]{8}$`)
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		id, err := generateAttemptID()
		if err != nil {
			t.Fatalf("generateAttemptID failed: %v", err)
		}
		if !re.MatchString(id) {
			t.Fatalf("attempt_id %q does not match att-<unix-hex>-<rand-hex>", id)
		}
		if err := ValidateIdentifier(id); err != nil {
			t.Fatalf("attempt_id %q fails identifier syntax: %v", id, err)
		}
		if seen[id] {
			t.Fatalf("duplicate attempt_id %q", id)
		}
		seen[id] = true
	}
}

func TestValidateIdentityExplicitEmptyFlags(t *testing.T) {
	tests := []struct {
		name string
		req  SpawnRequest
		want string
	}{
		{"run set but empty", SpawnRequest{RunSet: true}, "--run"},
		{"wi set but empty", SpawnRequest{WISet: true}, "--wi"},
		{"parent-run set but empty", SpawnRequest{ParentRunSet: true}, "--parent-run"},
		{"ref set but empty", SpawnRequest{RefSet: true}, "--ref"},
		{"mode set but empty", SpawnRequest{ModeSet: true}, "--mode"},
		{"empty run hides valid wi", SpawnRequest{RunSet: true, WISet: true, WorkItemID: "wi-1"}, "--run"},
		{"empty ref under valid run", SpawnRequest{RunSet: true, RunID: "run-1", RefSet: true}, "--ref"},
		{"empty mode under valid run", SpawnRequest{RunSet: true, RunID: "run-1", ModeSet: true}, "--mode"},
		{"empty wi under valid run", SpawnRequest{RunSet: true, RunID: "run-1", WISet: true}, "--wi"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, err := resolveIdentity(tt.req)
			if err == nil {
				t.Fatalf("resolveIdentity(%+v) = %+v, want error", tt.req, id)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not mention %q", err, tt.want)
			}
			if id.AttemptID != "" {
				t.Fatalf("failed validation must not generate attempt_id: %+v", id)
			}
		})
	}
}

func TestValidateIdentitySetFlagsWithValues(t *testing.T) {
	req := SpawnRequest{
		RunSet: true, RunID: "run-1",
		WISet: true, WorkItemID: "wi-1",
		RefSet: true, Ref: "gh:org/repo#12",
		ParentRunSet: true, ParentRun: "run-0",
		ModeSet: true, Mode: "fleet",
	}
	id, err := resolveIdentity(req)
	if err != nil {
		t.Fatalf("resolveIdentity with all flags set failed: %v", err)
	}
	if id.RunID != "run-1" || id.WorkItemID != "wi-1" || id.AttemptID == "" ||
		id.ParentRun != "run-0" || id.Ref != "gh:org/repo#12" || id.Mode != "fleet" {
		t.Fatalf("unexpected identity: %+v", id)
	}
}
