# project-memory Specification

## Purpose

TBD - created by archiving change 37-derived-project-memory. Update Purpose after archive.

## Requirements

### Requirement: Derived project memory recording (`pdk memory add`)
The system SHALL provide `pdk memory add --type decision|nit|handoff --body <text> [--run <id>] [--wi <id>] [--ref <ref>...] [--role <role>] [--mode fleet|swarm] [--ledger-dir <dir>] [--state-file <path>] [--json]` to atomically write a `kind: "memory"` event (`schema_version: 1`) into the run ledger and return the recorded event metadata.

#### Scenario: Valid memory note is written atomically and returns event metadata
- **WHEN** `pdk memory add --type nit --body "extract shared helper" --ref "internal/paddock/state.go:42" --ref "docs/design/2026-12-13-shared-ledger-and-join-gates.md" --run run-1 --wi wi-1 --role reviewer --json` is executed
- **THEN** the command exits `0`, atomically writes one `kind: "memory"` event file under `<ledger-root>/<repo-key>/runs/run-1/events/<unix-ns>-<rand-hex>-memory.json` with `schema_version: 1`, `memory_type: "nit"`, `body: "extract shared helper"`, `refs: ["internal/paddock/state.go:42", "docs/design/2026-12-13-shared-ledger-and-join-gates.md"]`, `run_id: "run-1"`, `wi_id: "wi-1"`, `actor_role: "reviewer"`, `origin_mode: "fleet"`, and empty `provenance`, and emits the recorded event JSON on stdout

#### Scenario: Optional role and refs may be omitted on memory add
- **WHEN** `pdk memory add --type decision --body "keep schema_version 1" --run run-1 --json` is executed outside Herdr without `--role`, `--wi`, `--ref`, or `--mode`
- **THEN** the command exits `0`, writes a `kind: "memory"` event with `memory_type: "decision"`, `body: "keep schema_version 1"`, `run_id: "run-1"`, `origin_mode: "fleet"`, and omitted optional fields (`actor_role`, `wi_id`, `refs`)

#### Scenario: Invalid --type, empty --body, invalid flags, missing run_id, or extra positional arguments fail fast with exit 2
- **WHEN** `pdk memory add` is invoked with an unsupported or missing `--type` (not `decision`, `nit`, or `handoff`), an empty or whitespace-only `--body`, an invalid `--run`, `--wi`, `--mode`, or `--ref`, no resolved `run_id`, or unexpected positional arguments
- **THEN** the command fails fast offline with exit code `2` and writes no ledger file

### Requirement: Best-effort Herdr pane context defaults with explicit-flag fallback
Under `HERDR_ENV=1`, `pdk memory add` SHALL populate default identity fields from the verified pane context (`$HERDR_PANE_ID`, `state.json`, and live `terminal_id` anchor) when available, and SHALL fall back to explicit flags without failing closed when the pane is untracked or stale.

#### Scenario: Verified Herdr pane populates default identity fields on memory add
- **WHEN** `pdk memory add --type handoff --body "WI-2 ready for integration" --json` runs under `HERDR_ENV=1` from a tracked, `terminal_id`-anchored pane with recorded `run_id`, `wi_id`, `role`, `workflow`, `slot`, `attempt_id`, and empty `mode`
- **THEN** the command exits `0` and writes a `kind: "memory"` event populated with the pane's verified `run_id`, `wi_id`, `actor_role`, `workflow`, `slot`, `attempt_id`, `pane_id`, and `origin_mode: "fleet"`

#### Scenario: Overriding --role on the same run clears slot while preserving pane run context
- **WHEN** `pdk memory add --type decision --body "defer refactor" --wi wi-2 --role tech-lead --mode swarm --json` runs under `HERDR_ENV=1` from a verified pane whose recorded `run_id` is `run-1`, `wi_id` is `wi-1`, `role` is `reviewer`, and `slot` is `reviewer`
- **THEN** the command exits `0` and records `run_id: "run-1"`, `wi_id: "wi-2"`, `actor_role: "tech-lead"`, `origin_mode: "swarm"`, and empty/omitted `slot`, while preserving the pane's `attempt_id`, `workflow`, and `pane_id`

#### Scenario: Overriding --run to a different run clears all pane-derived attributes
- **WHEN** `pdk memory add --type handoff --body "cross-run note" --run run-2 --role tech-lead --json` runs under `HERDR_ENV=1` from a verified pane whose recorded `run_id` is `run-1` (with recorded `wi_id`, `attempt_id`, `workflow`, `slot`, and `pane_id`)
- **THEN** the command exits `0` and writes a `kind: "memory"` event to `run-2` using only the explicit flags (`run_id: "run-2"`, `actor_role: "tech-lead"`, `origin_mode: "fleet"`) with `attempt_id`, `workflow`, `slot`, `pane_id`, and `wi_id` empty/omitted

#### Scenario: Untracked or stale pane under HERDR_ENV=1 falls back to explicit flags
- **WHEN** `pdk memory add --type nit --body "minor typo" --run run-1 --role reviewer --json` runs under `HERDR_ENV=1` from an untracked pane or a pane whose `terminal_id` anchor is missing or mismatched
- **THEN** the command does not fail closed; it exits `0` and writes a `kind: "memory"` event using the explicit `--run` and `--role` flags with `origin_mode: "fleet"` and empty `pane_id`/`workflow`/`slot`/`attempt_id`

#### Scenario: Untracked or stale pane without explicit --run fails fast with exit 2
- **WHEN** `pdk memory add --type nit --body "minor typo"` runs under `HERDR_ENV=1` from an untracked or stale pane without `--run`
- **THEN** the command fails fast with exit code `2` and writes no ledger file

### Requirement: Non-git canonical working directory `<repo-key>` fallback for memory commands
The system SHALL allow `pdk memory add` and `pdk memory list` to succeed outside a git repository by deriving `<repo-key>` from the symlink-resolved canonical working directory using the same `<sanitized-name>-<sha256[:12]>` formatting rules as git repositories, while resolving to the canonical git `<repo-key>` when invoked inside a git repository.

#### Scenario: Memory add and list succeed outside a git repository using canonical cwd repo-key
- **WHEN** `pdk memory add --type decision --body "standalone note" --run run-1 --ledger-dir <dir>` and `pdk memory list --run run-1 --ledger-dir <dir> --json` are executed in a non-git directory (including via a symlink pointing to that directory)
- **THEN** both commands exit `0`, resolve to the exact same `<sanitized-name>-<sha256[:12]>` derived from the symlink-resolved canonical directory path, and `pdk memory list` returns the recorded event

#### Scenario: Memory commands inside a git repository share the canonical git repo-key across linked worktrees
- **WHEN** `pdk memory add` is executed in a normal git repository and `pdk memory list` is executed in a linked `git worktree` of that repository
- **THEN** both resolve to the exact same git `<repo-key>` and `pdk memory list` returns the recorded memory event

#### Scenario: Non-repository git errors do not fall back to cwd and exit 1
- **WHEN** `pdk memory add` or `pdk memory list` encounters a git resolution error other than "not a git repository" (such as a corrupt `.git` directory, dubious ownership, missing `git` binary, or cancelled context)
- **THEN** the command does not fall back to a `cwd`-derived `<repo-key>`, exits `1`, and writes no ledger file

### Requirement: Deterministic memory listing and strict verdict isolation
The system SHALL provide `pdk memory list [--run <id>] [--wi <id>] [--type decision|nit|handoff] [--ledger-dir <dir>] [--json]` returning only matching `kind: "memory"` events in deterministic chronological order (ascending UTC timestamp, then lexical `event_id`), excluding all `kind: "verdict"` events, and `pdk verdict list --run <id> [--json]` SHALL exclude all `kind: "memory"` events stored in the same run ledger.

#### Scenario: Memory list filters by run, wi, and type in deterministic order and excludes verdicts
- **WHEN** a run ledger contains both `kind: "verdict"` and `kind: "memory"` events across multiple `wi_id` values and `memory_type` values, and `pdk memory list --run <id> [--wi <id>] [--type decision|nit|handoff] [--ledger-dir <dir>] [--json]` is executed
- **THEN** the command exits `0`, returns only `kind: "memory"` events matching the provided filters in deterministic order (ascending UTC `ts`, then lexical `event_id`), excludes all `kind: "verdict"` events, and emits `[]` under `--json` when no events match

#### Scenario: Memory list without --run scans all runs for the resolved repo-key in deterministic order
- **WHEN** `pdk memory list [--wi <id>] [--type decision|nit|handoff] [--ledger-dir <dir>] [--json]` is executed without `--run` against a ledger containing memory and verdict events across multiple runs
- **THEN** the command exits `0`, returns all matching `kind: "memory"` events across those runs in deterministic order (ascending UTC `ts`, then lexical `event_id`), and excludes all `kind: "verdict"` events

#### Scenario: Memory list rejects invalid filter flags or extra positional arguments with exit 2 and corrupt ledger JSON with exit 1
- **WHEN** `pdk memory list` receives an invalid `--type`, invalid `--run` or `--wi` identifier, or unexpected positional arguments, OR reads a run directory containing a corrupt `.json` event file
- **THEN** invalid flags or positional arguments exit `2`, while a corrupt `.json` event file exits `1`

#### Scenario: Verdict list excludes all memory events stored in the same run ledger
- **WHEN** a run ledger contains both `kind: "verdict"` and `kind: "memory"` events for the same `run_id` and `pdk verdict list --run <id> [--ledger-dir <dir>] [--json]` is executed
- **THEN** the command exits `0` and returns only `kind: "verdict"` events, excluding all `kind: "memory"` events
