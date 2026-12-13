# Proposal

## Issue

- Issue: #40
- Design doc: `docs/design/2026-12-13-shared-ledger-and-join-gates.md` — Stage 5
- Workflow follow-up: Issue #40 comment (Track B1 of #36 — Commander handoff precondition)

## Why

Phase 2a core CLI stages (#36 ledger & `pdk verdict`, #37 `pdk memory`, #38 `pdk gate check` & `gate_<name>`, #39 `pdk hook`) are merged to `main`, but the starter workflow, repository documentation, and embedded `paddock` skill still reflect only Phase 1. Completing Stage 5 updates `.paddock/workflows/issue-to-pr.md` with join gates and ledger guidance, adds the Commander handoff precondition from the #36 follow-up, synchronizes all operator docs and the embedded skill, and verifies the full ledger + memory + gate + `pre-push` hook lifecycle end-to-end under live `HERDR_ENV=1` before closing the Phase 2a milestone.

## What Changes

- Update `.paddock/workflows/issue-to-pr.md` frontmatter to declare `gate_integrate = ["reviewer:pass"]` and `gate_push = ["reviewer:pass"]`, and update the shared overview and relevant `## for: <slot>` sections (`reviewer`, `tech_lead`, `coder`, `coordinator`) with `pdk verdict`, `pdk memory`, `pdk gate check`, and opt-in `pdk hook` usage plus the Commander handoff precondition (verify upstream agent settled + `herdr agent read` + on-disk files/`git diff`/commit SHA before downstream dispatch).
- Update `docs/workflow/team-development.md` to document Phase 2a ledger/memory/gate/hook integration across Track B (Stages B1–B3, Guardrails, and PR Triage) and add the explicit Commander handoff precondition before re-review or downstream `coder`/`coordinator` dispatch.
- Synchronize `README.md`, `AGENTS.md`, `docs/ROADMAP.md` (moving Phase 2a to Completed with Issues #36–#40 and PR #35/#41/#43/#46/#50 references), and the embedded skill `skills/paddock/SKILL.md` (`pdk skill print`) with `pdk verdict`, `pdk memory`, `pdk gate check`, `pdk hook`, role-change `terminal_id` anchor clearing (`SetRole`), and workflow `gate_<name>` frontmatter declarations.
- Execute and record live `HERDR_ENV=1` E2E verification covering `pdk spawn --workflow issue-to-pr --slot reviewer`, `terminal_id`-anchored `provenance: "verified"` `pdk verdict record`, `pdk memory add` / `list`, identical `<repo-key>` resolution across linked worktrees, `pdk gate check`, `pdk hook` `pre-push` blocking before verdict and passing after verdict against a temporary local bare remote, and clean shutdown via `pdk close`.

## Capabilities

### New Capabilities

- `starter-workflow`: Repository starter workflow (`.paddock/workflows/issue-to-pr.md`) gate declarations (`gate_integrate`, `gate_push`), per-slot ledger/memory/gate guidance, Commander handoff preconditions (mirrored in `docs/workflow/team-development.md`), and live `HERDR_ENV=1` E2E verification of the Phase 2a lifecycle.
- `docs-and-skill`: Synchronization of repository documentation (`docs/workflow/team-development.md`, `README.md`, `AGENTS.md`, `docs/ROADMAP.md`) and the embedded `paddock` skill (`skills/paddock/SKILL.md` / `pdk skill print`) with all Phase 2a CLI commands, `SetRole` anchor-clearing semantics, and workflow `gate_<name>` declarations.

### Modified Capabilities

<!-- None: no spec-level Go CLI behavior or ledger schema changes unless a defect is uncovered during live verification. -->

## Impact

- Affected files:
  - `.paddock/workflows/issue-to-pr.md` (add `gate_integrate` / `gate_push`, slot ledger/gate/memory guidance, Commander handoff precondition)
  - `docs/workflow/team-development.md` (Phase 2a ledger/gate/memory/hook workflow integration + Commander handoff precondition)
  - `README.md` (Phase 2a CLI reference, ledger/gate/hook/memory usage, `SetRole` anchor clearing, `gate_<name>` syntax)
  - `AGENTS.md` (layout + guidelines + CLI surface for `pdk verdict`, `pdk memory`, `pdk gate check`, `pdk hook`, `SetRole`, `gate_<name>`)
  - `docs/ROADMAP.md` (move Phase 2a from Active Design to Completed with Design Doc/Issue/PR references)
  - `skills/paddock/SKILL.md` (embedded into `pdk skill print` via `skills/embed.go`)
- Dependencies: Depends on #36 (PR #41), #37 (PR #43), #38 (PR #46), and #39 (PR #50) — all merged to `main`.
- Negative scope (intentionally unchanged):
  - `cmd/pdk/`, `cmd/pdkctl/`, `internal/cli/`, `internal/paddock/` — no new Go CLI features or ledger schema changes (unless live verification uncovers a defect, which would be handled explicitly).
  - Phase 2b features (Capability Contract, `pdk guard`, CLI `PreToolUse` hook adapters, OS sandbox integration) and Phase 3 features (`pdk report`, `pdk inbox`, Swarm mechanics).
