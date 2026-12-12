# Design

## Inherited decisions

- `docs/design/2026-12-12-workflow-definitions-and-run-identity.md` — Key Design Decisions:
  - Workflow definition format (`+++` flat frontmatter + `## for: <slot>` sections)
  - Role-to-Workflow decoupling (roles stay workflow-agnostic)
  - Child identity resolution (`$HERDR_PANE_ID` + `state.json` + `terminal_id` anchor)
  - Stage 5 scope (`.paddock/workflows/issue-to-pr.md`, docs/skill sync, live `HERDR_ENV=1` E2E verification)

## Decisions

1. **Starter workflow slot bindings**: `.paddock/workflows/issue-to-pr.md` binds `slot_planner = "planner"`, `slot_tech_lead = "tech-lead"`, `slot_researcher = "researcher"`, `slot_coder = "coder"`, `slot_reviewer = "reviewer"`, `slot_coordinator = "coordinator"` with `default_mode = "fleet"`. Shared body holds the concise Commander Track B overview; `## for: <slot>` sections hold the focused per-role guardrails distilled from `docs/workflow/team-development.md`.
2. **Embedded skill sync**: Updating `skills/paddock/SKILL.md` automatically updates `pdk skill print` via `//go:embed` (`skills/embed.go`). Verify via `go run ./cmd/pdk skill print` and `mise run ci`.
3. **Live `HERDR_ENV=1` E2E verification executed by Commander after coder lands docs/starter**: Because `coder` runs in an isolated worktree and live E2E spawns a temporary child agent pane, execute the live E2E verification script against the built `bin/pdk` binary under `HERDR_ENV=1`, verifying `terminal_id` stability before/after `herdr agent start`, `pdk context --json` inside the child pane, `pdk list --run` / `--workflow`, and clean `pdk close`, and record the verbatim verification output in the PR `Verification` table.

## Risks / Trade-offs

- **`terminal_id` stability across `herdr agent start`**: If live E2E reveals that `herdr agent start` changes a pane's `terminal_id`, STOP and record it in `## Escalation` per the Design Doc Revisit Trigger.
- **Role dependency for `pdk workflow validate` on `.paddock/workflows/issue-to-pr.md`**: The starter workflow references standard global roles (`planner`, `coder`, `reviewer`, etc.); document this assumption in `README.md` and verify `pdk workflow validate` exits `0` in an environment where those roles are installed (and with a custom `--roles-dir` fixture if needed).

## Escalation

<!-- Empty. Record here and stop if live E2E hits the Design Doc Revisit Trigger (e.g., terminal_id changes across herdr agent start). -->
