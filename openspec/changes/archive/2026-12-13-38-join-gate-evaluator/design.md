# Design

## Inherited decisions

- `docs/design/2026-12-13-shared-ledger-and-join-gates.md` — Key Design Decisions:
  - *Splitting Phase 2 into 2a (Pillar 3) and 2b (Pillar 4)* (stable read-only `pdk gate check --json` CLI contract, deterministic exit codes `0`/`3`/`1`/`2`, and side-effect-free `LoadRunEvents` / `EvaluateGate` in `internal/paddock`)
  - *Fact (`verdict`) vs Derived Memory (`memory`) separation* (`EvaluateGate` considers only `kind == "verdict"`, `origin_mode == "fleet"`, exact normalized full lowercase hex `commit_sha`: 40-hex SHA-1 or 64-hex SHA-256; `target` is informational and unfiltered)
  - *Provenance (`verified` vs `asserted`), `SetRole` anchor clearing & `origin_mode` default* (`pdk gate check` accepts only `provenance == "verified"` by default; `--allow-asserted` is CLI-only and never configurable in `gate_<name>` frontmatter)
  - *Total order for "latest" verdict & WI scoping* (single key `(parsed ts UTC, fail wins over pass on exact ts tie, lexical event_id)`; `fail` followed by newer `pass` passes; omitting `--wi` evaluates across all WIs for `(run_id, commit_sha)` per required role)
  - *Workflow `gate_<name>` frontmatter format* (flat `+++` frontmatter `gate_<name> = ["<role>:<result>", ...]` into `WorkflowSpec.Gates`, split on last `:`, `<role>` validated against `roleNameSet`, rejecting non-arrays, empty arrays `[]`, duplicates, invalid `<name>`, and non-`pass` results; precedence `--require` > `--workflow` + `--gate` > default `reviewer:pass`)
  - *Threat model* (accidental drift prevention, not adversarial local tamper defense)

## Decisions

### 1. Go Package & File Boundary Contract (Parallel WI Safety)

Split Stage 3 into three cleanly bounded file groups so **WI-1** and **WI-2** have **zero overlapping files and zero cross-symbol compile dependencies**, allowing both to run and pass `mise run ci` concurrently in separate worktrees before **WI-3** integrates them:

| WI | Owned Files | Scope |
| :--- | :--- | :--- |
| **WI-1** *(Parallel A)* | `internal/paddock/workflows.go`, `workflows_test.go`, `internal/cli/workflow.go`, `workflow_test.go` | `WorkflowSpec.Gates`, `gate_<name>` frontmatter type enforcement & extraction, `ValidateWorkflow` gate rules, `pdk workflow get` text/JSON `gates` output, and offline unit/CLI tests |
| **WI-2** *(Parallel B)* | `internal/paddock/gate.go`, `gate_test.go` | `GateSchemaVersion`, `GateRequirement`, `ParseGateRequirement`, `GateEvalOptions`, `GateCheckRequest`, `GateMatchedEvent`, `GateFailure`, `GateCheckResult`, side-effect-free `EvaluateGate`, and unit tests |
| **WI-3** *(Integration)* | `internal/paddock/gate_check.go`, `gate_check_test.go`, `internal/cli/gate.go`, `gate_test.go`, `internal/cli/cli.go`, `cli_test.go` | `CheckGate` orchestration (precedence `--require` > `--workflow`+`--gate` > default `reviewer:pass`, `ResolveRepoKey`, `NormalizeCommitSHA`, `LoadRunEvents`, `EvaluateGate`), `pdk gate check` CLI flags/text/JSON/exit codes (`0`/`3`/`1`/`2`), and `cli.go` subcommand dispatch |

**Parallel WI helper naming contract** (to prevent symbol collisions inside `package paddock`):
- Unexported production helpers: WI-1 (`internal/paddock/workflows.go`) prefixes gate-related helpers with `workflowGate*`; WI-2 (`internal/paddock/gate.go`) prefixes unexported helpers with `gate*`.
- Test helpers:
  - WI-1 uses existing workflow test conventions in `internal/paddock/workflows_test.go`.
  - WI-2 prefixes all test helpers in `internal/paddock/gate_test.go` with `gateTest` (e.g., `gateTestVerdictEvent`).
  - WI-3's `internal/paddock/gate_check_test.go` reuses `initTestGitRepo(t, objectFormat)` from `internal/paddock/repokey_test.go` and prefixes any local helpers with `gateCheckTest`.
  - WI-3's `internal/cli/gate_test.go` (separate package `cli`) uses a minimal hermetic git fixture (`GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_DIR`/`GIT_WORK_TREE`/`GIT_COMMON_DIR` unset, repo-local `user.name`, `user.email`, `commit.gpgsign=false`).

*Alternative considered*: Placing `CheckGate` inside `internal/paddock/gate.go` in WI-2. Rejected because `CheckGate` reads `WorkflowSpec.Gates` added by WI-1, which would prevent WI-2 from compiling and passing `mise run ci` in a parallel worktree before WI-1 merges. Separating pure `EvaluateGate` (`gate.go`, WI-2) from I/O/workflow-wired `CheckGate` (`gate_check.go`, WI-3) yields true parallel execution with zero merge conflicts.

### 2. Phase 2b Read-Only Go & JSON Contract

Lock the following exported `internal/paddock` symbols and JSON schema as the stable read-only contract consumed by Stage 4 (`pdk hook`) and Phase 2b (`pdk guard`):

```go
// GateSchemaVersion is the schema version emitted in GateCheckResult JSON.
const GateSchemaVersion = 1

// GateRequirement represents one parsed "<role>:<result>" requirement.
type GateRequirement struct {
	Role   string `json:"role"`
	Result string `json:"result"` // "pass"
	Raw    string `json:"raw"`    // "<role>:<result>"
}

// GateEvalOptions configures side-effect-free EvaluateGate evaluation.
type GateEvalOptions struct {
	RunID         string
	WorkItemID    string // optional; empty evaluates across all WIs for (RunID, CommitSHA)
	CommitSHA     string // normalized full lowercase hex (40-hex SHA-1 or 64-hex SHA-256)
	Workflow      string // optional metadata echoed in GateCheckResult
	Gate          string // optional metadata echoed in GateCheckResult
	Requirements  []GateRequirement
	AllowAsserted bool
}

// GateCheckRequest carries the `pdk gate check` inputs. Empty string means unset.
type GateCheckRequest struct {
	RunID         string
	WorkItemID    string
	SHA           string
	Workflow      string
	Gate          string
	Require       []string
	AllowAsserted bool
	LedgerDir     string
	WorkflowsDir  string
	CWD           string
}

// GateMatchedEvent captures the latest matching verdict event for a required role.
type GateMatchedEvent struct {
	Role       string `json:"role"`
	EventID    string `json:"event_id"`
	Timestamp  string `json:"ts"`
	Verdict    string `json:"verdict"`
	Provenance string `json:"provenance"`
	WorkItemID string `json:"wi_id,omitempty"`
	CommitSHA  string `json:"commit_sha"`
	OriginMode string `json:"origin_mode"`
	Target     string `json:"target,omitempty"`
	Summary    string `json:"summary,omitempty"`
}

// GateFailure explains why a single required role did not satisfy the gate.
type GateFailure struct {
	Role       string `json:"role"`
	Required   string `json:"required"`
	Reason     string `json:"reason"`
	EventID    string `json:"event_id,omitempty"`
	Provenance string `json:"provenance,omitempty"`
	Verdict    string `json:"verdict,omitempty"`
	Timestamp  string `json:"ts,omitempty"`
}

// GateCheckResult is the stable Phase 2b read-only JSON payload for `pdk gate check --json`.
type GateCheckResult struct {
	SchemaVersion int                `json:"schema_version"`
	Passed        bool               `json:"passed"`
	RunID         string             `json:"run_id"`
	WorkItemID    string             `json:"wi_id,omitempty"`
	CommitSHA     string             `json:"commit_sha"`
	Workflow      string             `json:"workflow,omitempty"`
	Gate          string             `json:"gate,omitempty"`
	AllowAsserted bool               `json:"allow_asserted"`
	Requirements  []string           `json:"requirements"`
	Matched       []GateMatchedEvent `json:"matched"`
	Failures      []GateFailure      `json:"failures"`
}

func ParseGateRequirement(raw string) (GateRequirement, error)
func EvaluateGate(events []Event, opts GateEvalOptions) GateCheckResult
func CheckGate(ctx context.Context, req GateCheckRequest) (GateCheckResult, error)
```

- `Requirements`, `Matched`, and `Failures` are always initialized as non-nil slices so JSON encodes `[]` (never `null`).
- `AllowAsserted` intentionally omits `omitempty` so `"allow_asserted": false` is always explicit in JSON.
- `EvaluateGate` performs zero file, git, or Herdr I/O; it is a pure function over `(events, opts)`.

### 3. Total Ordering, Filtering & WI Scoping Semantics (`EvaluateGate`)

For each required `GateRequirement` (in input order):
1. Filter `events` to candidates satisfying ALL of:
   - `ev.Kind == "verdict"` (excludes `kind: "memory"` and any other kind)
   - `ev.RunID == opts.RunID`
   - `opts.WorkItemID == "" || ev.WorkItemID == opts.WorkItemID`
   - `ev.CommitSHA == opts.CommitSHA` (exact full lowercase hex match)
   - `ev.OriginMode == "fleet"` (excludes `"swarm"` and empty/unknown modes)
   - `ev.ActorRole == req.Role`
   - `ev.Verdict == "pass" || ev.Verdict == "fail"`
   - `ev.Provenance == "verified" || (opts.AllowAsserted && ev.Provenance == "asserted")`
   - `ev.Timestamp` parses cleanly as `time.RFC3339Nano` (defensive guard for direct Go callers of `EvaluateGate` bypassing `LoadRunEvents`)
   - Note: `ev.Target` (`wi`/`spec`/`final`) is informational and NOT filtered.
2. Track whether any `provenance == "asserted"` candidate existed when `!opts.AllowAsserted` so the failure reason can inform the caller that asserted verdicts were excluded without `--allow-asserted`.
3. Select the **latest** candidate using the strict total-order comparison `isLaterVerdict(a, b)`:
   - Compare parsed UTC timestamps: if `!ta.Equal(tb)`, return `ta.After(tb)`.
   - Exact timestamp tie: `fail` outranks `pass` (`verdictRank("fail") == 1 > verdictRank("pass") == 0`), so `fail` always wins on a tie.
   - Equal timestamp and equal verdict: higher lexical `ev.EventID` wins (`a.EventID > b.EventID`).
4. Decision per required role:
   - No matching candidate -> append `GateFailure` with actionable `Reason` (no `Matched` entry).
   - Latest candidate exists -> append `GateMatchedEvent` (including `event_id` and `provenance`); if `latest.Verdict != req.Result`, also append `GateFailure` naming the superseding `fail` event's `event_id`, `provenance`, `verdict`, and `ts`.
5. `result.Passed = len(result.Failures) == 0`.

### 4. Workflow `gate_<name>` Frontmatter Parsing & Validation (`internal/paddock/workflows.go`)

- Add `Gates map[string][]string \`json:"gates,omitempty"\`` to `WorkflowSpec`.
- In `validateWorkflowFrontmatter(kv map[string]tomlValue)`:
  - For every key with `strings.HasPrefix(k, "gate_")`: check `v.kind != tomlStringArray` **before** the existing `if v.kind == tomlString { continue }` branch (so plain-string `gate_*` values are not silently skipped), returning `fmt.Errorf("line %d: frontmatter key %q expects string array", v.line, k)`.
- In `parseWorkflowMarkdown`:
  - Extract every `gate_<name>` key (where `v.kind == tomlStringArray`) into `gates[strings.TrimPrefix(key, "gate_")]`. Copy/preserve empty arrays as non-nil `[]string{}` so `ValidateWorkflow` detects `gate_foo = []`. Leave `Gates` nil when no `gate_*` keys are present so `json:"gates,omitempty"` omits `"gates"` on workflows without gates.
- In `validateWorkflow`: add `validateGateDeclarations(wf, roleNames, add)` iterating gate names in sorted order:
  - Validate `gateName` with `ValidateIdentifier(gateName)` (`^[a-z0-9][a-z0-9._-]{0,63}$`).
  - Reject `len(entries) == 0` (`gate %q must declare at least one requirement`).
  - For each `entry` in `entries`:
    - Reject duplicates within the same gate (`seen[entry]`).
    - Split on the **last** `:` (`idx := strings.LastIndex(entry, ":")`). Reject missing `:`, empty `<role>`, or empty `<result>`.
    - Validate `roleNames[role]` against Role TOML names (`roleNameSet`); reject unknown roles.
    - Validate `result == "pass"`; reject any other result (e.g. `fail`).
- In `internal/cli/workflow.go`: `writeWorkflowSpec` text output renders a sorted `gates:` line when `len(spec.Gates) > 0` (or `-` when none), while `--json` automatically includes `"gates"` via `WorkflowSpec`.

### 5. Requirement Precedence & CLI Exit Code Contract (`CheckGate` & `internal/cli/gate.go`)

- `ParseGateRequirement(raw string)` finds `idx := strings.LastIndex(raw, ":")` and rejects inputs with no `:` or an empty `<role>` (`idx <= 0`, preventing any negative-index slice panic), empty `<result>`, or `<result> != "pass"` with `ErrInvalidInput`.
- `CheckGate(ctx, req)` validates inputs upfront (wrapping all validation errors in `ErrInvalidInput` -> CLI exit `2`):
  1. `req.RunID` required (`ValidateIdentifier`).
  2. `req.WorkItemID` optional (`ValidateIdentifier` when non-empty).
  3. `req.SHA` required and not starting with `-`.
  4. Pairing check: `(req.Workflow != "") != (req.Gate != "")` -> `ErrInvalidInput` (`--workflow and --gate must be specified together`). When both are set, validate both via `ValidateIdentifier`.
  5. Resolve requirements in strict precedence:
     - **If `len(req.Require) > 0`**: parse every entry via `ParseGateRequirement`, deduplicating identical `<role>:<result>` entries while preserving order.
     - **Else if `req.Workflow != "" && req.Gate != ""`**: resolve workflow sources (`req.WorkflowsDir` override or `DefaultWorkflowSources(cwd)`), call `LoadWorkflowSpecsFromSources` directly (directory/parse I/O failure -> plain error exit `1`; named workflow absent -> `ErrInvalidInput` exit `2`), look up `wf.Gates[req.Gate]` (missing gate or empty slice -> `ErrInvalidInput` exit `2`), parse entries via `ParseGateRequirement` (invalid entry -> `ErrInvalidInput` exit `2`), and deduplicate identical `<role>:<result>` entries while preserving order (matching `--require`).
     - **Else**: default to `[]GateRequirement{{Role: "reviewer", Result: "pass", Raw: "reviewer:pass"}}`.
  6. Normalize `req.SHA` via `NormalizeCommitSHA(ctx, cwd, req.SHA)` (already wraps syntax/length errors in `ErrInvalidInput` -> exit `2`, and git/non-commit/shadowed errors as plain errors -> exit `1`).
  7. Resolve `<repo-key>` via `ResolveRepoKey(ctx, cwd)` (non-git -> plain error -> exit `1`).
  8. Load run events via `LoadRunEvents(ledgerRoot, repoKey, req.RunID)` (corrupt JSON / I/O -> plain error -> exit `1`).
  9. Return `EvaluateGate(events, opts), nil`.
- CLI (`internal/cli/gate.go` & `internal/cli/cli.go`):
  - Subcommand: `pdk gate check [flags]` (`pdk gate` / `pdk gate -h` prints usage and exits `0`; unknown `gate` subcommand prints error + usage to stderr and exits `2`).
  - Repeatable `--require` via custom `stringSliceFlag` (`flag.Value`).
  - Unexpected positional arguments (`fs.NArg() > 0`) print error to stderr and exit `2`.
  - **Exit `1` / Exit `2` output contract (Phase 2b Read-Only Contract)**: On exit `1` (runtime/I/O error) or exit `2` (usage/validation error, including `errors.Is(err, paddock.ErrInvalidInput)`), **stdout MUST remain empty** even when `--json` is specified, and a plain-text error message is written to **stderr** (matching `internal/cli/verdict.go`). JSON `GateCheckResult` is emitted on stdout **only** for exit `0` (`passed: true`) and exit `3` (`passed: false`).
  - Result mapping: emit output (JSON when `--json`, human-readable summary otherwise) to **stdout**; return `0` when `result.Passed`, `3` when `!result.Passed`.

## Risks / Trade-offs

- **Distinguishing missing workflow (`exit 2`) from workflow directory read/parse errors (`exit 1`)** → `GetWorkflowSpecFromSources` currently returns a formatted error for both `LoadWorkflowSpecsFromSources` failures and `"workflow %q not found"`. WI-3 uses `LoadWorkflowSpecsFromSources` directly in `CheckGate` (returning plain error on load failure -> exit `1`, and `ErrInvalidInput` when the named workflow is absent -> exit `2`) without modifying `workflows.go`, keeping WI-1 and WI-3 cleanly decoupled.
- **No `ValidateIdentifier` on `<role>` in `--require` or `gate_<name>`** → Consistent with Stage 1 (`verdict.go`), role names are matched against Role TOML names (`roleNameSet` in `workflow validate`) and `ev.ActorRole` verbatim in `EvaluateGate`, splitting on the **last** `:` so any role name is handled cleanly.
- **Read-only guarantee** → `CheckGate` and `EvaluateGate` never call `WriteEvent`, `SaveState`, or `os.MkdirAll`; unit tests assert that evaluating a missing run creates no directories or files in `ledgerDir`.

## Escalation

<!-- Empty. Record here and stop if implementation hits a Design Doc Revisit Trigger. -->
