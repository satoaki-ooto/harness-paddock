# Event Ledger Specification

## Purpose

Provides a concurrency-safe, append-only XDG event ledger keyed by canonical repository identity and run ID, with SHA-1/SHA-256 commit SHA normalization and provenance-tagged review verdict recording and listing.

## ADDED Requirements

### Requirement: Canonical repository key normalization
The system SHALL resolve any normal git repository, linked `git worktree`, or bare git repository to a canonical `<repo-key>` formatted as `<sanitized-name>-<sha256[:12]>`, where `<sha256[:12]>` is computed from the pre-sanitization symlink-resolved absolute `git-common-dir` path, and `<sanitized-name>` uses only lowercase `[a-z0-9._-]`, has no leading `.`, falls back to `repo` if empty, and is truncated to at most 64 characters.

#### Scenario: Normal repository and linked worktree resolve to the exact same repo-key
- **WHEN** `<repo-key>` is resolved from a normal git repository and from a linked `git worktree` of that repository
- **THEN** both resolve to the exact same `<sanitized-name>-<sha256[:12]>` matching lowercase `[a-z0-9._-]`, no leading `.`, and name length <= 64 characters

#### Scenario: Bare repository resolves to canonical repo-key without trailing .git
- **WHEN** `<repo-key>` is resolved inside a bare git repository (e.g., `My.Repo.git`)
- **THEN** the trailing `.git` suffix is stripped before sanitization and the resulting `<repo-key>` is formatted as `<sanitized-name>-<sha256[:12]>` with lowercase `[a-z0-9._-]`, no leading `.`, and name length <= 64 characters

#### Scenario: Special characters, leading dots, and long names are sanitized safely
- **WHEN** a repository directory name contains uppercase letters, spaces or disallowed symbols, leading `.` characters (or consists solely of dots), or exceeds 64 characters
- **THEN** `<sanitized-name>` lowercases the name, replaces characters outside `[a-z0-9._-]` with `-`, strips leading `.` (falling back to `repo` when empty), truncates to at most 64 characters, and hashes the pre-sanitization canonical `git-common-dir` path for `<sha256[:12]>`

### Requirement: Concurrency-safe XDG 1-file-per-event ledger persistence
The system SHALL persist ledger events as immutable 1-file-per-event JSON files (`schema_version: 1`) under `$XDG_STATE_HOME/paddock/ledger/<repo-key>/runs/<run_id>/events/` (defaulting to `~/.local/state/paddock/ledger/...`), allow overriding the ledger root via `PADDOCK_LEDGER_DIR` or `--ledger-dir`, and enforce `^[a-z0-9][a-z0-9._-]{0,63}$` on `run_id` and `wi_id`.

#### Scenario: Ledger root honors --ledger-dir over PADDOCK_LEDGER_DIR over XDG_STATE_HOME over default
- **WHEN** an event is written or listed with `--ledger-dir`, `PADDOCK_LEDGER_DIR`, `XDG_STATE_HOME`, or none of them set
- **THEN** the ledger root resolves in strict precedence `--ledger-dir` > `PADDOCK_LEDGER_DIR` > `$XDG_STATE_HOME/paddock/ledger` > `~/.local/state/paddock/ledger`, storing events under `<ledger-root>/<repo-key>/runs/<run_id>/events/<unix-ns>-<rand-hex>-<kind>.json`

#### Scenario: Invalid run_id or wi_id fails fast without writing files
- **WHEN** a `run_id` or `wi_id` violates `^[a-z0-9][a-z0-9._-]{0,63}$` (such as `../escape`, uppercase letters, or spaces)
- **THEN** the command fails fast with a non-zero exit code and writes no ledger files

#### Scenario: Concurrent writes to the same run_id produce zero corrupted or lost event files
- **WHEN** multiple writers concurrently record verdict events to the same `run_id`
- **THEN** every event is written atomically via temporary file and rename, producing zero corrupted or lost event files, and reading the run returns all recorded events

#### Scenario: Reading run events skips dotfiles and .tmp files and fails with exit 1 on corrupt JSON
- **WHEN** a run's `events/` directory contains dotfiles (e.g., `.state-123.tmp` or `.DS_Store`) and `.tmp` files alongside valid `.json` event files, or contains a corrupt `.json` event file
- **THEN** dotfiles and `.tmp` files are skipped without error, while any corrupt `.json` event file causes the read to fail with exit code `1`

### Requirement: Shared SHA-1 and SHA-256 commit SHA normalization
The system SHALL normalize commit references given as `HEAD` or as a lowercase hexadecimal SHA prefix of at least 4 and at most the repository's full SHA length (abbreviated or full SHA) to full lowercase hexadecimal commit SHAs matching the repository's git object format (40 hex chars for SHA-1, 64 hex chars for SHA-256), while rejecting any other input (including option-like inputs, branch/tag names, and uppercase hex), non-commit objects, abbreviated SHAs that a same-named ref resolves to a different commit, and non-git directories for `pdk verdict record`.

#### Scenario: HEAD, abbreviated SHAs, and full SHAs normalize in both SHA-1 and SHA-256 repositories
- **WHEN** `HEAD`, an abbreviated commit SHA, or a full commit SHA is passed to `pdk verdict record --sha` or `pdk verdict list --sha` in a SHA-1 repository or a SHA-256 repository
- **THEN** the SHA is normalized to a 40-character lowercase hex string in SHA-1 repositories and a 64-character lowercase hex string in SHA-256 repositories

#### Scenario: Option-like inputs, non-commit objects, and non-git directories are rejected
- **WHEN** `--sha` receives an option-like value (such as `--all`), a tree/blob or nonexistent object reference, or `pdk verdict record` runs outside a git repository
- **THEN** the command fails with a non-zero exit code and writes no event file

#### Scenario: Branch/tag names and ref-shadowed abbreviated SHAs are rejected
- **WHEN** `--sha` receives a branch or tag name (such as `main`), or an abbreviated SHA for which a same-named branch or tag points to a commit whose SHA does not begin with that abbreviation
- **THEN** the command fails with a non-zero exit code and writes no event file (never recording the verdict against the ref's commit)

### Requirement: Herdr-verified verdict recording (provenance: verified)
Under `HERDR_ENV=1`, `pdk verdict record --sha <sha> --result pass|fail` SHALL resolve verified pane identity via `$HERDR_PANE_ID`, `state.json`, and the live `terminal_id` anchor, record a `kind: "verdict"` event with `provenance: "verified"`, normalize an empty recorded `mode` to `"fleet"`, and fail closed without writing an event on untracked/stale panes, missing verified `run_id`, contradictory explicit flags, or backfill attempts.

#### Scenario: Verified Herdr pane records verdict with provenance verified and empty mode normalized to fleet
- **WHEN** `pdk verdict record --sha <sha> --result pass` runs under `HERDR_ENV=1` from a tracked, `terminal_id`-anchored pane with a recorded `run_id` and empty recorded `mode`
- **THEN** the command exits `0` and writes a `kind: "verdict"` event with `schema_version: 1`, `provenance: "verified"`, `verdict: "pass"`, normalized `commit_sha`, `origin_mode: "fleet"`, default `target: "wi"`, and the pane's verified identity fields

#### Scenario: Untracked, unanchored, stale pane, or missing verified run_id fails closed
- **WHEN** `pdk verdict record` runs under `HERDR_ENV=1` from an untracked pane, a pane with a missing or mismatched `terminal_id` (including after a role change), or a tracked pane whose recorded `run_id` is empty
- **THEN** the command exits non-zero, writes no event file, does not fall back to `provenance: "asserted"`, and directs the caller to spawn via `pdk spawn --slot reviewer --run <id>`

#### Scenario: Contradictory explicit flags or backfill attempts for role, run_id, slot, or workflow fail closed
- **WHEN** `pdk verdict record` runs under `HERDR_ENV=1` and an explicit `--role`, `--run`, `--wi`, `--mode`, or `--slot` contradicts a non-empty verified context field (including `--mode fleet` on a `swarm` pane), or attempts to backfill an empty verified `role`, `run_id`, `slot`, or `workflow`
- **THEN** the command exits non-zero and writes no event file

#### Scenario: Optional --wi and --mode may be supplied when verified context leaves them empty
- **WHEN** `pdk verdict record --sha <sha> --result pass --wi wi-1 --mode fleet` runs under `HERDR_ENV=1` from a verified pane whose recorded `wi_id` and `mode` are empty
- **THEN** the command exits `0` and records `wi_id: "wi-1"` and `origin_mode: "fleet"` with `provenance: "verified"`

### Requirement: Offline/CI asserted verdict recording (provenance: asserted)
Outside Herdr (`HERDR_ENV != 1`), `pdk verdict record` SHALL accept explicit provenance flags (`--run`, `--role`, and optional `--wi`, `--slot`, `--mode`, `--target`, `--summary`, `--ledger-dir`, `--json`) and record a `kind: "verdict"` event with `provenance: "asserted"`.

#### Scenario: Outside Herdr records asserted verdict with optional target, summary, and JSON output
- **WHEN** `pdk verdict record --sha <sha> --result fail --run run-1 --role reviewer --wi wi-2 --target spec --summary "missing scenario" --json` runs with `HERDR_ENV != 1`
- **THEN** the command exits `0`, writes a `kind: "verdict"` event with `provenance: "asserted"`, `verdict: "fail"`, `origin_mode: "fleet"`, `target: "spec"`, and `summary: "missing scenario"`, and emits the recorded event as JSON on stdout

#### Scenario: Invalid result, invalid target, or missing required flags fail fast
- **WHEN** `pdk verdict record` is invoked with a missing `--sha`, missing or invalid `--result` (not `pass` or `fail`), invalid `--target` (not `wi`, `spec`, or `final`), or missing `--run`/`--role` outside Herdr
- **THEN** the command exits non-zero with a usage/validation error and writes no event file

### Requirement: Deterministic verdict listing
The system SHALL provide `pdk verdict list --run <id> [--wi <id>] [--sha <sha>] [--ledger-dir <dir>] [--json]` returning only `kind: "verdict"` events matching the filters in deterministic chronological order.

#### Scenario: Verdict list filters by run, wi, and normalized sha in deterministic order
- **WHEN** `pdk verdict list --run <id> [--wi <id>] [--sha <sha>] [--ledger-dir <dir>] [--json]` is executed against a run ledger containing multiple verdict events (and any non-verdict events)
- **THEN** the command exits `0`, excludes non-verdict events, filters by `--wi` and normalized `--sha` when provided, and emits matching verdict events in deterministic order (ascending UTC timestamp, then lexical `event_id`; empty results emit `[]` under `--json`)
