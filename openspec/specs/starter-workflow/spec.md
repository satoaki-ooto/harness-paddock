# starter-workflow Specification

## Purpose

Defines the repository starter workflow (`.paddock/workflows/issue-to-pr.md`) gate declarations, per-slot Phase 2a ledger/memory/gate usage guidance, Commander handoff preconditions, and live `HERDR_ENV=1` end-to-end verification expectations.

## Requirements

### Requirement: Starter workflow gate declarations
`.paddock/workflows/issue-to-pr.md` SHALL declare `gate_integrate = ["reviewer:pass"]` and `gate_push = ["reviewer:pass"]` in its `+++` flat frontmatter and SHALL pass offline validation via `pdk workflow validate`.

#### Scenario: Starter workflow declares integrate and push gates and validates cleanly
- **WHEN** a user runs `pdk workflow validate issue-to-pr` (with standard team roles available) and `pdk workflow get issue-to-pr --json`
- **THEN** `pdk workflow validate` exits `0`
- **AND** `pdk workflow get issue-to-pr --json` reports `gates.integrate = ["reviewer:pass"]` and `gates.push = ["reviewer:pass"]`

### Requirement: Starter workflow slot guidance for ledger, memory, and join gates
`.paddock/workflows/issue-to-pr.md` SHALL document `pdk verdict`, `pdk memory`, `pdk gate check`, and opt-in `pdk hook` usage in the shared overview and relevant `## for: <slot>` sections (`reviewer`, `tech_lead`, `coder`, `coordinator`).

#### Scenario: Reviewer and tech-lead slots record verdicts and derived memory
- **WHEN** an operator inspects `.paddock/workflows/issue-to-pr.md` via `pdk workflow get issue-to-pr --slot reviewer` and `--slot tech_lead`
- **THEN** the `reviewer` section instructs recording commit-bound verdicts via `pdk verdict record --sha <sha> --result pass|fail --target wi|spec|final` and optional deferred nits via `pdk memory add --type nit`
- **AND** the `tech_lead` section instructs persisting mid-phase micro-decisions via `pdk memory add --type decision`

#### Scenario: Coordinator and integration guidance verify join gates before integration and push
- **WHEN** an operator inspects the shared Commander overview and `## for: coordinator` section of `.paddock/workflows/issue-to-pr.md`
- **THEN** integration guidance instructs checking `pdk gate check --run <run_id> --sha <sha> --workflow issue-to-pr --gate integrate`
- **AND** the `coordinator` section instructs verifying `pdk gate check --run <run_id> --sha HEAD --workflow issue-to-pr --gate push` (and documents opt-in `pdk hook install pre-push`) before `git push`

### Requirement: Commander handoff precondition before downstream dispatch
`.paddock/workflows/issue-to-pr.md` (shared Commander overview / Guardrails) and `docs/workflow/team-development.md` SHALL require the Commander to verify upstream settlement, output, and on-disk state before sending a re-review to `reviewer` or handing off to `coder` or `coordinator`.

#### Scenario: Commander verifies upstream output and on-disk diff before dispatch
- **WHEN** the Commander prepares to send a re-review to `reviewer` or dispatch work to `coder` or `coordinator`
- **THEN** the workflow requires confirming that the upstream agent has settled (`idle` or `done`) and its output was read via `herdr agent read`
- **AND** the workflow requires confirming that the actual on-disk files, `git diff`, and commit SHA match what is claimed in the downstream prompt

### Requirement: Live HERDR_ENV=1 Phase 2a E2E verification
Under live `HERDR_ENV=1`, the Phase 2a ledger, derived memory, join gate, and `pre-push` hook lifecycle SHALL be verified end-to-end against temporary isolated state/ledger directories and a local bare git remote, leaving no leftover panes, hooks, or temporary directories.

#### Scenario: Verified verdict recording, cross-worktree repo-key, and memory isolation
- **WHEN** a `reviewer` pane is spawned via `pdk spawn --workflow issue-to-pr --slot reviewer` under live `HERDR_ENV=1` using isolated temporary `PADDOCK_STATE_FILE` and `PADDOCK_LEDGER_DIR`
- **THEN** `pdk verdict record --sha HEAD --result pass` inside the spawned pane records `provenance: "verified"` anchored by live `terminal_id`
- **AND** `pdk memory add` and `pdk memory list` record and retrieve derived memory without appearing in `pdk verdict list`
- **AND** running `pdk verdict list` / `pdk gate check` from a linked worktree resolves the identical `<repo-key>` and sees the recorded verdict

#### Scenario: Pre-push hook enforcement and clean pane shutdown
- **WHEN** `pdk hook install pre-push` is installed in an isolated temporary clone/worktree pointing to a local bare remote under live `HERDR_ENV=1`
- **THEN** `git push` with an active `run_id` is blocked before a verified `reviewer:pass` verdict exists for the tip SHA and succeeds once the verified verdict is recorded
- **AND** `pdk close` cleanly shuts down the spawned `reviewer` pane and all temporary state, ledger, bare remote, and hook artifacts are removed
