# Proposal

## Issue

- Issue: #36
- Design doc: `docs/design/2026-12-13-shared-ledger-and-join-gates.md` — Stage 1

## What Changes

- Add canonical `<repo-key>` resolution (`<sanitized-name>-<sha256[:12]>`) across normal git repositories, linked `git worktree` checkouts, and bare repositories, unifying normal checkouts and their linked worktrees to the exact same key.
- Add an append-only, concurrency-safe 1-file-per-event JSON ledger under XDG state (`$XDG_STATE_HOME/paddock/ledger/<repo-key>/runs/<run_id>/events/`, defaulting to `~/.local/state/paddock/ledger/...`, overridable via `PADDOCK_LEDGER_DIR` or `--ledger-dir`) with `run_id`/`wi_id` identifier validation, atomic rename writes, dotfile/`.tmp` skipping on read, and exit `1` failure on corrupt JSON event files.
- Add shared commit SHA normalization supporting `HEAD`, abbreviated SHAs, and full SHAs in both SHA-1 (40 lowercase hex) and SHA-256 (64 lowercase hex) git repositories while rejecting option-like inputs, non-commit objects, and non-git directories for `pdk verdict record`.
- **BREAKING (anchor behavior on role change)**: Update `SetRole` (`pdk role set`) so changing a pane's `Role` to a different role clears its recorded `terminal_id` anchor in `state.json` while preserving `run_id` and other identity fields (causing `pdk context` to fail closed and `pdk list --run` to exclude the pane via filtering), while changing only `Purpose` preserves `terminal_id`.
- Add `pdk verdict record` and `pdk verdict list` CLI subcommands with Herdr-verified (`provenance: "verified"`, fail-closed, empty `mode` normalized to `"fleet"`, no flag contradiction or backfilling of `role`/`run_id`/`slot`/`workflow`) and offline/CI (`provenance: "asserted"`) recording modes, optional `--target wi|spec|final` (default `wi`), `--summary`, and `--json`.

## Capabilities

### New Capabilities
- `event-ledger`: Canonical `<repo-key>` normalization, concurrency-safe XDG 1-file-per-event JSON ledger, SHA-1/SHA-256 commit SHA normalization, and provenance-tagged review verdict recording and listing (`pdk verdict record` / `pdk verdict list`).

### Modified Capabilities
- `run-identity`: `pdk role set` clears `terminal_id` when changing `Role` to a different role (preserving `run_id` and other identity fields, causing `pdk context` to fail closed and `pdk list --run` to exclude the pane via filtering), while preserving `terminal_id` when only `Purpose` changes.

## Impact

- Affected code:
  - `internal/paddock/repokey.go`, `repokey_test.go` — canonical `<repo-key>` resolution for normal, linked worktree, and bare git repositories.
  - `internal/paddock/gitsha.go`, `gitsha_test.go` — SHA-1 and SHA-256 commit SHA normalization (`git rev-parse --show-object-format` + `--verify --end-of-options <in>^{commit}`).
  - `internal/paddock/ledger.go`, `ledger_test.go` — XDG ledger root resolution (`DefaultLedgerRoot`), versioned `Event` envelope, atomic 1-file-per-event writer (`WriteEvent`), and Phase 2b read-only loader (`LoadRunEvents`).
  - `internal/paddock/state.go`, `state_test.go` — `SetRole` role-change `TerminalID` anchor clearing and updated unit tests.
  - `internal/paddock/verdict.go`, `verdict_test.go` — `RecordVerdict` (provenance enforcement, flag contradiction/backfill rejection, empty `mode` -> `"fleet"` normalization) and `ListVerdicts`.
  - `internal/cli/verdict.go`, `verdict_test.go`, `internal/cli/cli.go` — `pdk verdict record|list` CLI flags, text/JSON formatting, dispatch wiring, and offline CLI tests.
- Dependencies: None (Stage 1 of Phase 2a; Go standard library only; invokes `git` CLI for repo-key and SHA normalization).
- Negative scope (intentionally unchanged):
  - Derived project memory (`pdk memory add|list`) and non-git `cwd` `<repo-key>` fallback (Stage 2).
  - Join gate evaluation (`pdk gate check`), `EvaluateGate`, and workflow `gate_<name>` frontmatter declarations (Stage 3).
  - Opt-in `git pre-push` hook (`pdk hook`) and typed `ResolvePaneContext` error classification (Stage 4).
  - Starter workflow (`.paddock/workflows/issue-to-pr.md`), documentation/skill sync, and live `HERDR_ENV=1` E2E verification (Stage 5).
  - Ledger retention, garbage collection, compaction, background daemons, or SQLite storage.
