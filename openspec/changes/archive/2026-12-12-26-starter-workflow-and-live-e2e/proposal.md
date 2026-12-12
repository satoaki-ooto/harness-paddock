# Proposal

## Issue

- Issue: #26
- Design doc: `docs/design/2026-12-12-workflow-definitions-and-run-identity.md` — Stage 5

## What Changes

- Add starter workflow definition `.paddock/workflows/issue-to-pr.md` distilled from `docs/workflow/team-development.md` (with `+++` flat frontmatter binding `planner`, `tech-lead`, `researcher`, `coder`, `reviewer`, `coordinator` slots and `## for: <slot>` sections), keeping `docs/workflow/team-development.md` as the human-oriented overview referencing it.
- Update `docs/workflow/team-development.md` to reference `.paddock/workflows/issue-to-pr.md` and record the Track B3 coordinator merge guardrail (all CI checks AND all AI bot reviews such as Devin Review / Kilo Code Review must settle with 0 unresolved threads before merging).
- Synchronize `README.md`, `AGENTS.md`, `docs/ROADMAP.md` (marking Phase 1 Completed with Issue #22–#26 and PR #20/#21/#27/#28/#31/#32 references), and the embedded skill `skills/paddock/SKILL.md` (`pdk skill print`) with all Phase 1 commands (`pdk workflow`, `pdk context`, `pdk spawn --workflow/--slot/--run/--wi/--ref/--parent-run/--mode`, `pdk list --run/--workflow`).
- Execute and record live `HERDR_ENV=1` E2E verification covering `pdk spawn --workflow --slot`, `Role -> Workflow (shared + slot) -> Task` composed prompt delivery order, `terminal_id` stability across `herdr agent start`, `state.json` persistence, `pdk context --json` inside the spawned child pane, `pdk list --run` / `--workflow` filtering, and `pdk close`.

## Capabilities

### New Capabilities
<!-- None: docs, starter workflow authoring, skill sync, and live verification only (skip_specs: true). -->

### Modified Capabilities
<!-- None: no spec-level Go CLI behavior changes unless a defect is uncovered during live verification. -->

## Impact

- Affected files:
  - `.paddock/workflows/issue-to-pr.md` (new starter workflow definition)
  - `docs/workflow/team-development.md` (link to starter workflow + coordinator merge-gate guardrail)
  - `README.md`, `AGENTS.md`, `docs/ROADMAP.md`
  - `skills/paddock/SKILL.md` (embedded into `pdk skill print`)
- Dependencies: Depends on #22 (PR #28), #23 (PR #27), #24 (PR #32), and #25 (PR #31) — all merged to `main`.
- Negative scope (intentionally unchanged):
  - No Go CLI features or `state.json` schema changes (unless live verification uncovers a bug, which would be addressed explicitly).
  - Phase 2/3 features (shared ledger, `pdk guard`, `pdk report`, `pdk inbox`, Swarm mechanics).
