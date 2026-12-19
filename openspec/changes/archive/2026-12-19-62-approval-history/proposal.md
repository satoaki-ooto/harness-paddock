# Proposal

## Issue

- Issue: #62
- Design doc: `docs/design/2026-12-19-approval-history.md` — Stage 1

## Why

See Issue #62 (`Goal` and `Why now`) and Stage 1 of `docs/design/2026-12-19-approval-history.md`: an observer's recommendation, a human's actual choice, and the effective permission granted by a harness can diverge, and a resumed pane alone cannot establish what occurred. Phase 2b needs comparable structured observations persisted across repositories before teams can improve recommendations, tune harness settings, or adopt the workflow in Stage 2.

## What Changes

- Add a dedicated, append-only approval observation stream under `<ledger-root>/approvals/events/<unixnano>-<16hex>.json` using the existing local ledger root precedence (`--ledger-dir` > `PADDOCK_LEDGER_DIR` > `$XDG_STATE_HOME/paddock/ledger` > `~/.local/state/paddock/ledger`) and atomic 1-file-per-event publication with owner-only Unix permissions (`0700` for newly created directories, `0600` for newly created files).
- Define a separate `ApprovalEvent` record (`schema_version: 1`, `kind: "approval"`) with closed code-defined enumerations for `harness`, `request_kind`, `operation`, `offered` options (preserving 3-state `null` / `[]` / canonically ordered nonempty array with per-option `match`, duplicate rejection, and choice-in-offered validation), `recommendation` (distinguishing `none` from `unknown`), `choice`, `choice_source`, and `effective_scope` (`duration`, `match`, `target`).
- Add opt-in opaque repository correlation (`ApprovalRepoCorrelationKey`, format `rc1-<32hex>` derived via `HMAC-SHA256` with a per-ledger-root `0600` secret over the symlink-resolved canonical `git-common-dir`) so linked worktrees share a stable key without exposing repository names, paths, or the Phase 2a name-bearing `<repo-key>`.
- Keep subject context (`subject.run_id`, `subject.role`) strictly explicit from the payload: never auto-populate observer pane identity (`HERDR_ENV`, `$HERDR_PANE_ID`, `PADDOCK_RUN_ID`, `state.json`) and never store `pane_id`.
- Enforce non-echoing validation and CLI argument parsing: reject unsupported fields, raw command input, invalid enum values (such as token-like operations), unknown flags, unknown subcommands, and unexpected positional arguments with exit code `2` without writing any file or echoing rejected input.
- Add `pdk approval record [--repo-context] [--ledger-dir DIR] [--json]` (reading a single JSON payload from stdin) and `pdk approval list [--ledger-dir DIR] [--json]` returning deterministic `(ts UTC ascending, event_id ascending)` output (`[]` for an empty history under `--json`), failing visibly (exit `1`) on malformed approval records while leaving Phase 2a run-ledger `memory`, `verdict`, and `gate` operations completely isolated and unaffected.
- Document the `pdk approval record|list` CLI surface in `README.md` and `AGENTS.md`.

## Capabilities

### New Capabilities
- `approval-history`: Cross-repository, run-optional structured approval observation recording and listing (`pdk approval record` / `pdk approval list`) persisted in a dedicated `<ledger-root>/approvals/events/` stream with closed-enum non-echoing validation, 3-state `offered` preservation, opt-in opaque repository correlation, and strict isolation from Phase 2a run ledgers.

### Modified Capabilities
<!-- None. Phase 2a run-ledger paths, Event schema, memory, verdict, and gate capabilities remain unchanged. -->

## Impact

- Affected code and docs:
  - `internal/paddock/approval.go`, `internal/paddock/approval_test.go`, `internal/paddock/approval_unix_test.go` — `ApprovalSchemaVersion`, schema types, closed enumerations, strict non-echoing `ParseApprovalPayload`, `ApprovalEventsDir`, `WriteApproval`, `LoadApprovals`, deterministic sorting, Unix `0700`/`0600` permission verification, and run-ledger isolation tests.
  - `internal/paddock/repokey.go`, `internal/paddock/approval_repo.go`, `internal/paddock/approval_repo_test.go` — extract unexported `resolveCanonicalGitCommonDir` helper and add `ApprovalRepoCorrelationKey(ctx, ledgerRoot, dir)` using a per-ledger-root `0600` HMAC secret (`<ledger-root>/approvals/repo-correlation.key`).
  - `internal/cli/approval.go`, `internal/cli/approval_test.go`, `internal/cli/cli.go`, `internal/cli/cli_test.go` — `pdk approval record|list` CLI subcommands, non-echoing argument/flag/payload error handling, text/JSON output, dispatch wiring, and end-to-end offline tests.
  - `README.md`, `AGENTS.md` — CLI command reference and repository layout entries for `pdk approval record|list`.
- Dependencies: Go standard library only; no external dependencies. Invokes `git` only when opt-in repository correlation (`--repo-context`) is explicitly requested.
- Negative scope (intentionally unchanged):
  - Stage 2 workflow adoption, `skills/paddock/SKILL.md`, `docs/workflow/team-development.md`, and `.paddock/workflows/issue-to-pr.md` (Issue #63 / Stage 2).
  - Free-text capture, shell command parsing, credential masking, automatic approval, sending keys to panes, permission enforcement, harness settings modification, or built-in analytics (`eval`, `max_scope`, aggregation).
  - Phase 2a `Event` schema, `ledger.go`, `verdict.go`, `memory.go`, `gate.go`, `gate_check.go`, `context.go`, and `state.go`.
