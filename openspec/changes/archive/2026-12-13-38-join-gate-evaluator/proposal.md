# Proposal

## Issue

- Issue: #38
- Design doc: `docs/design/2026-12-13-shared-ledger-and-join-gates.md` — Stage 3

## Why

Stage 1 (#36) established the concurrency-safe XDG event ledger and provenance-tagged `verdict` recording, but recording verdicts alone does not mechanically prevent unreviewed or stale-SHA integrations. Stage 3 delivers deterministic, CLI-agnostic join gate evaluation (`pdk gate check`), validated workflow `gate_<name>` declarations, and the stable Phase 2b read-only contract (`LoadRunEvents` / `EvaluateGate` / JSON schema / exit codes) needed to unblock Stage 4 (`pdk hook`) and Phase 2b (`pdk guard`).

## What Changes

- Extend workflow `+++` frontmatter parsing (`WorkflowSpec.Gates`) to accept flat `gate_<name> = ["<role>:<result>", ...]` string arrays, expose `gates` in `pdk workflow get <name> --json`, and validate `gate_<name>` declarations offline in `pdk workflow validate` (type check, non-empty array, no duplicates, gate name identifier syntax `^[a-z0-9][a-z0-9._-]{0,63}$`, `<role>` split on last `:` matching known Role TOML names, and `<result>` equal to `pass`).
- Add a side-effect-free Join Gate evaluation engine (`EvaluateGate` and `CheckGate` in `internal/paddock`) that evaluates exact-SHA (SHA-1 40-hex and SHA-256 64-hex), `kind: "verdict"`, `origin_mode: "fleet"`, `provenance: "verified"` (or `"asserted"` with explicit `--allow-asserted`) events using the deterministic total-order key `(parsed ts UTC, fail wins over pass on exact ts tie, lexical event_id)`.
- Add `pdk gate check --run <id> [--wi <id>] --sha <commit-sha> [--workflow <name>] [--gate <name>] [--require <role:result>...] [--allow-asserted] [--ledger-dir <dir>] [--workflows-dir <dir>] [--json]` with requirement precedence `--require` > `--workflow` + `--gate` > default (`reviewer:pass`), strict flag validation (`--workflow`/`--gate` pairing, undefined gate, extra positional args), deterministic exit codes (`0` pass, `3` gate fail, `1` runtime/I/O error, `2` usage/validation error), and the stable Phase 2b read-only JSON contract.

## Capabilities

### New Capabilities
- `join-gates`: Deterministic Join Gate evaluation (`pdk gate check`), requirement resolution precedence, exact-SHA verified fleet verdict matching, tie-breaking semantics, exit code contract (`0`/`3`/`1`/`2`), and Phase 2b read-only JSON output.

### Modified Capabilities
- `workflow-definitions`: Parse flat `gate_<name> = ["<role>:<result>", ...]` string arrays in `+++` frontmatter into `WorkflowSpec.Gates`, surface `gates` in `pdk workflow get --json`, and validate `gate_<name>` declarations in `pdk workflow validate`.

## Impact

- Affected code:
  - `internal/paddock/workflows.go`, `workflows_test.go` — `WorkflowSpec.Gates`, `gate_<name>` frontmatter type enforcement and extraction, and `ValidateWorkflow` gate validation rules.
  - `internal/cli/workflow.go`, `workflow_test.go` — `pdk workflow get` text/JSON `gates` output and `pdk workflow validate` CLI tests for `gate_<name>`.
  - `internal/paddock/gate.go`, `gate_test.go` — side-effect-free `EvaluateGate`, `GateSchemaVersion`, `GateRequirement`, `ParseGateRequirement`, `GateEvalOptions`, `GateCheckRequest`, `GateMatchedEvent`, `GateFailure`, `GateCheckResult`, and unit tests.
  - `internal/paddock/gate_check.go`, `gate_check_test.go` — `CheckGate` orchestration wiring requirement precedence (`--require` > `--workflow`+`--gate` > default `reviewer:pass`), `ResolveRepoKey`, `NormalizeCommitSHA`, `LoadRunEvents`, and `EvaluateGate`.
  - `internal/cli/gate.go`, `gate_test.go`, `internal/cli/cli.go`, `cli_test.go` — `pdk gate check` CLI flags, text/JSON output, exit code mapping (`0`/`3`/`1`/`2`), subcommand dispatch, and offline CLI tests.
- Dependencies: Depends on Stage 1 (#36) (`ResolveRepoKey`, `NormalizeCommitSHA`, `LoadRunEvents`, `Event`, `ErrInvalidInput`, `ValidateIdentifier`). Go standard library only.
- Negative scope (intentionally unchanged):
  - Opt-in `git pre-push` hook installation and execution (`pdk hook`) (Stage 4).
  - Adding `gate_integrate` / `gate_push` to `.paddock/workflows/issue-to-pr.md` or syncing docs/skills (Stage 5).
  - Derived project memory (`pdk memory add|list`) (Stage 2, parallelizable); `EvaluateGate` ignores `kind != "verdict"` events without depending on memory-specific fields.
  - Slot-scoped gate targets, boolean AND/OR gate expressions, threshold counts (e.g., `2-of-3`), or allowing `--allow-asserted` in workflow frontmatter.
  - Capability tables, `pdk guard`, and CLI `PreToolUse` hook adapters (Phase 2b).
