# Autonomous Orchestration Workflow & Role Architecture

Standard end-to-end multi-agent role topology and workflow for `harness-paddock` (`pdk` / `pdkctl`), covering the full **`Design Doc -> Issue -> Impl`** lifecycle. Refined from `v0.2.0` (PR #5–#7) and `v0.3.0` (Design Doc PR #9, Issues #10–#12, Phase 1 PR #13) dogfooding.

See [docs/ROADMAP.md](../ROADMAP.md) for upcoming tooling improvements (`paddock-check`, placement primitives, naming conventions, enforced review gates, declarative launch layouts, `pdk workflow`, and project-scoped memory).

## End-to-End Lifecycle (`Design Doc -> Issue -> Impl`)

```mermaid
flowchart LR
    DD["Track A1: Design Doc<br/>planner (/design-doc-coach) + reviewer + coordinator PR"]
    IS["Track A2: Issue & Contract Lock<br/>fresh planner (/issue-create) + parallel researcher (/ask) + tech-lead -> gh issue + Milestone"]
    IM["Track B: Issue -> Impl<br/>Fast-path or Stage 1 -> parallel coder + mandatory reviewer -> coordinator PR/merge"]

    DD -- "Merged Design Doc<br/>(fresh context boundary)" --> IS
    IS -- "Contract-locked Issues<br/>+ Milestone" --> IM
```

- **Context boundary**: Issue creation starts with a fresh `planner` reading only the merged Design Doc and codebase (not the Design Doc wall-climbing transcript), preventing conversation history from leaking into Issues.
- **Fast-path into Impl**: Because Track A2 already locks technical contracts and Work Item boundaries with `researcher` + `tech-lead`, Track B can skip redundant Stage 1 planning/tech-lead passes when an Issue has no open questions.

## Role Topology

```mermaid
flowchart TD
    Human["Human"] <--> Lead["worktree-lead / Commander (root repo: base branch)"]
    Lead --> Planner["planner (read-only: /design-doc-coach, /issue-create, WI split)"]
    Lead --> TechLead["tech-lead (read-only: contracts, trade-offs, PR escalations)"]
    TechLead --> Researcher["researcher (read-only: 1 question = 1 session /ask)"]

    Lead --> CoderA["coder A (worktree-1: implement + test + local commit)"]
    Lead --> CoderB["coder B (worktree-2: parallel WI, implement + test + local commit)"]

    CoderA --> Reviewer["reviewer (read-only: PASS / FAIL)"]
    CoderB --> Reviewer

    Reviewer -- "PASS" --> Coord["coordinator (claude-sonnet-5-5: git push, PR, bot watch, resolve, merge)"]
    Coord -- "simple bug" --> CoderA
    Coord -- "tech / spec question" --> TechLead
    Coord -- "scope / approval" --> Lead
```

## Roles, Responsibilities & Lifecycle Policy

| Role | Workspace | Model Tier | Lifecycle | Permissions & Responsibilities |
| :--- | :--- | :--- | :--- | :--- |
| **`worktree-lead`** *(Commander)* | Root repo (base branch) | Standard–High | Session-long | Human interface, overall progress, worktree lifecycle, context/nit handoff & cleanup decisions |
| **`planner`** | Dedicated tab (root repo) | Standard | Task-scoped (close when doc/drafts done) | Design Doc wall-climbing (`/design-doc-coach`), fresh-session Issue drafting (`/issue-create`), or WI decomposition when an Issue is unsplit (read-only, except writing the approved Design Doc when explicitly authorized) |
| **`researcher`** | Dedicated tab | Medium (`swe-2-1-high`) | Ephemeral (**1 question = 1 session**, close immediately) | Single-question, fact-based codebase & primary-source verification using `/ask` (read-only; emits `CONFIRMED / WRONG / PARTIAL`) |
| **`tech-lead`** | Dedicated tab | High (`claude-opus-5-5`) | **Phase-scoped (keep alive until phase finishes)** | Lock API/error/file-boundary contracts, evaluate trade-offs, audit Work Item split safety, and resolve PR/bot escalations (read-only; keep alive across Issue finalization or PR escalations to avoid cold restarts) |
| **`coder`** | Dedicated worktree (parallelizable) | Coding-focused (`swe-2-flash-max`) | Worktree-scoped (keep until WI PASS / integrated) | Implement, test, and create clean local `git commit` for a single Work Item or fix (no `git push`, `merge`, or worktree removal) |
| **`reviewer`** | Dedicated tab (target worktree) | High (`claude-opus-5-5`) | Gate-scoped (close after PASS) | Independent review of Design Docs, diffs, edge cases, security, and CI; emits PASS/FAIL verdicts (strictly read-only; no git/PR mutations) |
| **`coordinator`** | Dedicated tab (target worktree) | Mid-tier (`claude-sonnet-5-5`) | **PR-scoped (keep alive from push through merge)** | Post-review delivery: branch/commit/push, PR create/update, CI & AI bot review monitoring, evidence-based bot triage, thread replies/resolution, and authorized PR merge (no source edits) |

---

## Track A: `Design Doc -> Issue` Workflow

```mermaid
flowchart TD
    A0["Stage A1: planner (dedicated tab, /design-doc-coach) — Investigate codebase + 2-step wall-climbing with Human via worktree-lead"] --> A1["Write docs/design/YYYY-MM-DD-slug.md (English) + update docs/ROADMAP.md"]
    A1 --> A2["MANDATORY GATE: reviewer (dedicated tab, read-only) — Verify claims vs codebase + Mermaid syntax"]
    A2 -- "FAIL" --> A1Fix["Fix Design Doc findings"] --> A2
    A2 -- "PASS" --> A3["coordinator (dedicated tab) — Feature branch, commit, push, PR, watch CI & bots, triage"]
    A3 -- "Bot / render findings" --> A3Fix["coder fix + reviewer PASS + coordinator push & resolve"] --> A3
    A3 -- "All green & merge authorized" --> A4["coordinator: merge PR -> worktree-lead: git pull --ff-only & close agents"]
    A4 --> A5["Stage A2 (Fresh Context): new planner (dedicated tab, /issue-create) — Draft 1 Issue per Stage + technical verification checklist"]
    A5 --> A6["Parallel researcher sessions (1 question = 1 session /ask) — Verify primary sources (CONFIRMED / WRONG / PARTIAL)"]
    A6 --> A7["tech-lead (keep alive until Issues published) — Lock API/error/file contracts + surface Escalations (E1..En) to Human"]
    A7 --> A8["Human approves Escalations -> gh issue create (Phase 1..N) + create/attach Milestone -> close tech-lead"]
```

### Track A Key Rules
- **Design Doc review before merge**: Treat Design Docs like code — run `reviewer` (verifying code references and Mermaid parsing) and `coordinator` (PR + CI/bot watch) before merging to `main`.
- **Fresh context for Issue drafting**: Close the Design Doc `planner` and spawn a new `planner` with `/issue-create` so Issues stand alone from the Design Doc + codebase without relying on prior chat history.
- **Technical backing before publishing Issues**: Run parallel 1-question `researcher` sessions for primary-source checks, then hand all findings to `tech-lead` (kept alive until Issues are created) to lock exact contracts, test seams, and disjoint file ownership for parallel Phase 2+ Work Items.

---

## Track B: `Issue -> Impl` Workflow

```mermaid
flowchart TD
    Start["Stage 0: worktree-lead (root repo: main) — Read Issue + Design Doc, create base branch"] --> PreLocked{"Issue already contract-locked<br/>& WI split clear?"}

    PreLocked -- "Yes (Fast-path)" --> SplitWT["Stage 2: Create per-WI worktrees from base branch"]
    PreLocked -- "No" --> Plan["Stage 1a: planner (dedicated tab, read-only) — Split WIs (parallelizable vs serial) + surface Open Questions"]
    Plan --> ClosePlan["pdk close planner"]
    ClosePlan --> HasOQ{"Open Questions?"}
    HasOQ -- "Yes" --> TechLead["Stage 1b: tech-lead (dedicated tab, keep alive through PR if needed) — Lock API & error contracts"]
    TechLead -. "1 question = 1 session (/ask)" .-> Res1["researcher (dedicated tab, read-only)"]
    Res1 -. "CONFIRMED / WRONG / PARTIAL" .-> TechLead
    TechLead --> SplitWT
    HasOQ -- "No" --> SplitWT

    SplitWT --> CoderA["coder A (worktree WI-1) — implement + mise run ci + local commit"]
    SplitWT --> CoderB["coder B (worktree WI-2) — implement + mise run ci + local commit"]

    CoderA --> RevA["MANDATORY GATE: reviewer (read-only) — Review WI-1 commit"]
    CoderB --> RevB["MANDATORY GATE: reviewer (read-only) — Review WI-2 commit"]

    RevA -- "FAIL / accepted nit" --> CoderA
    RevB -- "FAIL / accepted nit" --> CoderB

    RevA -- "PASS (record deferred nits/decisions)" --> Integrate["Stage 3: Integrate WI commits into base-branch worktree (ff / cherry-pick / merge)"]
    RevB -- "PASS (record deferred nits/decisions)" --> Integrate

    Integrate --> HasWI3{"Integration WI needed?"}
    HasWI3 -- "Yes" --> CoderInt["coder (base-branch worktree) — wire integration + E2E tests + local commit"]
    CoderInt --> FinalRev["MANDATORY GATE: reviewer (read-only) — Review integration commit + main..HEAD"]
    FinalRev -- "FAIL / accepted nit" --> CoderInt
    HasWI3 -- "No" --> FinalRev

    FinalRev -- "PASS" --> Coord["Stage 4: coordinator (claude-sonnet-5-5, dedicated tab) — git push, PR (Closes #N), watch CI & bots"]
    Coord --> BotCheck{"Bot review findings?"}

    BotCheck -- "False positive / known decision" --> ReplyResolve["coordinator: reply with evidence & resolve"]
    BotCheck -- "Simple bug" --> FixCoder["coder: fix + mise run ci + local commit"]
    BotCheck -- "Tech trade-off / spec boundary" --> EscalateTL["tech-lead (+ per-question researcher /ask)"]
    EscalatedDecision["Decision"] --> FixCoder
    EscalateTL --> EscalatedDecision
    FixCoder --> ReRev["MANDATORY GATE: reviewer (read-only) — Re-review fix commit (PASS)"]
    ReRev -- "FAIL" --> FixCoder
    ReRev -- "PASS" --> CoordPush["coordinator: git push & re-watch CI/bots"]
    CoordPush --> BotCheck

    BotCheck -- "All CI/bots green & threads resolved" --> MergeAuth{"Merge authorized?"}
    MergeAuth -- "Escalate to worktree-lead / Human" --> MergeAuth
    MergeAuth -- "Yes" --> Merge["coordinator: gh pr merge (Closes #N)"]
    Merge --> Cleanup["Stage 5: worktree-lead (root repo) — Record follow-up notes/nits on downstream Issues, pdk close agents, wt remove -D (when authorized), git pull --ff-only"]
```

## PR & Bot Review Triage Sequence

```mermaid
sequenceDiagram
    participant Coord as coordinator (Sonnet)
    participant GH as GitHub PR / CI / Bots
    participant TL as tech-lead + researcher (/ask)
    participant Coder as coder (Devin)
    participant Rev as reviewer (Opus, read-only)
    participant Lead as worktree-lead (root repo)

    Coord->>GH: git push & gh pr create (Closes #N)
    Coord->>GH: Watch CI, Devin Review, Kilo Code Review
    GH-->>Coord: Review threads posted
    Coord->>Coord: Verify each claim against codebase & Design Doc

    alt False positive or Design Doc Non-Goal
        Coord->>GH: Reply with file:line / Design Doc citation & resolve
    else Technical trade-off or spec boundary
        Coord->>TL: Escalate finding (1 question per researcher /ask)
        TL-->>Coord: Technical decision
        opt Code change required
            Coord->>Coder: Delegate fix (local commit only)
            Coder-->>Coord: Commit SHA + mise run ci PASS
            Coord->>Rev: Mandatory re-review of fix commit
            Rev-->>Coord: PASS
            Coord->>GH: git push & re-watch
        end
    else Simple bug (no spec change)
        Coord->>Coder: Delegate fix (local commit only)
        Coder-->>Coord: Commit SHA + mise run ci PASS
        Coord->>Rev: Mandatory re-review of fix commit
        Rev-->>Coord: PASS
        Coord->>GH: git push & re-watch
    end

    Coord->>Lead: All checks green & threads resolved (request merge approval if not pre-authorized)
    Lead-->>Coord: Merge authorized
    Coord->>GH: gh pr merge (Closes #N)
    Coord-->>Lead: Merged SHA + Issue closed
    Lead->>Lead: Record deferred nits/decisions on downstream Issues, pdk close agents, git pull --ff-only
```

## Non-Negotiable Guardrails

| Rule | Rationale |
| :--- | :--- |
| **No unreviewed commit leaves a worktree** | Every Design Doc, WI commit, and fix/nit commit must receive a `reviewer` PASS before integration into the base branch or `git push` by `coordinator`. |
| **1 question = 1 `researcher` session (`/ask`)** | Prevents context bleed and runaway deep-dives; keeps factual verification focused and verifiable (`CONFIRMED / WRONG / PARTIAL`). |
| **Manage role lifecycles intentionally** | Close ephemeral `researcher` sessions immediately, but keep `tech-lead` alive through Issue finalization or PR escalations and keep `coordinator` alive from push through merge to avoid cold-start overhead and context loss. |
| **Preserve deferred nits & mid-phase decisions** | Before closing `reviewer` or `tech-lead`, persist any deferred non-blocking nits and micro-decisions affecting downstream Phases (e.g., pulling a change forward to avoid Phase 2 conflicts) into the PR body, downstream Issue comment, or project memory so future sessions keep full context. |
| **Dedicated tabs for non-coding roles** | Use `herdr tab create` for `planner`, `tech-lead`, `researcher`, `reviewer`, and `coordinator` so panes stay readable until `pdk spawn --target tab` (`v0.3.0`) is implemented. |
| **Never auto-approve `blocked` prompts** | Surface the visible screen (`herdr agent read --source visible`) to the human and wait for explicit approval. |
| **Explicit authorization for merge & cleanup** | `coordinator` only runs `gh pr merge` when authorized (using the merge strategy approved by the human); `worktree-lead` only runs `wt remove` when requested. |
| **Verify bot claims before coding** | `coordinator` (Sonnet) must check bot comments against source code and Design Docs to filter false positives before delegating to `coder`. |

## Retrospective Notes (`v0.2.0` -> `v0.3.0`)

- **Parallel worktrees + mandatory per-WI review (`v0.2.0` PR #7)**: Running 3 disjoint `coder` worktrees in parallel with mandatory per-WI `reviewer` gates (and re-reviews after every fix) reached PR + full bot triage in ~19 minutes (down from ~93 min in Phase 1 and ~52 min in Phase 2).
- **Model selection matters**: Upgrading `coordinator` from Haiku to Sonnet (`claude-sonnet-5-5`) eliminated false-positive misrouting on bot reviews, while scoping `researcher` to `swe-2-1-high` + `/ask` keeps factual verification sharp.
- **`Design Doc -> Issue` pays off, and enables an Impl Fast-path (`v0.3.0` PR #9, Issues #10–#12, PR #13)**: Running `/design-doc-coach` (`planner`) -> `reviewer` -> `coordinator` PR #9, then fresh `/issue-create` (`planner`) + parallel `researcher` (`/ask`) + `tech-lead` contract locking caught real `herdr` CLI constraints (`herdr tab create` rejects `--json`, exact `.result.tab.label` path) before any code was written. In Phase 1 (PR #13, ~23 min end-to-end), re-running Stage 1a (`planner`) and Stage 1b (`tech-lead`) on an already contract-locked Issue added ~3m47s of overhead—motivating the explicit **Fast-path** in Track B and **phase-scoped lifecycle** for `tech-lead`.
- **Context preservation across closed agents**: Observing PR #13 showed that non-blocking `reviewer` nits and mid-phase `tech-lead` micro-decisions vanish when child panes are closed unless explicitly recorded on the PR / downstream Issues, motivating both the **Context & Nit Preservation** guardrail here and **Project-Scoped Decision & Nit Memory** in [docs/ROADMAP.md](../ROADMAP.md).
- **Role / Workflow decoupling**: Keeping workflow orchestration in standalone documents like this file—rather than hardcoding steps into Role TOMLs—keeps roles reusable across projects and motivates `pdk workflow` in [docs/ROADMAP.md](../ROADMAP.md).
