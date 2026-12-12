# Tasks

## 1. Starter Workflow Definition (`.paddock/workflows/issue-to-pr.md`)

- [ ] 1.1 Create `.paddock/workflows/issue-to-pr.md` distilled from `docs/workflow/team-development.md` with `+++` flat frontmatter (`name = "issue-to-pr"`, `description`, `default_mode = "fleet"`, slot bindings for `planner`, `tech-lead`, `researcher`, `coder`, `reviewer`, `coordinator`) and concise Commander + `## for: <slot>` sections. 検証: `go run ./cmd/pdk workflow validate issue-to-pr`
- [ ] 1.2 Update `docs/workflow/team-development.md` to reference `.paddock/workflows/issue-to-pr.md` and document the Track B3 coordinator merge guardrail (all CI checks AND all AI bot reviews such as Devin Review / Kilo Code Review must settle with 0 unresolved threads before merging). 検証: `grep -n "issue-to-pr.md" docs/workflow/team-development.md`

## 2. Documentation & Embedded Skill Synchronization

- [ ] 2.1 Update `README.md`, `AGENTS.md`, `docs/ROADMAP.md` (move Phase 1 to Completed with Issue #22–#26 and PR references), and `skills/paddock/SKILL.md` (`pdk skill print`) to accurately document `pdk workflow`, `pdk context`, `pdk spawn --workflow/--slot/--run/--wi/--ref/--parent-run/--mode`, and `pdk list --run/--workflow`. 検証: `for f in README.md AGENTS.md docs/ROADMAP.md skills/paddock/SKILL.md; do echo "=== $f ==="; grep -E "pdk workflow|pdk context|--workflow|--slot|--run|--wi|--ref|--parent-run|--mode" "$f" | head -20; done && go run ./cmd/pdk skill print | grep -E "pdk workflow|pdk context|--workflow|--slot|--run|--wi|--ref|--parent-run|--mode" | head -20`
- [ ] 2.2 Run full offline test suite and build. 検証: `mise run ci`

## 3. Live `HERDR_ENV=1` E2E Verification

- [ ] 3.1 Under live `HERDR_ENV=1`, run built `bin/pdk` to spawn a native agent with `--workflow issue-to-pr` and `--slot` (plus `--task`), verify via `herdr agent read` that the delivered prompt appears in `Role -> Workflow (shared + ## for: <slot>) -> Task` order, confirm `terminal_id` is unchanged before and after `herdr agent start`, confirm `state.json` records full workflow/identity + `terminal_id`, execute `bin/pdk context --json` inside the child pane and confirm matching `run_id`/`attempt_id`/`workflow`/`slot`, confirm `bin/pdk list --run` and `bin/pdk list --workflow` filtering, and cleanly close via `bin/pdk close`. 検証: live `HERDR_ENV=1` command outputs recorded in PR Verification table.

## Workflow follow-up

- Close Phase 1 Milestone once PR for #26 merges.
