# Roadmap

Informal backlog and future direction for `harness-paddock` (`pdk` / `pdkctl`). Items under **Architecture Direction**, **Active Design & Phased Foundation**, and **Independent Candidates** are captured from real-world orchestration dogfooding so both humans and agents share the same context.

## Completed

- **Role `extra_args` (v0.2.0)**: CLI-specific startup arguments in Role TOML definitions, `default_kind` override guard, argument conflict validation, `pdk role get` display, docs/skill sync, and live verification.
  - Design Doc: [docs/design/2026-12-05-role-extra-args.md](design/2026-12-05-role-extra-args.md)
  - Phase 1: Issue #2 (Merged in PR #5)
  - Phase 2: Issue #3 (Merged in PR #6)
  - Phase 3: Issue #4 (Merged in PR #7)
  - Follow-up: Issue #8 (sanitize remaining role metadata display fields)
- **Spawn Placement Control (`pane` / `tab` / split direction)**: `pdk spawn` placement primitives (`--target pane|tab`, `--tab <tab-id|label>`, `--tab-label <text>`, `--direction right|down`) with offline fail-fast validation, `--branch` exclusivity, `HERDR_WORKSPACE_ID`-scoped existing-tab resolution, `tab_id`/`tab_label` result output for companion-agent chaining, docs/skill sync, and live verification.
  - Design Doc: [docs/design/2026-12-06-spawn-placement-control.md](design/2026-12-06-spawn-placement-control.md)
  - Phase 1: Issue #10 (Merged in PR #13)
  - Phase 2: Issue #11 (Merged in PR #15)
  - Phase 3: Issue #12 (Merged in PR #16)
- **Workflow Definitions, Role Binding & Run Identity (Phase 1)**: Layered workflow definitions (`.paddock/workflows/*.md` -> `~/.config/paddock/workflows/*.md`, `--workflows-dir` / `PADDOCK_WORKFLOWS_DIR` overrides) with `+++` flat frontmatter slot-to-role bindings and `## for: <slot>` sections; `pdk workflow list|get|validate`; `pdk spawn --workflow/--slot` slot resolution and `Role -> Workflow -> Task` prompt composition; run/WI/attempt identity + lineage (`--run`, `--wi`, `--ref`, `--parent-run`, `--mode`) persisted in `state.json` with `terminal_id` anchors; `pdk context` pane self-identity lookup; `pdk list --run/--workflow` filtering; `.paddock/workflows/issue-to-pr.md` starter workflow distilled from `docs/workflow/team-development.md`, docs/skill sync, and live `HERDR_ENV=1` E2E verification.
  - Design Doc: [docs/design/2026-12-12-workflow-definitions-and-run-identity.md](design/2026-12-12-workflow-definitions-and-run-identity.md) (PR #20; Stage 4/5 split in PR #21)
  - Stage 1: Issue #22 (Merged in PR #28)
  - Stage 2: Issue #23 (Merged in PR #27)
  - Stage 3: Issue #24 (Merged in PR #32)
  - Stage 4: Issue #25 (Merged in PR #31)
  - Stage 5: Issue #26 (Merged in PR #34)
- **Shared Event Ledger, Join Gates & Project Memory (Phase 2a)**: Append-only event ledger under XDG state (`<repo-key>/runs/<run_id>/events/`, one file per event with atomic rename, avoiding concurrent read-modify-write contention on `state.json` during parallel spawns) with canonical `git-common-dir` `<repo-key>` normalization across normal repos, linked worktrees, and bare repos; strict separation of **facts** (`kind: "verdict"` with two distinct provenance paths — `provenance: "verified"` via `ResolvePaneContext`/`pdk context` under `HERDR_ENV=1`, where untracked or stale Herdr panes fail closed rather than falling back, vs `provenance: "asserted"` only when `HERDR_ENV != 1` outside Herdr, requiring explicit `--run`/`--role`; `SetRole` `terminal_id` anchor-clearing on role change, normalized SHA-1/SHA-256 commit SHA binding, `origin_mode`) from **derived memory** (`kind: "memory"`: `decision`, `nit`, `handoff` via `pdk memory add|list`); deterministic Join Gate evaluator (`pdk gate check`, exit codes `0`/`3`/`1`/`2`, flat workflow `gate_<name>` frontmatter declarations, `--require`/`--allow-asserted` precedence, stable read-only contract `LoadRunEvents`/`EvaluateGate` for downstream consumers) and opt-in `git pre-push` hook (`pdk hook install|uninstall|status|run`); starter workflow `gate_integrate`/`gate_push` declarations, docs/skill sync, and live `HERDR_ENV=1` E2E verification.
  - Design Doc: [docs/design/2026-12-13-shared-ledger-and-join-gates.md](design/2026-12-13-shared-ledger-and-join-gates.md) (PR #35)
  - Stage 1: Issue #36 (Merged in PR #41)
  - Stage 2: Issue #37 (Merged in PR #43)
  - Stage 3: Issue #38 (Merged in PR #46)
  - Stage 4: Issue #39 (Merged in PR #50)
  - Stage 5: Issue #40
- **Approval History (Phase 2b)**: User-wide, append-only structured approval observations (`pdk approval record|list`, `<ledger-root>/approvals/events/`, `schema_version: 1`, closed enums, strict non-echoing stdin payload parser, deterministic `(ts, event_id)` ordering, opt-in opaque `--repo-context` correlation) isolated from run ledgers; observer procedure in the team workflow, English workflow docs, and embedded `paddock` skill with human-control guardrails, unknown-preserving fields, sensitive-content exclusion, optional Memory `--ref <event_id>` linkage, failure surfacing without blind retries, and offline walkthrough/validation coverage.
  - Design Doc: [docs/design/2026-12-19-approval-history.md](design/2026-12-19-approval-history.md)
  - Stage 1: Issue #62 (Merged in PR #65)
  - Stage 2: Issue #63

## Architecture Direction: Heterogeneous Fleet & Swarm Foundation

`harness-paddock` orchestrates **heterogeneous external CLI agents** (`claude`, `agy`, `devin`, `droid`, `pi`, `pig`, `octet`) where the LLM stays in the driver's seat for judgment, planning, and exception handling, while `paddock` provides minimal deterministic guardrails outside the agent runtimes.

Rather than building a monolithic workflow execution engine inside `paddock`, upcoming orchestration capabilities are organized into **four external foundation layers** plus **two upper layers** (keeping reusable Role TOMLs workflow-agnostic):

```text
Upper:   Workflow Definitions (Role-in-Workflow binding, mode: fleet/swarm, gate declarations)
         Launch Layouts (Declarative tab/pane topology, decoupled from workflow semantics)
         --------------------------------------------------------------------------------
Pillar 4 Approval history (structured observations across repositories and runs)
Pillar 3 Shared Event Ledger & Join Gates (verdict + commit SHA + project decision/nit memory)
Pillar 2 Report & Communication Protocol (structured agent reporting, pull-based inbox, exception monitoring)
Pillar 1 Run / Work Item / Attempt Identity & Lineage (common correlation key, optional external ticket ref, parent_run)
         --------------------------------------------------------------------------------
Base:    pdk spawn / worktree (wt) / Role TOML / placement primitives (existing)
```

- **Fleet (convergence / delivery)** and **Swarm (divergence / exploration)** are treated as phase/mode differences on the same foundation—with Swarm modeled as a bounded nested sub-run (`parent_run`) inside a Fleet rather than mixed without boundaries.
- **Ticket management stays external**: `paddock` stores only an optional opaque external reference (`ref`, e.g., `gh:owner/repo#12`) and never mirrors or mutates external issue trackers.
- **Threat model**: Guardrails prevent accidental drift and skipped checks, not adversarial bypass.

## Active Design & Phased Foundation

### Phase 3: Report Protocol, Monitoring & Swarm Sub-Runs (Planned)
- **Pillar 2 — Report Protocol & Exception Monitoring** *(evolves former Candidate #4 `paddock-check`)*:
  - Harness-agnostic structured reporting (`pdk report done|failed|blocked --ref <sha> --summary ...`) and pull-based inbox (`pdk inbox`), separating liveness (`herdr` status) from task outcome.
  - Lightweight monitoring (`paddock-check`) built on Run ID + Report events to surface only exceptions (`blocked`, unreported `idle`, `Escalation`) instead of scraping scrollback.
  - Enables bounded Swarm sub-runs (`1 question = N agents`, `parent_run`, budget/time stop) after real-world manual dogfooding.

## Independent Candidates (Not Yet Scheduled)

### Multi-Hop Agent Naming Conventions (Remaining Scope from Former #2)
- **Problem**: Passing `--name <custom>` (e.g., `rs-q4`) currently bypasses `MakeAgentName(role, paneID)`, dropping both the role identifier and pane suffix and reducing searchability/uniqueness across workspaces.
- **Ideas**:
  - Support an optional short `name_prefix` in Role TOML (e.g., `researcher` -> `rs`, `tech-lead` -> `tl`).
  - Add `--tag` / `--slug` to `pdk spawn` to synthesize `<prefix>-<tag>-<pane>` (e.g., `rs-q4-w1tp7`) within the 32-character limit.
  - Record `parent_pane` / `parent_agent` in `state.json` and pair with Pillar 1 `run_id` for tree views (`pdk list --tree`) and parent-scoped cleanup.

### Declarative Agent Launch Layout & Pre-Allocated Topology (Former #7)
- **Problem**: Even with `pdk spawn` placement primitives (Completed), repeatedly orchestrating structured multi-agent layouts (e.g., `planner` + `tech-lead` side-by-side in one tab, `coder` + `reviewer` per worktree tab) manually via imperative commands puts layout responsibility on the caller. Embedding placement defaults inside Role TOMLs would couple layout to reusable roles and conflict across team topologies.
- **Ideas**:
  - Support declarative launch-layout definitions (distinct from workflow definitions) that define the agent set, tab/pane topology, and optional pre-allocated panes for `paddock` to launch and track consistently.
  - Combine with mechanical naming conventions so both humans and agents can locate and recognize panes/tabs predictably, while keeping `pdk spawn` CLI primitives available for ad-hoc scaling.

### Command Code (`commandcode`) Agent Support (Former #9)
- **Problem**: `paddock` currently supports `claude`, `agy`, `devin`, `droid`, `pi`, `pig`, and `octet`, but does not include Command Code (`commandcode` / `cmd`), preventing teams from assigning Command Code to roles or spawning it via `pdk spawn`.
- **Ideas**:
  - Register `commandcode` in `agentProfiles` (`internal/paddock/agents.go`) with `Binary: "commandcode"`, `ModelFlag: "--model"`, and `EffortFlag: "--effort"`.
  - Start with `HerdrNative: false` (pane command launch, matching `pig` and `octet`) until `herdr agent start --kind` adds native `commandcode` support, then promote to `HerdrNative: true` if appropriate.
  - Document compatible `extra_args` options (e.g., `--permission-mode`, `--trust`, `--plan`, `--skip-onboarding`) and update CLI help, README, `AGENTS.md`, and the `paddock` skill.
