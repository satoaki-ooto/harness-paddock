package cli

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"paddock/internal/paddock"
)

func writeWorkflowMD(t *testing.T, dir, filename, content string) string {
	t.Helper()
	path := filepath.Join(dir, filename)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func execWorkflow(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := Run("pdk", append([]string{"workflow"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

const cliWorkflowBody = "# Sample\n\n" +
	"Shared guidance for all slots.\n\n" +
	"## for: reviewer\n" +
	"Reviewer guidance.\n\n" +
	"```markdown\n" +
	"## for: reviewer\n" +
	"fake heading inside fence\n" +
	"```\n\n" +
	"## for: coder\n" +
	"Coder guidance.\n"

func cliWorkflowDoc(extraFrontmatter string) string {
	fm := "name = \"sample\"\n" +
		"description = \"Sample workflow\"\n" +
		"slot_reviewer = \"reviewer\"\n" +
		"slot_coder = \"coder\"\n" +
		extraFrontmatter
	return "+++\n" + fm + "\n+++\n" + cliWorkflowBody
}

func writeCLIWorkflowDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeWorkflowMD(t, dir, "sample.md", cliWorkflowDoc(""))
	writeWorkflowMD(t, dir, "other.md", "+++\nname = \"other\"\ndescription = \"Other workflow\"\ndefault_mode = \"swarm\"\n+++\nOther body.\n")
	return dir
}

func writeCLIRoleDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeRoleTOML(t, dir, "reviewer", "name = \"reviewer\"\ndescription = \"reviewer role\"\ndefault_kind = \"claude\"\n")
	writeRoleTOML(t, dir, "coder", "name = \"coder\"\ndescription = \"coder role\"\ndefault_kind = \"claude\"\n")
	return dir
}

func TestWorkflowCLIListTextAndJSON(t *testing.T) {
	dir := writeCLIWorkflowDir(t)

	code, stdout, _ := execWorkflow("list", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	for _, want := range []string{"NAME", "SCOPE", "DEFAULT_MODE", "DESCRIPTION", "PATH", "sample", "other", "custom", "fleet", "swarm", "Sample workflow", "Other workflow"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("text output missing %q:\n%s", want, stdout)
		}
	}
	if !strings.Contains(stdout, filepath.Join(dir, "sample.md")) {
		t.Fatalf("text output missing workflow path:\n%s", stdout)
	}

	code, stdout, _ = execWorkflow("list", "--json", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var specs []paddock.WorkflowSpec
	if err := json.Unmarshal([]byte(stdout), &specs); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if len(specs) != 2 {
		t.Fatalf("got %d workflows, want 2", len(specs))
	}
	// Sorted by name: other < sample.
	if specs[0].Name != "other" || specs[0].Scope != "custom" || specs[0].DefaultMode != "swarm" ||
		specs[0].Description != "Other workflow" || specs[0].Path != filepath.Join(dir, "other.md") {
		t.Fatalf("unexpected first spec: %+v", specs[0])
	}
	if specs[1].Name != "sample" || specs[1].DefaultMode != "fleet" {
		t.Fatalf("unexpected second spec: %+v", specs[1])
	}
}

func TestWorkflowCLIListEmpty(t *testing.T) {
	dir := t.TempDir()

	code, stdout, _ := execWorkflow("list", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout, "NAME") || strings.Contains(stdout, "sample") {
		t.Fatalf("unexpected text output for empty dir:\n%s", stdout)
	}

	code, stdout, _ = execWorkflow("list", "--json", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var specs []paddock.WorkflowSpec
	if err := json.Unmarshal([]byte(stdout), &specs); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if len(specs) != 0 {
		t.Fatalf("got %d workflows, want 0", len(specs))
	}
}

func TestWorkflowCLIListWorkflowsDirPrecedence(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	writeWorkflowMD(t, dirA, "env-only.md", "+++\nname = \"env-only\"\ndescription = \"from env dir\"\n+++\nbody\n")
	writeWorkflowMD(t, dirB, "flag-only.md", "+++\nname = \"flag-only\"\ndescription = \"from flag dir\"\n+++\nbody\n")
	t.Setenv("PADDOCK_WORKFLOWS_DIR", dirA)

	// PADDOCK_WORKFLOWS_DIR applies when --workflows-dir is omitted.
	code, stdout, _ := execWorkflow("list", "--json")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout, "env-only") || strings.Contains(stdout, "flag-only") {
		t.Fatalf("PADDOCK_WORKFLOWS_DIR not honored:\n%s", stdout)
	}

	// --workflows-dir wins over the environment variable.
	code, stdout, _ = execWorkflow("list", "--json", "--workflows-dir", dirB)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout, "flag-only") || strings.Contains(stdout, "env-only") {
		t.Fatalf("--workflows-dir did not override PADDOCK_WORKFLOWS_DIR:\n%s", stdout)
	}
}

func TestWorkflowCLIGetText(t *testing.T) {
	dir := writeCLIWorkflowDir(t)
	path := filepath.Join(dir, "sample.md")

	code, stdout, _ := execWorkflow("get", "sample", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	for _, want := range []string{
		"name: sample\n",
		"scope: custom\n",
		"default_mode: fleet\n",
		"description: Sample workflow\n",
		"path: " + path + "\n",
		"slots: coder=coder, reviewer=reviewer\n",
		"# Sample",
		"Shared guidance for all slots.",
		"## for: reviewer",
		"## for: coder",
		"fake heading inside fence",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("output missing %q:\n%s", want, stdout)
		}
	}
}

func TestWorkflowCLIGetJSON(t *testing.T) {
	dir := writeCLIWorkflowDir(t)

	code, stdout, _ := execWorkflow("get", "sample", "--json", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var spec paddock.WorkflowSpec
	if err := json.Unmarshal([]byte(stdout), &spec); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if spec.Name != "sample" || spec.Scope != "custom" || spec.DefaultMode != "fleet" ||
		spec.Description != "Sample workflow" || spec.Path != filepath.Join(dir, "sample.md") {
		t.Fatalf("unexpected spec: %+v", spec)
	}
	if spec.Slots["reviewer"] != "reviewer" || spec.Slots["coder"] != "coder" {
		t.Fatalf("unexpected slots: %v", spec.Slots)
	}
	if !strings.Contains(spec.Body, "## for: reviewer") || !strings.Contains(spec.Body, "## for: coder") {
		t.Fatalf("body missing slot sections:\n%s", spec.Body)
	}
}

func TestWorkflowCLIGetSlot(t *testing.T) {
	dir := writeCLIWorkflowDir(t)

	code, stdout, _ := execWorkflow("get", "sample", "--slot", "reviewer", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	for _, want := range []string{"slot: reviewer\n", "role: reviewer\n", "# Sample", "Shared guidance for all slots.", "## for: reviewer", "Reviewer guidance.", "fake heading inside fence"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("slot output missing %q:\n%s", want, stdout)
		}
	}
	for _, notWant := range []string{"## for: coder", "Coder guidance."} {
		if strings.Contains(stdout, notWant) {
			t.Fatalf("slot output should not contain %q:\n%s", notWant, stdout)
		}
	}

	code, stdout, _ = execWorkflow("get", "sample", "--slot", "reviewer", "--json", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var res struct {
		Name  string            `json:"name"`
		Slot  string            `json:"slot"`
		Role  string            `json:"role"`
		Body  string            `json:"body"`
		Slots map[string]string `json:"slots"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if res.Name != "sample" || res.Slot != "reviewer" || res.Role != "reviewer" {
		t.Fatalf("unexpected slot result: %+v", res)
	}
	if res.Slots["coder"] != "coder" {
		t.Fatalf("expected all slot bindings in JSON, got: %v", res.Slots)
	}
	if !strings.Contains(res.Body, "Shared guidance") || !strings.Contains(res.Body, "## for: reviewer") {
		t.Fatalf("slot JSON body missing shared/slot sections:\n%s", res.Body)
	}
	if strings.Contains(res.Body, "## for: coder") || strings.Contains(res.Body, "Coder guidance.") {
		t.Fatalf("slot JSON body should exclude coder section:\n%s", res.Body)
	}
}

func TestWorkflowCLIGetSlotDottedName(t *testing.T) {
	dir := t.TempDir()
	writeWorkflowMD(t, dir, "dotted.md", "+++\n"+
		"name = \"dotted\"\n"+
		"description = \"Dotted slots\"\n"+
		"slot_review.api = \"reviewer\"\n"+
		"slot_coder = \"coder\"\n"+
		"+++\n"+
		"# Dotted\n\nShared.\n\n## for: review.api\nAPI bits.\n\n## for: coder\nCoder bits.\n")

	code, stdout, _ := execWorkflow("get", "dotted", "--slot", "review.api", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	for _, want := range []string{"slot: review.api\n", "role: reviewer\n", "Shared.", "## for: review.api", "API bits."} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("output missing %q:\n%s", want, stdout)
		}
	}
	for _, notWant := range []string{"## for: coder", "Coder bits."} {
		if strings.Contains(stdout, notWant) {
			t.Fatalf("output should not contain %q:\n%s", notWant, stdout)
		}
	}
}

func TestWorkflowCLIGetErrors(t *testing.T) {
	dir := writeCLIWorkflowDir(t)

	if code, _, _ := execWorkflow("get"); code != 2 {
		t.Fatalf("missing workflow name: exit code = %d, want 2", code)
	}
	if code, _, _ := execWorkflow("get", "--bogus", "x"); code != 2 {
		t.Fatalf("unknown flag: exit code = %d, want 2", code)
	}
	code, _, stderr := execWorkflow("get", "ghost", "--workflows-dir", dir)
	if code != 1 {
		t.Fatalf("unknown workflow: exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "not found") {
		t.Fatalf("unknown workflow: stderr missing %q:\n%s", "not found", stderr)
	}
	code, _, stderr = execWorkflow("get", "sample", "--slot", "undeclared", "--workflows-dir", dir)
	if code != 1 {
		t.Fatalf("undeclared slot: exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "undeclared") {
		t.Fatalf("undeclared slot: stderr missing %q:\n%s", "undeclared", stderr)
	}
}

func TestWorkflowCLIMissingExplicitWorkflowsDir(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")

	// An explicit --workflows-dir that does not exist is an error.
	for _, args := range [][]string{
		{"list", "--workflows-dir", missing},
		{"get", "sample", "--workflows-dir", missing},
		{"validate", "--workflows-dir", missing},
	} {
		code, _, stderr := execWorkflow(args...)
		if code != 1 {
			t.Fatalf("%v: exit code = %d, want 1", args, code)
		}
		if !strings.Contains(stderr, missing) || !strings.Contains(stderr, "does not exist") {
			t.Fatalf("%v: stderr missing dir/error:\n%s", args, stderr)
		}
	}

	// PADDOCK_WORKFLOWS_DIR gets the same treatment when the flag is absent.
	t.Setenv("PADDOCK_WORKFLOWS_DIR", missing)
	code, _, stderr := execWorkflow("list", "--json")
	if code != 1 {
		t.Fatalf("PADDOCK_WORKFLOWS_DIR missing dir: exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, missing) {
		t.Fatalf("stderr missing dir:\n%s", stderr)
	}
}

func TestWorkflowCLIDefaultDirsMayBeMissing(t *testing.T) {
	t.Setenv("PADDOCK_WORKFLOWS_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	// Run outside the repo so upward project discovery (.paddock/workflows)
	// finds nothing — this repo ships its own starter workflow.
	t.Chdir(t.TempDir())

	code, stdout, _ := execWorkflow("list", "--json")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var specs []paddock.WorkflowSpec
	if err := json.Unmarshal([]byte(stdout), &specs); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if len(specs) != 0 {
		t.Fatalf("got %d workflows, want 0", len(specs))
	}
}

func TestWorkflowCLIValidateValid(t *testing.T) {
	wfDir := writeCLIWorkflowDir(t)
	roleDir := writeCLIRoleDir(t)

	code, stdout, _ := execWorkflow("validate", "--workflows-dir", wfDir, "--roles-dir", roleDir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout, "ok: sample") || !strings.Contains(stdout, "ok: other") {
		t.Fatalf("validate output missing ok lines:\n%s", stdout)
	}

	code, stdout, _ = execWorkflow("validate", "--json", "--workflows-dir", wfDir, "--roles-dir", roleDir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var res struct {
		Valid  bool                    `json:"valid"`
		Issues []paddock.WorkflowIssue `json:"issues"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if !res.Valid || len(res.Issues) != 0 {
		t.Fatalf("expected valid result, got: %+v", res)
	}
}

func TestWorkflowCLIValidateFailures(t *testing.T) {
	roleDir := writeCLIRoleDir(t)

	// Missing bound role.
	wfDir := t.TempDir()
	writeWorkflowMD(t, wfDir, "bad.md", "+++\nname = \"bad\"\ndescription = \"d\"\nslot_a = \"ghost-role\"\n+++\nbody\n")
	code, stdout, _ := execWorkflow("validate", "--workflows-dir", wfDir, "--roles-dir", roleDir)
	if code != 1 {
		t.Fatalf("missing role: exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout, "unknown role") || !strings.Contains(stdout, "ghost-role") {
		t.Fatalf("missing role issue not reported:\n%s", stdout)
	}

	// Missing required field + undeclared for heading + invalid mode.
	wfDir2 := t.TempDir()
	writeWorkflowMD(t, wfDir2, "worse.md", "+++\nname = \"worse\"\ndefault_mode = \"yolo\"\n+++\nshared\n\n## for: nowhere\nx\n")
	code, stdout, _ = execWorkflow("validate", "--json", "--workflows-dir", wfDir2, "--roles-dir", roleDir)
	if code != 1 {
		t.Fatalf("invalid workflow: exit code = %d, want 1", code)
	}
	var res struct {
		Valid  bool                    `json:"valid"`
		Issues []paddock.WorkflowIssue `json:"issues"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if res.Valid || len(res.Issues) != 3 {
		t.Fatalf("expected 3 issues, got: %+v", res)
	}
	joined := ""
	for _, is := range res.Issues {
		joined += is.Message + "\n"
	}
	for _, want := range []string{"description", "default_mode", "undeclared slot"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("issues missing %q:\n%s", want, joined)
		}
	}
}

func TestParseInterleaved(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantPos  []string
		wantJSON bool
		wantSlot string
		wantErr  bool
	}{
		{name: "empty", args: nil, wantPos: nil},
		{name: "flags around positional", args: []string{"--json", "sample", "--slot", "reviewer"}, wantPos: []string{"sample"}, wantJSON: true, wantSlot: "reviewer"},
		{name: "multiple positionals", args: []string{"a", "--json", "b", "--slot=x"}, wantPos: []string{"a", "b"}, wantJSON: true, wantSlot: "x"},
		{name: "double dash first", args: []string{"--", "sample", "--json"}, wantPos: []string{"sample", "--json"}},
		{name: "double dash after positional", args: []string{"sample", "--", "--json"}, wantPos: []string{"sample", "--json"}},
		{name: "double dash after flags", args: []string{"--json", "--", "sample", "--slot", "x"}, wantPos: []string{"sample", "--slot", "x"}, wantJSON: true},
		{name: "unknown flag after positional", args: []string{"sample", "--bogus"}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var asJSON bool
			var slot string
			fs := flag.NewFlagSet("test", flag.ContinueOnError)
			fs.BoolVar(&asJSON, "json", false, "")
			fs.StringVar(&slot, "slot", "", "")
			pos, err := parseInterleaved(fs, tc.args)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got pos=%v", pos)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(pos, tc.wantPos) {
				t.Fatalf("pos = %v, want %v", pos, tc.wantPos)
			}
			if asJSON != tc.wantJSON || slot != tc.wantSlot {
				t.Fatalf("json=%v slot=%q, want json=%v slot=%q", asJSON, slot, tc.wantJSON, tc.wantSlot)
			}
		})
	}
}

func TestWorkflowCLIGetInterleavedFlags(t *testing.T) {
	dir := writeCLIWorkflowDir(t)

	// Flags before and after the workflow name are all honored.
	code, stdout, _ := execWorkflow("get", "--json", "sample", "--slot", "reviewer", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var res struct {
		Name string `json:"name"`
		Slot string `json:"slot"`
		Role string `json:"role"`
		Body string `json:"body"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if res.Name != "sample" || res.Slot != "reviewer" || res.Role != "reviewer" {
		t.Fatalf("unexpected slot result: %+v", res)
	}
	if !strings.Contains(res.Body, "Shared guidance") || !strings.Contains(res.Body, "## for: reviewer") {
		t.Fatalf("slot body missing shared/reviewer sections:\n%s", res.Body)
	}
	if strings.Contains(res.Body, "## for: coder") || strings.Contains(res.Body, "Coder guidance.") {
		t.Fatalf("slot body should exclude coder section:\n%s", res.Body)
	}

	// Name first, flags after: same result.
	code, stdout, _ = execWorkflow("get", "sample", "--slot", "reviewer", "--json", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	res = struct {
		Name string `json:"name"`
		Slot string `json:"slot"`
		Role string `json:"role"`
		Body string `json:"body"`
	}{}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if res.Slot != "reviewer" || res.Role != "reviewer" {
		t.Fatalf("unexpected slot result: %+v", res)
	}
}

func TestWorkflowCLIValidateInterleavedFlags(t *testing.T) {
	wfDir := writeCLIWorkflowDir(t)
	roleDir := writeCLIRoleDir(t)
	t.Setenv("PADDOCK_WORKFLOWS_DIR", "")
	t.Setenv("PADDOCK_ROLES_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	// Trailing --workflows-dir / --roles-dir after the name are honored:
	// without them the default sources have no reviewer/coder roles.
	code, stdout, _ := execWorkflow("validate", "--json", "sample", "--workflows-dir", wfDir, "--roles-dir", roleDir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var res struct {
		Valid  bool                    `json:"valid"`
		Issues []paddock.WorkflowIssue `json:"issues"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if !res.Valid || len(res.Issues) != 0 {
		t.Fatalf("expected valid result, got: %+v", res)
	}

	// A missing trailing --workflows-dir must fail, proving the flag was parsed.
	missing := filepath.Join(t.TempDir(), "missing")
	code, _, stderr := execWorkflow("validate", "sample", "--workflows-dir", missing, "--roles-dir", roleDir)
	if code != 1 {
		t.Fatalf("missing workflows dir: exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, missing) || !strings.Contains(stderr, "does not exist") {
		t.Fatalf("stderr missing dir/error:\n%s", stderr)
	}
}

func TestWorkflowCLIInterleavedDoubleDash(t *testing.T) {
	dir := writeCLIWorkflowDir(t)
	roleDir := writeCLIRoleDir(t)
	t.Setenv("PADDOCK_WORKFLOWS_DIR", "")
	t.Setenv("PADDOCK_ROLES_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	// Everything after "--" is positional: "--json" is not parsed as a flag.
	code, stdout, _ := execWorkflow("get", "sample", "--workflows-dir", dir, "--", "--json")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout, "name: sample\n") || strings.Contains(stdout, `"name":`) {
		t.Fatalf("expected text output, got:\n%s", stdout)
	}

	// "--" before the name keeps trailing flags positional too.
	code, _, stderr := execWorkflow("validate", "--json", "--", "sample", "--workflows-dir", dir, "--roles-dir", roleDir)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "not found") {
		t.Fatalf("stderr missing %q:\n%s", "not found", stderr)
	}
}

func TestWorkflowCLIValidateSingleName(t *testing.T) {
	wfDir := writeCLIWorkflowDir(t)
	roleDir := writeCLIRoleDir(t)

	code, stdout, _ := execWorkflow("validate", "sample", "--workflows-dir", wfDir, "--roles-dir", roleDir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout, "ok: sample") || strings.Contains(stdout, "ok: other") {
		t.Fatalf("validate <name> should check only that workflow:\n%s", stdout)
	}

	code, _, stderr := execWorkflow("validate", "ghost", "--workflows-dir", wfDir, "--roles-dir", roleDir)
	if code != 1 {
		t.Fatalf("unknown workflow name: exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "not found") {
		t.Fatalf("unknown workflow name: stderr missing %q:\n%s", "not found", stderr)
	}
}

func writeGateWorkflowDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeWorkflowMD(t, dir, "gated.md", "+++\n"+
		"name = \"gated\"\n"+
		"description = \"Gated workflow\"\n"+
		"slot_reviewer = \"reviewer\"\n"+
		"gate_integrate = [\"reviewer:pass\"]\n"+
		"gate_push = [\"reviewer:pass\", \"coder:pass\"]\n"+
		"gate_empty = []\n"+
		"+++\n"+cliWorkflowBody)
	return dir
}

func TestWorkflowGateCLIGetJSON(t *testing.T) {
	dir := writeGateWorkflowDir(t)

	code, stdout, _ := execWorkflow("get", "gated", "--json", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var spec paddock.WorkflowSpec
	if err := json.Unmarshal([]byte(stdout), &spec); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	wantGates := map[string][]string{
		"integrate": {"reviewer:pass"},
		"push":      {"reviewer:pass", "coder:pass"},
		"empty":     {},
	}
	if len(spec.Gates) != len(wantGates) {
		t.Fatalf("Gates = %v, want %v", spec.Gates, wantGates)
	}
	for name, want := range wantGates {
		got := spec.Gates[name]
		if len(got) != len(want) {
			t.Fatalf("Gates[%q] = %v, want %v", name, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("Gates[%q] = %v, want %v", name, got, want)
			}
		}
	}
	// A declared empty array must surface as [] (non-nil), never null.
	if spec.Gates["empty"] == nil {
		t.Fatal("Gates[\"empty\"] is nil, want non-nil empty slice")
	}
	if !strings.Contains(stdout, `"gates"`) || !strings.Contains(stdout, `"empty": []`) {
		t.Fatalf("JSON output missing gates map or empty array:\n%s", stdout)
	}

	// A workflow without gate_ keys omits "gates" entirely (omitempty).
	code, stdout, _ = execWorkflow("get", "sample", "--json", "--workflows-dir", writeCLIWorkflowDir(t))
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout)
	}
	if _, ok := raw["gates"]; ok {
		t.Fatalf("unexpected \"gates\" key for workflow without gates:\n%s", stdout)
	}
}

func TestWorkflowGateCLIGetText(t *testing.T) {
	dir := writeGateWorkflowDir(t)

	code, stdout, _ := execWorkflow("get", "gated", "--workflows-dir", dir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	want := "gates: empty=[], integrate=[reviewer:pass], push=[reviewer:pass, coder:pass]\n"
	if !strings.Contains(stdout, want) {
		t.Fatalf("text output missing %q:\n%s", want, stdout)
	}

	// No gates renders as "-".
	code, stdout, _ = execWorkflow("get", "sample", "--workflows-dir", writeCLIWorkflowDir(t))
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout, "gates: -\n") {
		t.Fatalf("text output missing \"gates: -\":\n%s", stdout)
	}
}

func TestWorkflowGateCLIValidate(t *testing.T) {
	roleDir := writeCLIRoleDir(t)

	gateFrontmatter := func(value string) string {
		return "+++\n" +
			"name = \"gated\"\n" +
			"description = \"Gated workflow\"\n" +
			value + "\n" +
			"+++\nbody\n"
	}

	tests := []struct {
		name    string
		value   string
		want    int
		wantOut []string
	}{
		{
			name:    "valid gates",
			value:   "gate_integrate = [\"reviewer:pass\", \"coder:pass\"]",
			want:    0,
			wantOut: []string{"ok: gated"},
		},
		{
			name:    "non-array gate value",
			value:   "gate_integrate = \"reviewer:pass\"",
			want:    1,
			wantOut: []string{`key "gate_integrate" expects string array`},
		},
		{
			name:    "empty gate array",
			value:   "gate_integrate = []",
			want:    1,
			wantOut: []string{`gate "integrate" must declare at least one requirement`},
		},
		{
			name:    "duplicate requirements",
			value:   "gate_integrate = [\"reviewer:pass\", \"reviewer:pass\"]",
			want:    1,
			wantOut: []string{`gate "integrate" has duplicate requirement "reviewer:pass"`},
		},
		{
			name:    "invalid gate name",
			value:   "gate_BadGate = [\"reviewer:pass\"]",
			want:    1,
			wantOut: []string{`invalid gate name "BadGate"`},
		},
		{
			name:    "unknown role",
			value:   "gate_integrate = [\"ghost:pass\"]",
			want:    1,
			wantOut: []string{`unknown role "ghost"`},
		},
		{
			name:    "non-pass result",
			value:   "gate_integrate = [\"reviewer:fail\"]",
			want:    1,
			wantOut: []string{`unsupported result "fail"`},
		},
		{
			name:    "malformed requirement",
			value:   "gate_integrate = [\"reviewer\"]",
			want:    1,
			wantOut: []string{`malformed requirement "reviewer"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wfDir := t.TempDir()
			writeWorkflowMD(t, wfDir, "gated.md", gateFrontmatter(tt.value))

			code, stdout, stderr := execWorkflow("validate", "--workflows-dir", wfDir, "--roles-dir", roleDir)
			if code != tt.want {
				t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, tt.want, stdout, stderr)
			}
			out := stdout + stderr
			for _, want := range tt.wantOut {
				if !strings.Contains(out, want) {
					t.Fatalf("output missing %q:\nstdout:\n%s\nstderr:\n%s", want, stdout, stderr)
				}
			}
		})
	}
}

func TestWorkflowCLIValidateStarterWorkflow(t *testing.T) {
	// The shipped starter workflow must stay valid in CI: point --workflows-dir
	// at the repo's .paddock/workflows and --roles-dir at stub roles covering
	// every slot binding (slot IDs differ from role names, e.g. tech_lead).
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	wfDir := filepath.Join(repoRoot, ".paddock", "workflows")
	roleDir := t.TempDir()
	for _, role := range []string{"planner", "tech-lead", "researcher", "coder", "reviewer", "coordinator"} {
		writeRoleTOML(t, roleDir, role, "name = \""+role+"\"\n")
	}

	code, stdout, _ := execWorkflow("validate", "issue-to-pr", "--workflows-dir", wfDir, "--roles-dir", roleDir)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\nstdout:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "ok: issue-to-pr") {
		t.Fatalf("validate output missing ok line:\n%s", stdout)
	}
}
