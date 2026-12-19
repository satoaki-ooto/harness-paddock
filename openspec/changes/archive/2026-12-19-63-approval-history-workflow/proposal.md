# Proposal

## Issue

- Issue: #63
- Design doc: `docs/design/2026-12-19-approval-history.md` — Stage 2

## Why

See Issue #63 (`Goal` and `Why now`) and Stage 2 of `docs/design/2026-12-19-approval-history.md`: Stage 1 (#62, merged in PR #65) provides cross-project structured approval recording and retrieval (`pdk approval record` / `pdk approval list`), but the team workflow and agent guidance do not yet explain how an observer should use it during approval prompts. Without a shared procedure, observers risk mistaking resumed work for a known human choice, asking unnecessary follow-up questions, assuming effective permissions, or leaking sensitive raw prompt content into approval CLI arguments, records, or Memory.

## What Changes

- Update the repo-local starter workflow (`.paddock/workflows/issue-to-pr.md`) to add the approval observation procedure for observers: the human answers the blocked prompt directly, the observer never sends approval keys or treats past decisions as authorization, records once after the interaction via `pdk approval record` (stdin JSON, closed enums only), preserves unknown choices/scopes without follow-up questions, keeps raw prompt content out of CLI arguments/records/Memory, optionally links a non-sensitive run Memory note via `--ref <event_id>`, and surfaces recording failures without blind retries or repeating/undoing the human action — while continuing to pass `pdk workflow validate` offline.
- Update `docs/workflow/team-development.md` (English only) to document the full Phase 2b approval observation procedure, update the Non-Negotiable Guardrails, and include both reference walkthroughs (simulated Git prefix prompt with recommendation-vs-choice disagreement and optional Memory `--ref <event_id>`, and simulated out-of-run workspace trust prompt with unknown outcome and no follow-up questions).
- Synchronize `skills/paddock/SKILL.md` (embedded in `pdk skill print`) with the observer approval-recording procedure and non-sensitive Memory cross-referencing rules.
- Update `docs/ROADMAP.md` to record Phase 2b completion (Design Doc `docs/design/2026-12-19-approval-history.md`, Stage 1 Issue #62 / PR #65, Stage 2 Issue #63).
- Add a hermetic offline walkthrough and workflow-validation test suite (`internal/cli/approval_walkthrough_test.go`) that exercises both simulated walkthroughs end-to-end against the existing `pdk approval record|list`, `pdk memory add|list`, and `pdk workflow validate` CLI paths without modifying any production Go code, recording contract, Memory semantics, or gate semantics.

## Capabilities

### New Capabilities

- `approval-history-workflow`: Documented observer procedure in the repo-local team workflow, English workflow docs, and embedded `paddock` skill for recording structured approval observations once per interaction while preserving direct human approval, separating known disagreements from unknown outcomes without follow-up, keeping raw prompt content out of CLI arguments/records/Memory, optionally linking run Memory by event ID, surfacing recording failures without blind retries, and passing `pdk workflow validate` offline.

### Modified Capabilities

<!-- None. Existing starter-workflow, docs-and-skill, approval-history, project-memory, and join-gates specifications remain unchanged. -->

## Impact

- Affected files:
  - `.paddock/workflows/issue-to-pr.md` — add concise observer approval-observation guidance and guardrails (repo-local only; global `~/.config/paddock/workflows/` untouched).
  - `docs/workflow/team-development.md` — add `## Approval Observation Procedure (Phase 2b)` with observer lifecycle, failure handling, sensitive-content rules, optional Memory linkage, both walkthroughs, and guardrail updates.
  - `skills/paddock/SKILL.md` — sync embedded `paddock` skill (`pdk skill print`) with `blocked` approval observation procedure and Phase 2b usage rules.
  - `docs/ROADMAP.md` — move Phase 2b (Approval History) to `## Completed` with Design Doc, Issue #62 (PR #65), and Issue #63 references.
  - `internal/cli/approval_walkthrough_test.go` — offline hermetic tests verifying both simulated walkthroughs, raw-content exclusion, optional Memory `--ref <event_id>`, failure surfacing without append/echo, and `pdk workflow validate issue-to-pr`.
- Dependencies: Depends on #62 (merged in PR #65).
- Negative scope (intentionally unchanged):
  - Global `~/.config/paddock/workflows/` — not modified.
  - Non-English documentation — English docs only.
  - Production Go code (`cmd/`, `internal/paddock/*.go`, `internal/cli/*.go` non-test files) — no changes to the approval recording contract, Memory validation/semantics, or Join Gate semantics.
  - Automated approval mediation, sending keys to panes, harness configuration changes, and retrospective reporting/aggregation tools.
