# Autonomous Orchestration Workflow & Role Architecture

Standard end-to-end multi-agent role topology and workflow for `harness-paddock` (`pdk` / `pdkctl`), covering the full **`Design Doc -> Issue -> OpenSpec Change -> Impl & PR`** lifecycle. Refined from `v0.2.0` (PR #5–#7) and `v0.3.0` (Design Doc PR #9, Issues #10–#12, Phase 1 PR #13) dogfooding, and integrated with OpenSpec (`schema: issue-driven`).

See [docs/ROADMAP.md](../ROADMAP.md) for upcoming tooling improvements (`paddock-check`, placement primitives, naming conventions, enforced review gates, declarative launch layouts, `pdk workflow`, and project-scoped memory).

The machine-readable per-slot orchestration rules for Track B are distilled in [`.paddock/workflows/issue-to-pr.md`](../../.paddock/workflows/issue-to-pr.md) (spawn via `pdk spawn --workflow issue-to-pr --slot <slot>`); this document remains the human-oriented overview and source of truth.

## End-to-End Lifecycle (`Design Doc -> Issue -> OpenSpec Change -> Impl & PR`)

A single thread of **verifiable completion** flows downward across all artifacts:
`Design Doc (Stage verification)` -> `Issue (Done when)` -> `OpenSpec (WHEN/THEN Scenarios & tasks.md verification)` -> `PR (Verification table + Archive + Closes #N)`.

```mermaid
flowchart LR
    DD["Track A1: Design Doc<br/>planner (/design-doc-coach) + reviewer + coordinator PR"]
    IS["Track A2: Issue (Intent-only)<br/>fresh planner (/issue-create) + optional researcher -> gh issue + Milestone"]
    OS["Track B1: OpenSpec Change (1:1)<br/>commander (Issue worktree) + planner + tech-lead + reviewer PASS -> commit on Issue branch"]
    IM["Track B2: Parallel Impl & Archive<br/>per-WI worktree coders + per-WI reviewer -> integrate in Issue worktree + tasks.md + openspec archive + final reviewer"]
    PR["Track B3: Verify & PR<br/>coordinator (/pr-create: Closes #N, Verification, Archive) -> CI/bots -> merge"]

    DD -- "Merged Design Doc<br/>(1 Stage = 1 Issue, fresh context)" --> IS
    IS -- "Issue with Done when<br/>(1 Issue = 1 Change = 1 Issue worktree)" --> OS
    OS -- "Committed openspec/changes/<N>-<slug>/<br/>(auto-proceed on PASS)" --> IM
    IM -- "Final reviewer PASS<br/>(incl. archive commit)" --> PR
```

- **Context boundary**: Issue creation starts with a fresh `planner` reading only the merged Design Doc and codebase (not the Design Doc wall-climbing transcript), preventing conversation history from leaking into Issues.
- **Intent-only Issues, Contract-locked OpenSpec Changes**: Issues hold only intent (`Goal`, `Why now`, `Done when`, `Out of scope`, optional `Reproduction` and `References`). Implementation impact, API/error/file-boundary contracts, and parallel task decomposition live in the 1:1 OpenSpec Change (`openspec/changes/<N>-<slug>/`).
- **Root checkout vs Issue worktree**: The root `worktree-lead` treats the root checkout as an orchestration location (not a required branch name). Stage B0 runs there — read Issue #N + Design Doc, verify `Done when`, select the starting commit, create the Issue branch and a dedicated Issue worktree, verify location / branch / `HEAD` — then hands Stages B1–B3 to one Issue-specific `commander` inside that worktree. Post-merge cleanup returns to the root `worktree-lead`.
- **Commit-before-branch**: OpenSpec artifacts (`proposal.md`, `specs/`, optional `design.md`, `tasks.md`) are reviewed and committed on the Issue branch before splitting per-WI worktrees, so every parallel `coder` starts from the same locked spec.

## Role Topology

```mermaid
flowchart TD
    Human["Human"] <--> Lead["worktree-lead (root checkout: cross-Issue orchestration, human interface)"]
    Lead -- "Track A orchestration" --> Planner["planner (/design-doc-coach, /issue-create, OpenSpec change drafting)"]
    Lead -- "B0: start commit -> Issue branch -> Issue worktree -> verify -> handoff" --> Cmdr["commander (Issue worktree: owns Stages B1-B3 for Issue #N)"]
    Cmdr -- "B1" --> Planner

    Cmdr --> TechLead["tech-lead (read-only: design.md contracts, trade-offs, Escalations, PR triage)"]
    TechLead --> Researcher["researcher (read-only: 1 question = 1 session /ask)"]

    Cmdr --> CoderA["coder A (WI worktree: implement + verify + local commit)"]
    Cmdr --> CoderB["coder B (WI worktree: parallel WI, implement + verify + local commit)"]

    Planner --> Reviewer["reviewer (read-only: PASS / FAIL)"]
    CoderA --> Reviewer
    CoderB --> Reviewer

    Reviewer -- "Final PASS (incl. archive)" --> Coord["coordinator (claude-sonnet-5-5: /pr-create, push, bot watch, resolve, merge)"]
    Coord -- "simple bug" --> CoderA
    Coord -- "tech / spec question" --> TechLead
    Coord -- "scope / merge approval" --> Lead
    Cmdr -- "Escalation / run completion" --> Lead
```

## Roles, Responsibilities & Lifecycle Policy

| Role | Workspace | Model Tier | Lifecycle | Permissions & Responsibilities |
| :--- | :--- | :--- | :--- | :--- |
| **`worktree-lead`** | Root checkout (orchestration location — not tied to a branch name) | Standard–High | Session-long (cross-Issue) | Human interface, cross-Issue coordination, Track A orchestration, Stage B0 setup & handoff (read Issue, verify observable `Done when`, select starting commit, create Issue branch → dedicated Issue worktree → verify location/branch/`HEAD`, hand off to `commander`), Escalation routing, and post-merge cleanup (`wt remove` when authorized, cross-Issue follow-ups, `git pull --ff-only`) |
| **`commander`** | Dedicated Issue worktree | Standard (`agy` / `gemini-4-neon-medium`) | Issue-scoped (one Issue = one Commander, owns Stages B1–B3) | Orchestrate a single Issue end-to-end inside its worktree: work planning, create/verify WI branches & worktrees from the exact committed spec SHA, delegate roles under one `run_id`, gate reviews, integrate WI commits in the Issue worktree, and coordinate PR delivery (incl. fast-forwarding the PR branch after bot-fix re-review PASS). Delegates implementation to `coder`; no source edits |
| **`planner`** | Dedicated tab (root checkout for Track A; Issue worktree for Track B1) | Standard | Task-scoped (close when doc/artifacts done) | Design Doc wall-climbing (`/design-doc-coach`), fresh-session Issue drafting (`/issue-create`), and Track B1 OpenSpec Change authoring (`proposal.md`, `specs/<cap>/spec.md`, `tasks.md`). Read-only except writing approved Design Docs or `openspec/changes/<N>-<slug>/` |
| **`researcher`** | Dedicated tab | Medium (`swe-2-1-high`) | Ephemeral (**1 question = 1 session**, close immediately) | Single-question, fact-based codebase & primary-source verification using `/ask` (read-only; emits `CONFIRMED / WRONG / PARTIAL`) |
| **`tech-lead`** | Dedicated tab | High (`claude-opus-5-5`) | **Phase-scoped (keep alive until phase finishes)** | Author/lock `design.md` (`Inherited decisions`, `Decisions`, `Risks / Trade-offs`, `Escalation`), lock API/error/file-boundary contracts for parallel WIs in Track B1, and resolve PR/bot escalations (read-only; keep alive across Track B1–B3 as needed to avoid cold restarts) |
| **`coder`** | Dedicated worktree (WI / fix; parallelizable) | Coding-focused (`swe-2-flash-max`) | Worktree-scoped (keep until WI PASS / integrated) | Implement, run task `検証:` + `mise run ci`, and create clean local `git commit` for a single WI or fix. During integration in the Issue worktree, updates `tasks.md` checkboxes and creates the separate `chore(openspec): archive <name>` commit (no `git push`, `merge`, or worktree removal) |
| **`reviewer`** | Dedicated tab (target worktree) | High (`claude-opus-5-5`) | Gate-scoped (close after PASS) | Independent review of Design Docs, OpenSpec Change artifacts (`openspec validate --strict`, `Done when` <-> Scenario coverage, Escalations, WI file boundaries), per-WI diffs, and final integrated + archive commits; emits PASS/FAIL verdicts (strictly read-only; no git/PR mutations) |
| **`coordinator`** | Dedicated tab (target worktree; Issue worktree in Track B) | Mid-tier (`claude-sonnet-5-5`) | **PR-scoped (keep alive from push through merge)** | Post-review delivery via `/pr-create`: verify preconditions (`all_done`, no open Escalation, archive present), push branch, create PR (`Closes #N`, `Change`, `Verification`, `Archive`), watch CI & AI bot reviews, triage with evidence, reply/resolve threads, and execute authorized PR merge (no source or spec edits) |

---

## Track A: `Design Doc -> Issue` Workflow

```mermaid
flowchart TD
    A0["Stage A1: planner (dedicated tab, /design-doc-coach) — Investigate codebase + 2-step wall-climbing with Human via worktree-lead"] --> A1["Write docs/design/YYYY-MM-DD-slug.md (Key decisions + Revisit trigger, Stages with verification) + update docs/ROADMAP.md"]
    A1 --> A2["MANDATORY GATE: reviewer (dedicated tab, read-only) — Verify claims vs codebase + Mermaid syntax + Stage verifiability"]
    A2 -- "FAIL" --> A1Fix["Fix Design Doc findings"] --> A2
    A2 -- "PASS" --> A3["coordinator (dedicated tab) — Feature branch, commit, push, PR, watch CI & bots, triage"]
    A3 -- "Bot / render findings" --> A3Fix["coder fix + reviewer PASS + coordinator push & resolve"] --> A3
    A3 -- "All green & merge authorized" --> A4["coordinator: merge PR -> worktree-lead: git pull --ff-only & close agents"]
    A4 --> A5["Stage A2 (Fresh Context): new planner (dedicated tab, /issue-create) — Draft 1 Intent-only Issue per Stage (Goal, Why now, Done when, Out of scope)"]
    A5 --> A6{"Need factual / repro check?"}
    A6 -- "Yes" --> A7["Optional parallel researcher sessions (1 question = 1 session /ask) — Verify repro / primary facts"] --> A8
    A6 -- "No" --> A8["Gate check: Every Issue has observable Done when & fits 1 OpenSpec Change?"]
    A8 -- "No (too large)" --> A8Back["Return to Design Doc Stages and split Stage"]
    A8 -- "Yes" --> A9["Human approves Issue drafts -> gh issue create (Phase 1..N) + create/attach Milestone -> close planner"]
```

### Track A Key Rules
- **Design Doc review before merge**: Treat Design Docs like code — run `reviewer` (verifying code references, Mermaid parsing, `Revisit trigger` on `Key decisions`, and verification criteria on every `Stage`) and `coordinator` (PR + CI/bot watch) before merging to `main`.
- **Fresh context for Issue drafting**: Close the Design Doc `planner` and spawn a new `planner` with `/issue-create` so Issues stand alone from the Design Doc + codebase without relying on prior chat history.
- **Intent-only Issues**: Keep `Implementation scope`, file lists, and internal design out of Issues — those belong in Track B1 (`proposal.md` `Impact` and `design.md`). Bug Issues may skip Stage A1 and include a verified `Reproduction` section directly.
- **1 Stage = 1 Issue = 1 Change**: If an Issue cannot fit cleanly into one OpenSpec Change, do not split it inside the Issue — return to the Design Doc `Stages` section and split the Stage.

---

## Track B: `Issue -> OpenSpec Change -> Impl & PR` Workflow

```mermaid
flowchart TD
    Start["Stage B0: worktree-lead (root checkout) — Read Issue #N + Design Doc"] --> HasDW{"Issue has observable<br/>Done when?"}
    HasDW -- "No" --> StopDW["STOP: Do not write proposal; return to Issue/Human to define Done when"]
    HasDW -- "Yes" --> B0Setup["worktree-lead — Select starting commit (<start>), create Issue branch, create dedicated Issue worktree, verify location / branch / HEAD"]
    B0Setup -- "handoff" --> B1Plan["Stage B1: commander (Issue worktree) coordinates planner — Create openspec/changes/<N>-<slug>/: proposal.md, specs/<cap>/spec.md (WHEN/THEN), tasks.md (with 検証:)"]

    B1Plan --> NeedDesign{"Design choices, contracts,<br/>or parallel WI split needed?"}
    NeedDesign -- "Yes" --> B1TL["tech-lead (keep alive) + 1-question researcher (/ask) — Lock design.md (Inherited decisions, Decisions, Escalation) & disjoint WI file boundaries"]
    NeedDesign -- "No" --> B1Esc
    B1TL --> B1Esc{"design.md has<br/>Escalation?"}

    B1Esc -- "Yes (Revisit trigger hit)" --> StopEsc["STOP: Escalate to Human -> reopen Design Doc Key decisions (Track A1)"]
    B1Esc -- "No" --> B1Rev["MANDATORY GATE: reviewer (read-only) — openspec validate --strict + Done when <-> Scenario coverage + WI split safety"]
    B1Rev -- "FAIL" --> B1Plan
    B1Rev -- "PASS (auto-proceed)" --> B1Commit["commander: commit openspec/changes/<N>-<slug>/ on Issue branch -> close planner"]

    B1Commit --> SplitWT["Stage B2: commander — Create per-WI branches + dedicated worktrees from exact committed spec SHA; verify location / branch / HEAD before coder handoff"]
    SplitWT --> CoderA["coder A (worktree WI-1) — implement + task 検証 + mise run ci + local commit (do not edit tasks.md)"]
    SplitWT --> CoderB["coder B (worktree WI-2) — implement + task 検証 + mise run ci + local commit (do not edit tasks.md)"]

    CoderA --> RevA["MANDATORY GATE: reviewer (read-only) — Review WI-1 commit vs specs/ & tasks.md"]
    CoderB --> RevB["MANDATORY GATE: reviewer (read-only) — Review WI-2 commit vs specs/ & tasks.md"]

    RevA -- "FAIL / accepted nit" --> CoderA
    RevB -- "FAIL / accepted nit" --> CoderB

    RevA -- "PASS (record deferred nits/decisions)" --> Integrate["Stage B2-Integrate: commander or integration coder — Integrate WI commits into Issue worktree on Issue branch (ff / cherry-pick / merge)"]
    RevB -- "PASS (record deferred nits/decisions)" --> Integrate

    Integrate --> HasWI3{"Integration WI needed?"}
    HasWI3 -- "Yes" --> CoderInt["coder (Issue worktree) — wire integration + E2E tests + local commit"] --> ArchiveStep
    HasWI3 -- "No" --> ArchiveStep

    ArchiveStep["coder (Issue worktree) — Mark tasks.md [x], verify every Done when item & mise run ci, run openspec archive <name> -y as separate commit"]
    ArchiveStep --> FinalRev["MANDATORY GATE: reviewer (read-only) — Review <start>..HEAD (code + Done when evidence + archive commit + openspec/specs/ diff)"]
    FinalRev -- "FAIL / accepted nit" --> ArchiveStep

    FinalRev -- "PASS" --> GateInt{"Join gate (B2-Integrate): pdk gate check --run <run_id> --sha <sha> --workflow issue-to-pr --gate integrate"}
    GateInt -- "exit 0" --> Coord["Stage B3: coordinator (claude-sonnet-5-5, Issue worktree, /pr-create) — Verify preconditions, pdk gate check --run <run_id> --workflow issue-to-pr --gate push --sha <HEAD> exits 0 before every push, git push, gh pr create (Closes #N, Change, Verification, Archive), watch CI & bots"]
    GateInt -- "exit 3 (gate failed)" --> FinalRev
    GateInt -- "exit 1 (runtime) / 2 (usage)" --> StopGateErr["STOP: operator remediation (runtime/usage error)"]
    Coord --> BotCheck{"Bot review findings?"}

    BotCheck -- "False positive / known decision" --> ReplyResolve["coordinator: reply with evidence & resolve"]
    BotCheck -- "Simple bug" --> FixCoder["coder: fix (+ update openspec/specs/ if spec changed) + mise run ci + local commit"]
    BotCheck -- "Tech trade-off / spec boundary" --> EscalateTL["tech-lead (+ per-question researcher /ask)"]
    EscalateTL --> EscalatedDecision["Decision (or Escalation to Design Doc)"] --> FixCoder
    FixCoder --> ReRev["MANDATORY GATE: reviewer (read-only) — Re-review fix commit (PASS)"]
    ReRev -- "FAIL" --> FixCoder
    ReRev -- "PASS" --> FFMerge["commander (Issue worktree): git merge --ff-only <fix-sha> — fast-forward PR branch (Issue branch) to reviewed SHA"]
    FFMerge -- "ff impossible: rebase onto current PR-branch HEAD" --> FixCoder
    FFMerge --> CoordPush["coordinator: pdk gate check --run <run_id> --sha <new-HEAD> --workflow issue-to-pr --gate push (exit 0) -> git push & re-watch CI/bots"]
    CoordPush --> BotCheck

    BotCheck -- "All CI checks green AND all AI bot reviews settled<br/>with 0 unresolved threads" --> MergeAuth{"Merge authorized?"}
    MergeAuth -- "Escalate to root worktree-lead / Human" --> MergeAuth
    MergeAuth -- "Yes" --> Merge["coordinator: gh pr merge (Closes #N + updates specs)"]
    Merge --> Cleanup["Stage B3-Cleanup: worktree-lead (root checkout) — Record Workflow follow-up / deferred nits on downstream Issues, pdk close agents, wt remove -D WI/Issue worktrees (when authorized), update local default branch (e.g., git fetch / git pull --ff-only if checked out)"]
```

### Track B Key Rules
- **Dedicated Issue worktree per Issue**: The root `worktree-lead` only performs Stage B0 in the root checkout — an orchestration location, not a required branch — then hands Stages B1–B3 to one Issue-specific `commander` inside the dedicated Issue worktree; WI integration and PR-branch fast-forwards happen there, never in the root checkout.
- **No `Done when`, no Proposal**: OpenSpec only checks artifact file presence, not Issue content. Before creating `proposal.md`, verify Issue `#N` has an observable `Done when` checklist; stop if missing.
- **Auto-proceed after Track B1 PASS**: Once `proposal.md`, `specs/`, optional `design.md`, and `tasks.md` pass `reviewer` (and have no open `Escalation`), commit them on the Issue branch and proceed directly to Stage B2 without waiting for extra human approval.
- **Branch WI worktrees from the committed spec**: Create per-WI branches and dedicated worktrees *after* committing `openspec/changes/<N>-<slug>/` on the Issue branch, each from that exact committed spec SHA, so every parallel `coder` sees the exact same specs and tasks; verify worktree location / branch / `HEAD` before each coder handoff.
- **Avoid `tasks.md` merge conflicts**: Parallel `coder` worktrees only commit code and tests. Checkbox updates (`[x]`) in `tasks.md` are applied once during Stage B2 integration in the Issue worktree.
- **Archive before final review (Guardrail-strict)**: Run `openspec archive "<name>" -y` and commit it separately (`chore(openspec): archive <name>`) during Stage B2 integration in the Issue worktree so it passes through the mandatory final `reviewer` gate before `coordinator` pushes or opens the PR.
- **Record verdicts & memory in the run ledger (Phase 2a)**: `reviewer` records commit-bound verdicts via `pdk verdict record --sha <sha> --result pass|fail --target wi|spec|final --summary "..."` — inside the spawned Herdr pane this binds `provenance: "verified"` to the pane's `run_id`/`role`/`slot` (e.g. `pdk verdict record --sha HEAD --result pass --target final --summary "..."`); outside Herdr (`HERDR_ENV != 1`) the same command requires explicit asserted-provenance flags, e.g. `pdk verdict record --sha <sha> --result pass --run <run-id> --role reviewer --target final --summary "..."` (`provenance: "asserted"`); `tech-lead`, `coder`, and `reviewer` persist deferred notes via `pdk memory add --type decision|nit|handoff --body "..." [--ref <file:line>]`; the Issue `commander` or coordinator reads them back with `pdk memory list --run <run_id>` for cross-phase handoff and PR/downstream-Issue follow-ups.
- **Enforce join gates before integrate & push**: Workflows declare named gates in `+++` frontmatter as `gate_<name> = ["<role>:pass", ...]` (e.g. `gate_integrate`, `gate_push` in `issue-to-pr`, resolved against Role TOML names). `pdk gate check --run <run_id> --sha <sha> --workflow issue-to-pr --gate integrate` must exit `0` before the B2-Integrate -> B3 handoff, and `pdk gate check --run <run_id> --sha <new-HEAD> --workflow issue-to-pr --gate push` must exit `0` before every `git push` — including each post-bot-fix push, since every fix produces a new SHA and the gate is exact-SHA-bound (exit `3` = gate failed, `1` = runtime error, `2` = usage error; only `verified` `fleet` verdicts on the exact commit SHA count unless `--allow-asserted` is passed). Verdicts are read back with `pdk verdict list --run <run_id> [--wi <id>] [--sha <sha>]`. The opt-in hook lifecycle — `pdk hook install pre-push`, `pdk hook status pre-push`, `pdk hook uninstall pre-push`, and git-invoked `pdk hook run pre-push` — enforces the push gate automatically and never accepts asserted verdicts.
- **Role relabel clears the `terminal_id` anchor**: `pdk role set <target> <new-role>` with a **pane-ID target** (ID containing `:`, the `ByPaneID` entry that `pdk context`/`pdk hook`/`pdk list` verify) assigning a *different* role clears the recorded `terminal_id` anchor while preserving run identity fields — the pane then fails closed in `pdk context`, `pdk list --run/--workflow`, and `pdk hook run pre-push` until re-spawned (purpose-only updates keep the anchor). An agent-name target updates only the `ByAgentName` entry and leaves a spawned pane's `ByPaneID` anchor untouched.
- **Issue-`commander` handoff precondition**: Before sending a re-review to `reviewer` or handing off to `coder` or `coordinator`, the Issue `commander` MUST confirm the upstream agent has settled (`idle`/`done`), read its output via `herdr agent read`, and verified the actual on-disk files / `git diff` / commit SHA match what the downstream prompt claims.

## PR & Bot Review Triage Sequence

```mermaid
sequenceDiagram
    participant Coord as coordinator (Sonnet, /pr-create)
    participant GH as GitHub PR / CI / Bots
    participant TL as tech-lead + researcher (/ask)
    participant Coder as coder (Devin)
    participant Rev as reviewer (Opus, read-only)
    participant Cmdr as commander (Issue worktree)
    participant Lead as worktree-lead (root checkout)

    Coord->>Coord: Verify preconditions (all_done, no open Escalation, archive commit present)
    Coord->>Coord: pdk gate check --run <run_id> --sha HEAD --workflow issue-to-pr --gate push (exit 0) + pdk memory list --run <run_id> for deferred nits/decisions
    Coord->>GH: git push & gh pr create (Closes #N, Change, Verification, Archive)
    Coord->>GH: Watch CI, Devin Review, Kilo Code Review
    GH-->>Coord: Review threads posted
    Coord->>Coord: Verify each claim against codebase, openspec/specs/, & Design Doc

    alt False positive or Design Doc Non-Goal
        Coord->>GH: Reply with file:line / spec / Design Doc citation & resolve
    else Technical trade-off or spec boundary
        Coord->>TL: Escalate finding (1 question per researcher /ask)
        TL-->>Coord: Technical decision
        opt Code or spec change required
            Coord->>Coder: Delegate fix (+ openspec/specs/ update if needed, local commit only)
            Coder-->>Coord: Commit SHA + mise run ci PASS
            Coord->>Rev: Mandatory re-review of fix commit
            Rev-->>Coord: PASS
            Coord->>Cmdr: Fast-forward PR branch (in Issue worktree: git merge --ff-only <fix-sha>)
            Cmdr-->>Coord: PR branch at <new-HEAD>
            Coord->>Coord: pdk gate check --run <run_id> --sha <new-HEAD> --workflow issue-to-pr --gate push (exit 0)
            Coord->>GH: git push & re-watch
        end
    else Simple bug (no spec change)
        Coord->>Coder: Delegate fix (local commit only)
        Coder-->>Coord: Commit SHA + mise run ci PASS
        Coord->>Rev: Mandatory re-review of fix commit
        Rev-->>Coord: PASS
        Coord->>Cmdr: Fast-forward PR branch (in Issue worktree: git merge --ff-only <fix-sha>)
        Cmdr-->>Coord: PR branch at <new-HEAD>
        Coord->>Coord: pdk gate check --run <run_id> --sha <new-HEAD> --workflow issue-to-pr --gate push (exit 0)
        Coord->>GH: git push & re-watch
    end

    Coord->>Lead: All checks green & threads resolved (request merge approval if not pre-authorized)
    Lead-->>Coord: Merge authorized
    Coord->>GH: gh pr merge (Closes #N + specs archived)
    Coord-->>Lead: Merged SHA + Issue closed
    Lead->>Lead: Record Workflow follow-up / deferred nits on downstream Issues, pdk close agents, update local default branch (e.g., git fetch / git pull --ff-only if checked out)
```

## Approval Observation Procedure (Phase 2b)

Phase 2b ([Approval History design](../design/2026-12-19-approval-history.md); Stage 1 merged in PR #65) adds a user-wide, append-only approval-observation stream at `<ledger-root>/approvals/events/`, isolated from the run ledger and from join gates. Any agent that sees an approval interaction — the `commander` by default, but also agents outside a run — may record one structured observation per interaction so external retrospectives can compare recommendations with human choices. Recording never controls the pane: approval handling stays with the human and the harness, and a past choice grants no authority.

### Observer lifecycle

1. **Present and wait**: when a harness approval prompt becomes visible in Herdr (`herdr agent read --source visible`), surface the options and any recommendation to the human and wait. The human answers the prompt directly; the observer never sends approval keys, never auto-approves `blocked` prompts, and never treats a past decision as authorization for a new request.
2. **Capture what is known**: record `choice` + `choice_source` (`observed` or `human_report`) when the choice is visible or the human explicitly reports it. When only resumed work is visible, leave `choice`, `choice_source`, and every unconfirmed `effective_scope` dimension as `"unknown"` — never ask follow-up questions just to complete a record, and never assume effective permission from an offered option or a confirmed choice alone.
3. **Record once**: after the interaction, submit exactly one payload with `pdk approval record [--repo-context] --json < payload.json`. The scalar fields `kind`, `harness`, `request_kind`, `operation`, `recommendation`, `choice`, and `choice_source` use closed enumerations — as do each `offered` option's `choice`/`match` and the `effective_scope` dimensions (`duration`, `match`, `target`) — while optional `subject` is a structured object whose `run_id`/`role` identifiers are regex-validated rather than enum-checked. `offered` is required and keeps three states distinct — `null` (prompt missed or only partially seen), `[]` (confirmed the prompt displayed no options), or a nonempty canonically ordered array of options with per-option `match`. In-run observations may add explicit `subject` (`run_id`, `role`) and opt in to `--repo-context` for an opaque repository correlation key; out-of-run observations omit both.
4. **Optional Memory link**: when a run exists, an observer may add a non-sensitive note — `pdk memory add --run <run_id> --type decision|nit|handoff --body "..." --ref <event_id>` — so the note's `refs` point at the approval `event_id` (`apv-<unixnano>-<16hex>`). Memory remains optional, keeps its existing validation rules, and never feeds gates.
5. **Surface failures, never retry blindly**: a rejected payload exits `2` (validation — nothing is written and rejected input is never echoed); a write/runtime failure exits `1`. Surface the recording failure visibly without blind retries, and never repeat or undo the human's approval action. One submission per interaction is a workflow convention with no exactly-once delivery guarantee; a missed interaction simply leaves a gap for the retrospective to note.

### Sensitive-content exclusion

Raw commands, arguments, filesystem paths, dialog text, and rule strings stay out of approval CLI arguments, stored approval records, and Memory. The recorder maps unfamiliar UI concepts to `unknown`, rejects unsupported fields, and its diagnostics name the expected field and allowed values without echoing rejected input — omit unrepresentable details instead of approximating them.

### Reference walkthrough 1 — simulated Git prefix prompt (in-run, known disagreement)

Context: inside a scratch Git checkout with an active run (`run-walkthrough-1`, subject role `coder`); opt in to `--repo-context`. The `agy` harness shows a Git command approval dialog offering single use, a session prefix rule, a persistent prefix rule, and deny. The observer recommends `once`; the human answers directly and explicitly reports choosing `session` (`human_report`). The effective permission rule is not confirmed, so every `effective_scope` dimension stays `"unknown"`.

```json
{
  "kind": "approval",
  "harness": "agy",
  "request_kind": "command",
  "operation": "git",
  "offered": [
    {"choice": "once"},
    {"choice": "session", "match": "prefix"},
    {"choice": "persistent", "match": "prefix"},
    {"choice": "deny"}
  ],
  "recommendation": "once",
  "choice": "session",
  "choice_source": "human_report",
  "effective_scope": {
    "duration": "unknown",
    "match": "unknown",
    "target": "unknown"
  },
  "subject": {
    "run_id": "run-walkthrough-1",
    "role": "coder"
  }
}
```

```bash
# Isolate the simulated walkthrough in a throwaway ledger root so the
# fictional records never touch the real approval/Memory ledger. The
# ${LEDGER_DIR:?} guard on each --ledger-dir fails closed in the shell when
# LEDGER_DIR is unset or empty, so copying a single command cannot silently
# fall back to the real ledger.
LEDGER_DIR="$(mktemp -d)"

pdk approval record --repo-context --ledger-dir "${LEDGER_DIR:?set LEDGER_DIR to an isolated temp dir}" --json < approval-1.json
# stdout: ApprovalEvent JSON — capture its event_id field (e.g., "apv-...")

# Optional: link a non-sensitive run Memory note to the event
pdk memory add --run run-walkthrough-1 --type decision \
  --body "Human chose broader session approval than once recommendation; review git prefix rules in retrospective." \
  --ref <event_id> --ledger-dir "${LEDGER_DIR:?set LEDGER_DIR to an isolated temp dir}" --json

# External reader inspects the observation
pdk approval list --ledger-dir "${LEDGER_DIR:?set LEDGER_DIR to an isolated temp dir}" --json
```

An external reader identifies a comparable disagreement — `recommendation: "once"` vs `choice: "session"` with `choice_source: "human_report"` — while `effective_scope` remains `{"duration":"unknown","match":"unknown","target":"unknown"}`, so no effective permission is assumed. `pdk memory list --run run-walkthrough-1 --ledger-dir "${LEDGER_DIR:?set LEDGER_DIR to an isolated temp dir}" --json` returns the note with `refs` containing `<event_id>`.

### Reference walkthrough 2 — simulated workspace trust prompt (out-of-run, unknown outcome)

Context: a non-Git directory with `HERDR_ENV` unset — no `--repo-context`, no `subject`, and no Memory note. The `agy` harness pauses on a workspace trust prompt; the observer sees only resumed work and does not ask follow-up questions to fill gaps. The target class (`worktree`) is known while duration and match stay `"unknown"`; `offered` is `null` (the prompt options were not fully observed) and `recommendation` is `"none"` (a known absence of a recommendation).

```json
{
  "kind": "approval",
  "harness": "agy",
  "request_kind": "workspace_trust",
  "operation": "unknown",
  "offered": null,
  "recommendation": "none",
  "choice": "unknown",
  "choice_source": "unknown",
  "effective_scope": {
    "duration": "unknown",
    "match": "unknown",
    "target": "worktree"
  }
}
```

```bash
# Reuses the same LEDGER_DIR as Walkthrough 1 and fails closed in the shell
# if LEDGER_DIR is unset or empty
pdk approval record --ledger-dir "${LEDGER_DIR:?set LEDGER_DIR to an isolated temp dir}" --json < approval-2.json
pdk approval list --ledger-dir "${LEDGER_DIR:?set LEDGER_DIR to an isolated temp dir}" --json   # same ledger root: two records total
```

An external reader separates the unknown outcome (`choice: "unknown"`, `choice_source: "unknown"`, `effective_scope.duration: "unknown"`, `effective_scope.target: "worktree"`) from the known disagreement recorded in Walkthrough 1 — one record per interaction and no follow-up questions in either walkthrough.

## Non-Negotiable Guardrails

| Rule | Rationale |
| :--- | :--- |
| **1 Issue = 1 OpenSpec Change (`<N>-<slug>`)** | Keeps traceability 1:1 from Issue to Change to PR. If an Issue does not fit one Change, return to Design Doc `Stages` and split the Stage rather than creating multiple changes for one Issue. |
| **No `Done when`, no Proposal** | `Done when` is the root of `specs/` Scenarios, `tasks.md` verification, and the PR `Verification` table. Stop before writing `proposal.md` if the Issue lacks observable `Done when` items. |
| **Commit OpenSpec artifacts before branching WI worktrees** | Ensures every parallel `coder` worktree starts from the reviewed, locked `openspec/changes/<N>-<slug>/` snapshot committed on the Issue branch and prevents spec drift across worktrees. |
| **One Issue = one dedicated Issue worktree + `commander`** | The root `worktree-lead` runs Stage B0 in the root checkout (an orchestration location, not a required branch), creates the Issue branch and its dedicated worktree, verifies location/branch/`HEAD`, and hands Stages B1–B3 to the Issue `commander`; integration happens in the Issue worktree so parallel Issues never share a checkout. |
| **Halt on unresolved `Escalation`** | If `design.md` records a Design Doc `Revisit trigger` hit in `Escalation`, stop implementation and reopen the Design Doc's `Key decisions` (Track A1) before proceeding or opening a PR. |
| **Archive inside the PR before final `reviewer` PASS** | Merging the PR must atomically update `openspec/specs/`, close the Issue, and prove every `Done when` item. Committing `chore(openspec): archive <name>` before final review keeps `coordinator` strictly free of source/spec edits. |
| **No unreviewed commit leaves a worktree** | Every Design Doc, OpenSpec Change, WI commit, archive commit, and fix/nit commit must receive a `reviewer` PASS before integration into the Issue branch or `git push` by `coordinator`. |
| **1 question = 1 `researcher` session (`/ask`)** | Prevents context bleed and runaway deep-dives; keeps factual verification focused and verifiable (`CONFIRMED / WRONG / PARTIAL`). |
| **Manage role lifecycles intentionally** | Close ephemeral `researcher` sessions immediately, but keep `tech-lead` alive through Track B1/PR escalations and keep `coordinator` alive from push through merge to avoid cold-start overhead and context loss. |
| **Preserve deferred nits & mid-phase decisions** | Before closing `reviewer` or `tech-lead`, persist any `## Workflow follow-up` items, deferred non-blocking nits, and micro-decisions affecting downstream Phases into the run ledger via `pdk memory add --type decision|nit|handoff` (read back with `pdk memory list --run <run_id>`), the PR body, or downstream Issue comments. |
| **Verify join gates before integrate & push** | `pdk gate check` evaluates `verified` `fleet` `<role>:pass` verdicts on the exact commit SHA declared by workflow `gate_<name>` frontmatter (`gate_integrate` at B2-Integrate, `gate_push` before `git push`); exit `0` is required and the opt-in `pdk hook install pre-push` hook enforces the push gate without ever accepting `--allow-asserted` verdicts. |
| **Record verdicts & memory in the run ledger** | Facts (`pdk verdict record`, `provenance: "verified"` only inside `terminal_id`-anchored spawned panes) stay strictly separate from derived memory (`pdk memory add`); memory never feeds gate evaluation, and verdicts bind to normalized commit SHAs (SHA-1 or SHA-256). |
| **Commander handoff precondition** | Before sending a re-review to `reviewer` or handing off to `coder`/`coordinator`, the Issue `commander` MUST confirm the upstream agent settled (`idle`/`done`), its output was read (`herdr agent read`), and the actual on-disk files / `git diff` / commit SHA match what the downstream prompt claims. |
| **Role change clears `terminal_id` anchor** | `pdk role set` with a pane-ID target assigning a different role clears the pane's recorded `terminal_id` (run identity is preserved), so the pane fails closed in `pdk context`, `pdk list --run/--workflow`, and `pdk hook run pre-push` until re-spawned — a relabelled pane cannot keep recording `verified` verdicts under the wrong role. (Agent-name targets update only the `ByAgentName` entry and leave a spawned pane's `ByPaneID` anchor untouched.) |
| **Dedicated tabs for non-coding roles** | Use `herdr tab create` for `planner`, `tech-lead`, `researcher`, `reviewer`, and `coordinator` so panes stay readable until `pdk spawn --target tab` (`v0.3.0`) is implemented. |
| **Never auto-approve `blocked` prompts; observe approvals once (Phase 2b)** | Surface the visible screen (`herdr agent read --source visible`) to the human and wait for explicit approval — the human answers directly, the observer never sends approval keys and never treats past decisions as authorization. After the interaction, record exactly one structured observation per the [Approval Observation Procedure (Phase 2b)](#approval-observation-procedure-phase-2b): closed enumerations only, `choice`/`choice_source`/unconfirmed `effective_scope` left `"unknown"` without follow-up questions or assumed effective permission, raw commands/arguments/paths/dialog text/rule strings excluded from CLI arguments, records, and Memory, optional non-sensitive Memory link via `--ref <event_id>` when a run exists, and recording failures (exit `2`/`1`) surfaced visibly without blind retries or repeating/undoing the human action. |
| **Explicit authorization for merge & cleanup** | `coordinator` only runs `gh pr merge` when authorized (using the merge strategy approved by the human); the root `worktree-lead` only runs `wt remove` on WI/Issue worktrees when requested. |
| **Merge gate: everything settled, 0 unresolved threads** | `coordinator` never merges until ALL CI checks AND all AI bot reviews (e.g., Devin Review, Kilo Code Review) have settled and 0 unresolved review threads remain on the PR — late bot findings must not land after the gate closed. |
| **Verify bot claims before coding** | `coordinator` (Sonnet) must check bot comments against source code, `openspec/specs/`, and Design Docs to filter false positives before delegating to `coder`. |

## Retrospective Notes (`v0.2.0` -> `v0.3.0` -> OpenSpec Integration)

- **Parallel worktrees + mandatory per-WI review (`v0.2.0` PR #7)**: Running 3 disjoint `coder` worktrees in parallel with mandatory per-WI `reviewer` gates (and re-reviews after every fix) reached PR + full bot triage in ~19 minutes (down from ~93 min in Phase 1 and ~52 min in Phase 2).
- **Model selection matters**: Upgrading `coordinator` from Haiku to Sonnet (`claude-sonnet-5-5`) eliminated false-positive misrouting on bot reviews, while scoping `researcher` to `swe-2-1-high` + `/ask` keeps factual verification sharp.
- **`Design Doc -> Issue` contract locking lessons (`v0.3.0` PR #9, Issues #10–#12, PR #13)**: Earlier dogfooding locked contracts inside Issues (Track A2) to enable an Impl Fast-path. Moving contract locking and implementation impact into a 1:1 **OpenSpec Change** (`openspec/changes/<N>-<slug>/`) keeps Issues concise and intent-only while giving `coder` and `reviewer` structured, machine-validated `specs/` Scenarios, `design.md` Escalation paths, and `tasks.md` verification gates.
- **Context preservation across closed agents**: Observing PR #13 showed that non-blocking `reviewer` nits and mid-phase `tech-lead` micro-decisions vanish when child panes are closed unless explicitly recorded on the PR / downstream Issues, motivating both the **Context & Nit Preservation** guardrail here and **Project-Scoped Decision & Nit Memory** in [docs/ROADMAP.md](../ROADMAP.md).
- **Role / Workflow decoupling**: Keeping workflow orchestration in standalone documents like this file—rather than hardcoding steps into Role TOMLs—keeps roles reusable across projects and motivates `pdk workflow` in [docs/ROADMAP.md](../ROADMAP.md).
