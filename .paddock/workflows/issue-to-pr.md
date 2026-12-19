+++
name = "issue-to-pr"
description = "Track B end-to-end workflow: Issue -> OpenSpec Change -> parallel WI implementation -> PR, with role-slot bindings for the team-development role topology"
default_mode = "fleet"
slot_planner = "planner"
slot_tech_lead = "tech-lead"
slot_researcher = "researcher"
slot_coder = "coder"
slot_reviewer = "reviewer"
slot_coordinator = "coordinator"
gate_integrate = ["reviewer:pass"]
gate_push = ["reviewer:pass"]
+++

# issue-to-pr — Commander Overview

End-to-end `Issue -> OpenSpec Change -> parallel implementation -> PR` workflow (Track B of `docs/workflow/team-development.md`). Traceability is 1:1: **1 Issue = 1 OpenSpec Change = 1 PR**. The root `worktree-lead` runs Stage B0 in the root checkout — an orchestration location, not a required branch: read Issue #N and its Design Doc, verify an observable `Done when`, select the starting commit, create the Issue branch and a dedicated Issue worktree, verify location / branch / `HEAD`, then hand off to one Issue-specific `commander` (`commander` role) that owns Stages B1–B3 inside that worktree. Spawn slot roles with `pdk spawn --workflow issue-to-pr --slot <slot>`; each agent receives this overview plus only its own `## for: <slot>` section. A spawn without `--run` auto-generates a new `run_id`. The `run_id` for Issue #N is either passed explicitly by the root `worktree-lead` via `--run <run_id>` at B0 handoff — including when spawning the Issue `commander` — or captured from the first spawn for Issue #N; the `commander` then passes `--run <run_id>` on every later spawn for that Issue, keeping the Issue `commander` and all of its roles visible under one `pdk list --run <run_id>`.

## Stages

1. **B0 — root `worktree-lead` (root checkout)**: Read Issue #N and its Design Doc, verify an observable `Done when` exists (stop and return to the human/Issue if missing), explicitly select the starting commit (`<start>`; e.g., `main` or a designated commit/ref), create the Issue branch, create a dedicated Issue worktree for that branch, verify the worktree location / branch / `HEAD`, and hand off to one Issue-specific `commander` in that worktree.
2. **B1 — `commander` + `planner` (Issue worktree)**: Inside the Issue worktree, the `commander` coordinates `planner`, `tech-lead`, `researcher`, and the mandatory `reviewer` gate. `planner` authors `openspec/changes/<N>-<slug>/` (`proposal.md`, `specs/<cap>/spec.md` with WHEN/THEN scenarios, `tasks.md` where every task carries a runnable `検証:` line). `tech-lead` locks `design.md` (`Inherited decisions`, `Decisions`, `Risks / Trade-offs`, `Escalation`) and disjoint WI file boundaries when contracts or parallel splits are needed; `researcher` answers one factual question per `/ask` session. `reviewer` gates `openspec validate --strict`, Done-when ↔ Scenario coverage, Escalations, and WI split safety. On PASS, the `commander` commits the artifacts on the Issue branch, then closes planner and proceeds without extra approval.
3. **B2 — parallel implementation**: After the reviewed spec commit, the `commander` creates per-WI branches from the exact committed spec SHA, each with its own dedicated worktree, and verifies location / branch / `HEAD` before handing off to each `coder`. Each `coder` implements one WI, runs the task's `検証:` plus `mise run ci`, and makes a clean local commit — never editing `tasks.md`. Each WI gets a mandatory read-only `reviewer` PASS before integration; FAIL or accepted nits loop back to the coder and re-review.
4. **B2-Integrate**: The Issue-worktree `commander` or a dedicated integration `coder` (never a per-WI coder) integrates WI commits into the Issue worktree on the Issue branch (ff / cherry-pick / merge), marks `tasks.md` `[x]`, verifies every Done-when item and `mise run ci`, runs `openspec archive <name> -y` as a separate `chore(openspec): archive <name>` commit, and passes the mandatory final `reviewer` gate over `<start>..HEAD` (code + Done-when evidence + archive commit + `openspec/specs/` diff); the integration `coder` also wires cross-WI seams and E2E when needed. Before handoff to B3, verify the integrate join gate `pdk gate check --run <run_id> --sha <sha> --workflow issue-to-pr --gate integrate` exits `0`, where `<sha>` is the exact final reviewed `HEAD` commit SHA after the archive commit and final reviewer PASS — it requires a `verified` `reviewer:pass` verdict bound to that SHA.
5. **B3 — coordinator**: `/pr-create` — verify preconditions (`all_done`, no open Escalation, archive commit present), `git push`, `gh pr create` (`Closes #N`, `Change`, `Verification`, `Archive`), watch CI and AI bot reviews (e.g., Devin Review, Kilo Code Review), triage every thread, and merge only when authorized and fully settled. Bot-fix commits re-enter the reviewer gate, then the `commander` fast-forwards the PR branch (the Issue branch checked out in the Issue worktree) to the exact reviewed SHA before the coordinator pushes. Before `git push`, verify the push join gate `pdk gate check --run <run_id> --sha HEAD --workflow issue-to-pr --gate push` exits `0` (opt-in `pdk hook install pre-push` enforces the same check automatically), and review `pdk memory list --run <run_id>` for deferred nits/decisions to carry into the PR body and downstream Issue follow-ups.

Note: when `pdk spawn` loaded this workflow via `--workflows-dir <dir>` (outside default discovery), subsequent `pdk gate check --workflow issue-to-pr --gate <name>` commands must also pass the same `--workflows-dir <dir>` (or set `PADDOCK_WORKFLOWS_DIR=<dir>`); gate resolution does not inherit the spawn-time workflow directory.

## Guardrails (all slots)

- No `Done when`, no proposal; an Issue too large for one Change goes back to the Design Doc `Stages` to be split — never split it inside the Issue.
- Commit OpenSpec artifacts on the Issue branch before branching WI worktrees so every coder starts from the same locked spec at the exact committed SHA.
- One Issue = one dedicated Issue worktree + one `commander`: the root `worktree-lead` only performs B0 setup/handoff in the root checkout; B1–B3 integration and PR-branch fast-forwards happen inside the Issue worktree.
- No unreviewed commit leaves a worktree: every commit needs a `reviewer` PASS before integration or push.
- Halt on an unresolved `Escalation` (Design Doc `Revisit trigger` hit) and escalate to the human before proceeding.
- Archive inside the PR before the final reviewer PASS, as its own `chore(openspec): archive <name>` commit.
- Never auto-approve `blocked` prompts — surface the visible screen and wait for explicit human approval.
- Observer approval observation (Phase 2b — full procedure in `docs/workflow/team-development.md` "Approval Observation Procedure"):
  - The human answers approval prompts directly; the observer never sends approval keys and never treats past decisions as authorization.
  - Record exactly one observation per interaction after it resolves via `pdk approval record [--repo-context] --json < payload.json`, using closed enumerations only.
  - When only resumed work is visible, leave `choice`, `choice_source`, and unconfirmed `effective_scope` fields `"unknown"`; never ask follow-up questions just to fill gaps, and never assume effective permission from an offered option or a confirmed choice alone.
  - Keep raw commands, arguments, paths, dialog text, and rule strings out of approval CLI arguments, records, and Memory; when a run exists, optionally link a non-sensitive note via `pdk memory add --type decision|nit|handoff --body "..." --ref <event_id>`.
  - Surface recording failures (exit `2` validation / exit `1` write-runtime) visibly without blind retries or repeating/undoing the human action.
- `git push` beyond the workflow flow, `gh pr merge`, `wt remove`, and cleanup run only with explicit human authorization.
- Issue-`commander` handoff precondition: before sending a re-review to `reviewer` or handing off to `coder` or `coordinator`, confirm the upstream agent has settled (`idle`/`done`), read its output via `herdr agent read`, and verified the actual on-disk files / `git diff` / commit SHA match what the downstream prompt claims.

## for: planner

- Track B1 scope only, inside the Issue worktree: turn Issue #N's intent (`Goal`, `Why now`, `Done when`, `Out of scope`) into `openspec/changes/<N>-<slug>/` — `proposal.md`, `specs/<cap>/spec.md` (WHEN/THEN scenarios), and `tasks.md` (every task ends with a runnable `検証:` line).
- Keep Issues intent-only: implementation scope, file lists, and internal design belong in `proposal.md` `Impact` and `design.md`, not in the Issue or OpenSpec artifacts' prose.
- Read-only except writing the approved change directory; task-scoped lifecycle — close when the artifacts pass review.
- Surface ambiguous or conflicting requirements as open questions with concrete options; do not guess.

## for: tech_lead

- Phase-scoped lifecycle: keep alive across Track B1–B3 as needed to avoid cold restarts.
- Read-only: author and lock `design.md` (`Inherited decisions`, `Decisions`, `Risks / Trade-offs`, `Escalation`), lock API/error/file-boundary contracts for parallel WIs, and resolve PR/bot escalations with evidence.
- Delegate single factual questions to `researcher` (`/ask`, 1 question = 1 session) and keep verdicts `CONFIRMED / WRONG / PARTIAL`.
- On a Design Doc `Revisit trigger` hit, record it under `Escalation` and stop — implementation must not proceed until the human reopens the Design Doc `Key decisions`.
- Persist mid-phase micro-decisions with `pdk memory add --type decision --body "..." [--ref <file:line>]` so downstream phases and the PR body can pick them up via `pdk memory list --run <run_id>`.

## for: researcher

- Ephemeral lifecycle: exactly 1 question = 1 session via `/ask`, then close immediately.
- Read-only verification of codebase facts and primary sources; report `CONFIRMED / WRONG / PARTIAL` with evidence (file:line or citation).
- No file edits, no orchestration decisions, no messages back to the Commander — return conclusions concisely.

## for: coder

- Worktree-scoped lifecycle: one WI (or one review fix) per dedicated worktree; keep alive until the WI passes review and is integrated.
- Implement, run the task's `検証:` plus `mise run ci`, and create a clean local `git commit`; report commit SHA, diff summary, and test results when finished.
- During parallel WIs never edit `tasks.md` — checkbox updates happen once during B2 integration in the Issue worktree — and stay inside the assigned WI file boundaries.
- No `git push`, `gh pr`, merge, or worktree removal; the coordinator owns delivery.
- Every fix commit re-enters the mandatory reviewer gate; keep `openspec/specs/` in sync when a fix changes spec'd behavior.
- Optionally record non-obvious implementation handoff notes with `pdk memory add --type handoff --body "..."`.

## for: reviewer

- Gate-scoped lifecycle: close after PASS; strictly read-only — no git/PR mutations.
- Review OpenSpec artifacts before they are committed (`openspec validate --strict`, Done-when ↔ Scenario coverage, Escalations, WI file-boundary safety), each WI diff, fix commits, and the final integrated + archive commits; bind the pre-commit artifact verdict to the Issue-branch HEAD SHA plus the reviewed uncommitted `openspec/changes/<N>-<slug>/` diff, and every other verdict to the commit SHA reviewed.
- Record every verdict in the run ledger with `pdk verdict record --sha <sha> --result pass|fail --target wi|spec|final --summary "..."` (`--sha` accepts `HEAD` or a lowercase hex SHA prefix). Run inside the spawned pane this binds `provenance: "verified"` to the pane's `run_id`/`role`; use `--target spec --sha HEAD` for the pre-commit B1 artifact review and the reviewed commit SHA for WI/final verdicts.
- Persist deferred non-blocking nits with `pdk memory add --type nit --body "..." [--ref <file:line>]` so they survive pane closure and surface via `pdk memory list --run <run_id>`.
- Emit PASS / FAIL with findings; FAIL verdicts and accepted nits loop back to the responsible role and are re-reviewed after fixes.

## for: coordinator

- PR-scoped lifecycle: keep alive from push through merge; delivery via `/pr-create` only — verify preconditions (`all_done`, no open Escalation, archive commit present), `git push`, `gh pr create` (`Closes #N`, `Change`, `Verification`, `Archive`).
- Watch CI and all AI bot reviews (e.g., Devin Review, Kilo Code Review); verify every bot claim against source code, `openspec/specs/`, and the Design Doc before acting — reply with evidence and resolve false positives.
- Triage: simple bug → coder fix in a dedicated worktree branched from the current PR-branch HEAD + `mise run ci` + local commit; after reviewer PASS, the Issue-worktree `commander` fast-forwards the PR branch in the Issue worktree to that exact reviewed SHA (`git merge --ff-only <sha>`) before the coordinator pushes — if fast-forward is impossible, the coder rebases onto the PR-branch HEAD and the new SHA is re-reviewed; tech/spec question → tech-lead decision; spec change → update `openspec/specs/` inside the fix commit.
- Before `git push`, verify `pdk gate check --run <run_id> --sha HEAD --workflow issue-to-pr --gate push` exits `0`; check `pdk memory list --run <run_id>` for deferred nits/decisions to include in the PR body and downstream Issue follow-ups; `pdk hook install pre-push` (opt-in) enforces the push gate automatically.
- Every fix commit gets a mandatory reviewer re-review PASS before the next push.
- Never merge until ALL CI checks AND all AI bot reviews have settled and 0 unresolved review threads remain; merge only with explicit human authorization.
