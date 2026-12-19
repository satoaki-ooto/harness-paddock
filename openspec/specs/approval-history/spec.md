# approval-history Specification

## Purpose

Cross-repository, run-optional structured approval observation recording and listing (`pdk approval record` / `pdk approval list`) persisted in a dedicated `<ledger-root>/approvals/events/` stream with closed-enum non-echoing validation, 3-state `offered` preservation, opt-in opaque repository correlation, and strict isolation from Phase 2a run ledgers.

## Requirements

### Requirement: Dedicated approval history storage and Unix owner-only permissions
The system SHALL persist approval observations as immutable 1-file-per-event JSON files (`schema_version: 2`, `kind: "approval"`) under `<ledger-root>/approvals/events/<unixnano>-<16hex>.json` using the standard ledger-root precedence and atomic temp-file rename, creating newly created directories as `0700` and files as `0600` on Unix while isolating the stream from run ledgers. Listing SHALL accept stored records with `schema_version` from `1` through the current schema version, so records written before a version bump (v1) remain readable.

#### Scenario: Newly created approval history directories and files have owner-only Unix permissions
- **WHEN** `pdk approval record` writes the first approval observation into a non-existent isolated `--ledger-dir` on Unix (including under umask `000`)
- **THEN** the command exits `0`, creates `<ledger-root>/approvals/` and `<ledger-root>/approvals/events/` with permission mode `0700`, and creates the event `.json` file with permission mode `0600`

#### Scenario: Concurrent approval submissions produce zero corrupted or lost event files
- **WHEN** multiple writers concurrently submit valid approval observations to the same `<ledger-root>`
- **THEN** every submission succeeds with a unique `event_id` (`apv-<unixnano>-<16hex>`), zero files are corrupted or lost, and listing returns every recorded observation in deterministic order (ascending parsed UTC `ts`, then lexical `event_id`)

#### Scenario: Malformed approval record fails approval listing visibly without affecting run-ledger memory, verdict, or gate results
- **WHEN** `<ledger-root>/approvals/events/` contains a malformed or invalid `.json` file alongside an existing run under `<ledger-root>/<repo-key>/runs/<run_id>/events/` containing memory and verdict events
- **THEN** `pdk approval list --ledger-dir <dir>` fails visibly with exit code `1` without echoing file contents, while `pdk memory list`, `pdk verdict list`, and `pdk gate check` for that run continue to succeed with unchanged results

### Requirement: Cross-repository, run-optional approval observation recording (`pdk approval record`)
The system SHALL provide `pdk approval record [--repo-context] [--ledger-dir DIR] [--json]` reading a single JSON observation payload (at most 65536 bytes) from stdin without requiring a Git checkout, Herdr session, or active run, assigning `schema_version: 2`, `kind: "approval"`, a unique `event_id`, and an RFC3339Nano UTC `ts` from a single UTC instant.

#### Scenario: Recording the Git example outside Git without Herdr or a run succeeds and lists identically across unrelated repositories
- **WHEN** `pdk approval list --ledger-dir <dir> --json` runs against an empty isolated ledger root, then `pdk approval record --ledger-dir <dir>` records the design's Git example (`harness: "agy"`, `request_kind: "command"`, `operation: "git"`, four offered options, `recommendation: "once"`, `choice: "unknown"`, `choice_source: "unknown"`, `effective_scope: {"duration": "unknown", "match": "unknown", "target": "unknown"}`) from a non-Git directory with `HERDR_ENV` unset and no run, and then `pdk approval list --ledger-dir <dir> --json` runs from two unrelated Git repositories
- **THEN** the initial empty list exits `0` and outputs `[]`, the record command exits `0`, and both subsequent list invocations exit `0` and return the exact same single event containing `schema_version: 2`, `kind: "approval"`, a non-empty `event_id`, a UTC RFC3339Nano `ts`, `choice: "unknown"`, `choice_source: "unknown"`, and `effective_scope: {"duration": "unknown", "match": "unknown", "target": "unknown"}`

### Requirement: Explicit subject context and opt-in opaque repository correlation
The system SHALL keep `subject` (`run_id`, `role`) and `repository` strictly opt-in: `pdk approval record` SHALL NEVER read observer Herdr/run/state context or record `pane_id`, and when `--repo-context` is passed SHALL derive an opaque `repository` key (`rc1-<32hex>`) via per-ledger-root `0600` HMAC-SHA256 over the canonical `git-common-dir` without disclosing repo names or paths.

#### Scenario: Omitting subject context inside a managed Herdr pane leaves observer identity out of subject fields
- **WHEN** `pdk approval record` runs inside a managed Herdr pane (`HERDR_ENV=1`, `$HERDR_PANE_ID`, `PADDOCK_RUN_ID`, and a `terminal_id`-anchored `state.json` entry carrying `run_id`, `role`, and `pane_id`) with a payload omitting `subject` and without `--repo-context`
- **THEN** the command exits `0` and neither the stored event file nor the `--json` output contains a `subject` key, a `repository` key, the observer's `run_id`, the observer's `role`, or the observer's `pane_id`

#### Scenario: Opt-in repository correlation produces identical opaque keys across linked worktrees without disclosing name or path
- **WHEN** `pdk approval record --repo-context` runs from a primary Git repository checkout and again from a linked `git worktree` of that repository using the same ledger root
- **THEN** both recorded events carry the exact same `repository` value matching `^rc1-[0-9a-f]{32}$`, an unrelated repository or a different ledger root produces a different key, and neither the persisted event files on disk nor the `pdk approval list --json` output contain the repository name, worktree path, common-dir path, or Phase 2a name-bearing `<repo-key>`

#### Scenario: Requesting --repo-context outside a Git repository fails without writing an event
- **WHEN** `pdk approval record --repo-context` is invoked from a non-Git directory
- **THEN** the command exits `1` with a fixed diagnostic message that does not echo the working directory or Git stderr, and writes no approval event file

### Requirement: Closed enumerations and independent observation fields
The system SHALL validate every observation field (`kind`, `harness`, `request_kind`, `operation`, `recommendation`, `choice`, `choice_source`, and `effective_scope` dimensions) against closed code-defined enumerations, preserve each field independently, distinguish `recommendation: "none"` from `"unknown"`, exclude `"deny"` from `effective_scope.duration`, and enforce `choice`/`choice_source` consistency.

#### Scenario: Known recommendation, human choice, source, and observed scope round-trip independently and distinguish none from unknown
- **WHEN** an observer records one observation with `recommendation: "once"`, `choice: "session"`, `choice_source: "human_report"`, and `effective_scope: {"duration": "unknown", "match": "prefix", "target": "worktree"}`, a second observation with `recommendation: "none"`, and a third with `recommendation: "unknown"`
- **THEN** all three observations round-trip through storage and `pdk approval list --json` with every field preserved verbatim, `recommendation: "none"` remaining distinct from `recommendation: "unknown"`, and `effective_scope.duration: "unknown"` coexisting with `match: "prefix"` and `target: "worktree"`

### Requirement: Three-state `offered` preservation and validation
The system SHALL require an explicit `offered` key that round-trips identically across `null` (unseen/partial), `[]` (confirmed empty), and a canonically ordered nonempty array of option objects with per-option `match` rules, rejecting omissions, placeholders, duplicates, invalid `match` pairing, and any known `choice` absent from a nonempty `offered` list.

#### Scenario: All three offered states round-trip and preserve per-option matching rules in canonical order
- **WHEN** an observer records observations with `offered: null`, `offered: []`, and `offered: [{"choice": "deny"}, {"choice": "persistent", "match": "any"}, {"choice": "session", "match": "prefix"}, {"choice": "once"}]`
- **THEN** `pdk approval list --json` returns `null`, `[]`, and the nonempty array in canonical `(choice, match)` order (`once`, `session`/`prefix`, `persistent`/`any`, `deny`), preserving each option's distinct `match` rule; a known `choice` is accepted when `offered` is `null` or `[]`

#### Scenario: Missing offered, placeholders, duplicate options, invalid match pairing, refusal as duration, and choice absent from nonempty offered are rejected
- **WHEN** `pdk approval record` receives an omitted `offered`, scalar `"unknown"`, placeholder array `["unknown"]` or `[{"choice": "unknown"}]`, duplicate `{"choice": "session", "match": "prefix"}` entries, `{"choice": "session"}` without `match`, `{"choice": "once", "match": "exact"}`, `effective_scope.duration: "deny"`, `choice: "once"` with `choice_source: "unknown"`, or a known `choice: "persistent"` when `offered` is `[{"choice": "once"}, {"choice": "deny"}]`
- **THEN** the command exits `2`, writes no event file or directory, and reports the violated field and constraint without echoing rejected input

### Requirement: Non-echoing rejection of unsupported fields, raw input, and invalid arguments
The system SHALL reject unsupported payload fields, unknown CLI flags, invalid flag values, unknown subcommands, unexpected positional arguments, and invalid enum or identifier values with exit code `2` before creating any directory or file, emitting only schema-constant or fixed usage diagnostics that never echo rejected input.

#### Scenario: Unsupported fields, raw command input, token-like operation values, and invalid CLI arguments fail without writing or echoing rejected input
- **WHEN** `pdk approval record` or `pdk approval` is invoked with a canary string in `--operation=<canary>`, `--<canary>`, `--json=<canary>`, `-<canary>=x`, positional argument `<canary>`, unknown subcommand `<canary>`, payload `"command": "<canary>"`, payload `"<canary>": "x"`, `"operation": "<canary>"`, `"offered": ["<canary>"]`, `"subject": {"run_id": "<CANARY>"}`, or malformed JSON containing `<canary>`
- **THEN** every invocation exits `2`, creates no event file under `<ledger-root>/approvals/events/`, and neither stdout nor stderr contains the canary string

### Requirement: Deterministic cross-repository approval listing (`pdk approval list`)
The system SHALL provide `pdk approval list [--ledger-dir DIR] [--json]` reading `<ledger-root>/approvals/events/` independently of cwd without invoking Git, skipping subdirectories, dotfiles, `*.tmp`, and non-`.json` files, returning `[]` when empty under `--json`, sorting by `(UTC ts, event_id)`, and exiting `1` on malformed records or `2` on invalid arguments without echo.

#### Scenario: Approval list skips dotfiles and .tmp files and orders events deterministically
- **WHEN** `<ledger-root>/approvals/events/` contains `.approval-123.tmp`, `.DS_Store`, a subdirectory, and multiple valid approval `.json` files including two events sharing the same timestamp
- **THEN** `pdk approval list --ledger-dir <dir> --json` exits `0`, ignores the dotfile, `.tmp` file, and subdirectory, and emits the valid events sorted by ascending UTC `ts` and then lexical `event_id`
