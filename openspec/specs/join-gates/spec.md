# join-gates Specification

## Purpose

Deterministic join gate evaluation over the shared event ledger via `pdk gate check`: requirement resolution by strict precedence (`--require` > workflow `gate_<name>` > default `reviewer:pass`), latest-verdict matching on the exact normalized commit SHA (SHA-1/SHA-256) restricted to verified fleet verdicts, deterministic tie-breaking, deterministic exit codes (`0`/`3`/`1`/`2`), and the stable read-only Phase 2b JSON contract.

## Requirements

### Requirement: Deterministic exact-SHA verified fleet verdict evaluation
The system SHALL provide `pdk gate check` backed by side-effect-free evaluation (`EvaluateGate`), exiting `0` (`passed: true`) when the latest matching `kind: "verdict"`, `origin_mode: "fleet"`, `provenance: "verified"` event on the exact normalized commit SHA (SHA-1 or SHA-256) satisfies every required `<role>:<result>`, and exiting `3` (`passed: false` with actionable `failures`) otherwise.

#### Scenario: Latest verified fleet pass on exact SHA exits 0 in both SHA-1 and SHA-256 repositories
- **WHEN** `pdk gate check --run <id> --sha <commit-sha> --json` runs in a SHA-1 or SHA-256 git repository where the latest `kind: "verdict"`, `origin_mode: "fleet"`, `provenance: "verified"` event for every required role on the exact normalized commit SHA has `verdict: "pass"`
- **THEN** the command exits `0` and emits JSON with `passed: true`, normalized `commit_sha`, `allow_asserted: false`, populated `matched` events (including `event_id` and `provenance`), and empty `failures: []`

#### Scenario: Missing verdict or only a different SHA passed exits 3
- **WHEN** `pdk gate check --run <id> --sha <commit-sha> --json` runs and either no matching verdict exists for a required role or only a different commit SHA has a `pass` verdict
- **THEN** the command exits `3` and emits JSON on stdout with `passed: false` and an actionable entry in `failures` identifying the unsatisfied role

#### Scenario: Newer fail superseding earlier pass on the same SHA exits 3
- **WHEN** the ledger contains an earlier `pass` verdict and a newer `fail` verdict (later UTC timestamp) for the same `(run_id, commit_sha, actor_role)`
- **THEN** `pdk gate check` exits `3` with `passed: false` and reports the superseding `fail` event in `failures`

#### Scenario: Exact timestamp tie between pass and fail resolves to fail (exit 3)
- **WHEN** the ledger contains both a `pass` verdict and a `fail` verdict with the exact same UTC timestamp for the same `(run_id, commit_sha, actor_role)`
- **THEN** `fail` wins the tie deterministically and `pdk gate check` exits `3` with `passed: false`

#### Scenario: Fail followed by newer pass (re-review) on the same SHA exits 0
- **WHEN** the ledger contains an earlier `fail` verdict followed by a newer `pass` verdict (later UTC timestamp) for the same `(run_id, commit_sha, actor_role)`
- **THEN** `pdk gate check` exits `0` with `passed: true` and matches the newer `pass` event

#### Scenario: Swarm-origin verdicts and derived memory events are excluded from gate evaluation
- **WHEN** the ledger for `(run_id, commit_sha)` contains only `origin_mode: "swarm"` verdicts and/or `kind: "memory"` events (and no `origin_mode: "fleet"` `kind: "verdict"` event)
- **THEN** `pdk gate check` ignores those events and exits `3` with `passed: false`

#### Scenario: Omitting --wi evaluates across all WIs for (run_id, commit_sha)
- **WHEN** `pdk gate check --run <id> --sha <commit-sha>` runs without `--wi` and matching verdicts exist under one or more `wi_id` values (or empty `wi_id`) for that `(run_id, commit_sha)`
- **THEN** evaluation considers all matching verdicts across all WIs for `(run_id, commit_sha)` per required role; when `--wi <id>` is specified, only verdicts with `wi_id == <id>` are considered

#### Scenario: Asserted verdicts are excluded by default and permitted only with --allow-asserted
- **WHEN** the ledger contains only a `provenance: "asserted"` `fleet` `pass` verdict for `(run_id, commit_sha)`
- **THEN** `pdk gate check --json` without `--allow-asserted` exits `3` (`passed: false`, `allow_asserted: false`), whereas passing `--allow-asserted` exits `0` (`passed: true`, `allow_asserted: true`) and surfaces `"provenance": "asserted"` on the matched event in JSON

### Requirement: Gate requirement precedence and CLI flag validation
The system SHALL resolve gate requirements in strict precedence `--require` > `--workflow` + `--gate` > default (`reviewer:pass`), exit `2` on CLI usage or validation errors (including unpaired `--workflow`/`--gate`, undefined workflow gate, malformed `--require`, invalid identifiers, or unexpected positional arguments), and exit `1` on runtime or I/O errors.

#### Scenario: Requirement precedence resolves --require over --workflow + --gate over default reviewer:pass
- **WHEN** `pdk gate check` is invoked with neither `--require` nor `--workflow`/`--gate`, with `--workflow <name> --gate <gate>`, or with explicit `--require <role:result>` alongside `--workflow <name> --gate <gate>`
- **THEN** default evaluates `reviewer:pass`, `--workflow` + `--gate` evaluates the workflow's `gate_<name>` entries, and explicit `--require` overrides `--workflow` + `--gate`

#### Scenario: Unpaired --workflow/--gate, unknown workflow, undefined gate, malformed --require, or extra positional arguments exit 2
- **WHEN** `pdk gate check` is invoked with `--gate` without `--workflow`, `--workflow` without `--gate`, `--workflow <unknown> --gate <name>` where `<unknown>` does not exist, `--workflow <wf> --gate <undefined>` where `<wf>` does not declare `gate_<undefined>`, a malformed or non-`pass` `--require` value, missing `--run`/`--sha`, invalid `--run`/`--wi` identifier, or any unexpected positional argument
- **THEN** the command exits `2`, stdout is empty (even when `--json` is set), and an actionable plain-text error message is printed on stderr

#### Scenario: Runtime and I/O errors exit 1
- **WHEN** `pdk gate check` runs outside a git repository, cannot resolve `--sha` to a commit in git, or encounters a corrupt JSON event file in the run ledger
- **THEN** the command exits `1`, stdout is empty (even when `--json` is set), and a descriptive plain-text error message is printed on stderr

### Requirement: Phase 2b read-only JSON contract and side-effect-free evaluation
`pdk gate check --json` SHALL emit a versioned, read-only JSON payload containing `schema_version`, `passed`, `run_id`, optional `wi_id`, normalized `commit_sha`, optional `workflow` and `gate`, `allow_asserted`, `requirements`, `matched` (with `event_id` and `provenance`), and `failures`, and evaluation SHALL perform zero writes to the ledger, `state.json`, or repository.

#### Scenario: JSON output exposes stable Phase 2b contract fields without side effects
- **WHEN** `pdk gate check --json` evaluates a passing or failing gate against a run ledger
- **THEN** stdout contains valid JSON with `schema_version: 1`, `passed`, `run_id`, `commit_sha`, `allow_asserted`, non-null `requirements`, non-null `matched` (each entry containing `role`, `event_id`, `ts`, `verdict`, `provenance`, `commit_sha`, `origin_mode`), and non-null `failures`, and no files are created or modified in the ledger directory or workspace
