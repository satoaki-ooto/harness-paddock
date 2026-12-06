# Autonomous Orchestration Workflow & Role Architecture

Standard end-to-end multi-agent role topology and workflow for `harness-paddock` (`pdk` / `pdkctl`), refined from Phase 1 (PR #5), Phase 2 (PR #6), and Phase 3 (PR #7) dogfooding.

See [docs/ROADMAP.md](../ROADMAP.md) for upcoming tooling improvements (`paddock-check`, placement flags, naming conventions, enforced review gates, and `pdk workflow`).

## Role Topology

```mermaid
flowchart TD
    Human["Human"] <--> Lead["worktree-lead / Commander (root repo: base branch)"]
    Lead --> Planner["planner (read-only: WI split & parallelizability)"]
    Lead --> TechLead["tech-lead (read-only: trade-offs & PR feedback decisions)"]
    TechLead --> Researcher["researcher (read-only: 1 question = 1 session)"]

    Lead --> CoderA["coder A (worktree-1: implement + test + local commit)"]
    Lead --> CoderB["coder B (worktree-2: parallel WI, implement + test + local commit)"]

    CoderA --> Reviewer["reviewer (read-only: PASS / FAIL)"]
    CoderB --> Reviewer

    Reviewer -- "PASS" --> Coord["coordinator (claude-sonnet-5-5: git push, PR, bot watch, resolve, merge)"]
    Coord -- "simple bug" --> CoderA
    Coord -- "tech / spec question" --> TechLead
    Coord -- "scope / approval" --> Lead
```

## Roles & Responsibilities

| Role | Workspace | Model Tier | Permissions & Responsibilities |
| :--- | :--- | :--- | :--- |
| **`worktree-lead`** *(Commander)* | Root repo (base branch) | Standard–High | Human interface, overall progress, worktree lifecycle & cleanup decisions |
| **`planner`** | Dedicated tab (root repo) | Standard | Requirement breakdown, scope boundaries, Work Item splits with parallelizability (read-only; exits once planning is done) |
| **`researcher`** | Dedicated tab | Medium (`swe-2-1-high`) | Single-question, fact-based codebase & primary-source verification using `/ask` (read-only; 1 question = 1 session) |
| **`tech-lead`** | Dedicated tab | High (`claude-opus-5-5`) | Design trade-offs, Work Item split safety, and PR/bot-review technical decisions (read-only) |
| **`coder`** | Dedicated worktree (parallelizable) | Coding-focused (`swe-2-flash-max`) | Implement, test, and create clean local `git commit` for a single Work Item (no `git push`, `merge`, or worktree removal) |
| **`reviewer`** | Dedicated tab (target worktree) | High (`claude-opus-5-5`) | Independent review of diffs, edge cases, security, and CI; emits PASS/FAIL verdicts (strictly read-only; no git/PR mutations) |
| **`coordinator`** | Dedicated tab (target worktree) | Mid-tier (`claude-sonnet-5-5`) | Post-review delivery: `git push`, PR create/update, CI & AI bot review monitoring, evidence-based bot triage, thread replies/resolution, and authorized PR merge (no source edits) |

## End-to-End Workflow

```mermaid
flowchart TD
    Start["Stage 0: worktree-lead (root repo: main) — Read Issue + Design Doc, create Phase base branch"] --> Plan["Stage 1a: planner (read-only) — Split WIs (parallelizable vs serial) + surface Open Questions"]
    Plan --> ClosePlan["pdk close planner"]
    ClosePlan --> HasOQ{"Open Questions?"}
    HasOQ -- "Yes" --> TechLead["Stage 1b: tech-lead (dedicated tab, read-only) — Lock API & error contracts"]
    TechLead -. "1 question = 1 session (/ask)" .-> Res1["researcher (dedicated tab, read-only)"]
    Res1 -. "CONFIRMED / WRONG / PARTIAL" .-> TechLead
    TechLead --> CloseTL["pdk close tech-lead & researcher"]
    HasOQ -- "No" --> SplitWT["Stage 2: Create per-WI worktrees from base branch"]
    CloseTL --> SplitWT

    SplitWT --> CoderA["coder A (worktree WI-1) — implement + mise run ci + local commit"]
    SplitWT --> CoderB["coder B (worktree WI-2) — implement + mise run ci + local commit"]

    CoderA --> RevA["MANDATORY GATE: reviewer (read-only) — Review WI-1 commit"]
    CoderB --> RevB["MANDATORY GATE: reviewer (read-only) — Review WI-2 commit"]

    RevA -- "FAIL / accepted nit" --> CoderA
    RevB -- "FAIL / accepted nit" --> CoderB

    RevA -- "PASS" --> Integrate["Stage 3: Integrate WI commits into base-branch worktree (cherry-pick / merge)"]
    RevB -- "PASS" --> Integrate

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
    MergeAuth -- "Yes" --> Merge["coordinator: gh pr merge --squash (Closes #N)"]
    Merge --> Cleanup["Stage 5: worktree-lead (root repo) — pdk close agents, wt remove -D, git pull --ff-only"]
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
    Coord->>GH: gh pr merge --squash (Closes #N)
    Coord-->>Lead: Merged SHA + Issue closed
    Lead->>Lead: pdk close agents, wt remove -D, git pull --ff-only
```

## Non-Negotiable Guardrails

| Rule | Rationale |
| :--- | :--- |
| **No unreviewed commit leaves a worktree** | Every WI commit and every fix/nit commit must receive a `reviewer` PASS before integration into the base branch or `git push` by `coordinator`. |
| **1 question = 1 `researcher` session (`/ask`)** | Prevents context bleed and runaway deep-dives; keeps factual verification to ~30–60s per claim. |
| **Dedicated tabs for non-coding roles** | Use `herdr tab create` for `planner`, `tech-lead`, `researcher`, `reviewer`, and `coordinator` so panes stay readable until `pdk spawn --tab` is implemented. |
| **Never auto-approve `blocked` prompts** | Surface the visible screen (`herdr agent read --source visible`) to the human and wait for explicit approval. |
| **Explicit authorization for merge & cleanup** | `coordinator` only runs `gh pr merge` when authorized; `worktree-lead` only runs `wt remove` when requested. |
| **Verify bot claims before coding** | `coordinator` (Sonnet) must check bot comments against source code and Design Docs to filter false positives before delegating to `coder`. |

## Retrospective Notes (Phase 1 -> Phase 3)

- **Parallel worktrees + mandatory per-WI review**: In Phase 3 (PR #7), running 3 disjoint `coder` worktrees in parallel with mandatory per-WI `reviewer` gates (and re-reviews after every fix) reached PR + full bot triage in ~19 minutes (down from ~93 min in Phase 1 and ~52 min in Phase 2).
- **Model selection matters**: Upgrading `coordinator` from Haiku to Sonnet (`claude-sonnet-5-5`) eliminated false-positive misrouting on bot reviews, while scoping `researcher` to `swe-2-1-high` + `/ask` cut factual verification from 16+ min to 30–60s.
- **Role / Workflow decoupling**: Keeping workflow orchestration in standalone documents like this file—rather than hardcoding steps into Role TOMLs—keeps roles reusable across projects and motivates `pdk workflow` in [docs/ROADMAP.md](../ROADMAP.md).
