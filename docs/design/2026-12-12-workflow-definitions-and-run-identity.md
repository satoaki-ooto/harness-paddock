# Layered Workflow Definitions & Run Identity Foundation (Phase 1)

# Background

`harness-paddock` (`pdk` / `pdkctl`) manages and launches **heterogeneous external CLI coding agents** (`claude`, `agy`, `devin`, `droid`, `pi`, `pig`, `octet`) across Herdr panes and `worktrunk` (`wt`) worktrees. Roles are defined in layered TOML files (`.paddock/roles/*.toml` -> `~/.config/paddock/roles/*.toml`) and intentionally kept workflow-agnostic so a single role (`coder`, `reviewer`, `coordinator`, etc.) stays reusable across projects.

Through `v0.2.0`–`v0.3.0` dogfooding, multi-agent orchestration instructions have grown into a single 224-line prose document ([docs/workflow/team-development.md](../workflow/team-development.md)) mixing high-level flow, per-role operational constraints, non-negotiable guardrails, and retrospective notes. Today:

1. **Manual prompt repetition and drift**: Passing workflow-specific rules to each spawned role requires repeating instructions manually in `pdk spawn --task`, risking drift and omitted constraints (such as "`coder` must not edit `tasks.md` during parallel WI implementation" or "`reviewer` must bind verdicts to the commit SHA").
2. **No execution correlation key**: `state.json` currently tracks only `pane_id` / `agent_name` -> `{role, purpose}`. There is no identifier tying spawned agents to a workflow run, a Work Item (WI), a specific spawn attempt, a parent run, or an external ticket reference. Without this identity layer, downstream pillars in [docs/ROADMAP.md](../ROADMAP.md) (shared event ledger, cross-role review gates, project decision/nit memory, structured reporting, and external hook evaluation) have no common correlation key.
3. **Heterogeneous fleet vs homogeneous swarm**: Homogeneous multi-agent frameworks that run inside a single agent runtime (for example, in-process Pi SDK workflow runners) get structured return values, hooks, and shared memory from that single runtime. In `harness-paddock`, agents are independent external CLIs whose only universal common denominator is shell execution, git, and files. Keeping the LLM (Commander) in the driver's seat for judgment, wall-climbing, and exception handling while enforcing minimal deterministic guardrails outside the agents requires four thin external foundation pillars ([docs/ROADMAP.md](../ROADMAP.md#architecture-direction-heterogeneous-fleet--swarm-foundation)) rather than a monolithic execution engine.

# Goal

Introduce **layered workflow definitions with role-to-slot binding** (`pdk workflow`) and a **first-class Run / Work Item / Attempt identity layer** (`--workflow`, `--slot`, `--run`, `--wi`, `--ref`, `--parent-run`, `--mode` on `pdk spawn`), decomposing monolithic workflow prose into reusable, role-targeted definitions while establishing the correlation foundation for future shared ledgers, external guardrail evaluators, and bounded exploration swarms.

# Expected Impact

- **Eliminates prompt copy-paste drift**: Callers pass `--workflow <name> [--slot <slot>]` to `pdk spawn` instead of manually repeating workflow rules in `--task`, while keeping Role TOML files completely decoupled from any specific workflow.
- **Decomposes monolithic workflow prose**: Allows large documents like [docs/workflow/team-development.md](../workflow/team-development.md) to split into a concise Commander overview and per-slot injected guidance.
- **Establishes the universal correlation key for future pillars**: Recording validated `run_id`, `wi_id`, `attempt_id`, optional `parent_run`, optional opaque external `ref`, and `mode` in `state.json`—and resolving them from any child pane via `$HERDR_PANE_ID` (`pdk context`)—enables Phase 2 (shared ledger / join gates + external `pdk guard` evaluator) and Phase 3 (structured report / inbox + bounded Swarm sub-runs) without breaking schemas.
- **Preserves Go stdlib-only simplicity**: Adds no external dependencies, no background daemon, and no embedded scripting runtime.

# Goals (In Scope)

- **Layered Workflow Definitions (`pdk workflow`)**:
  - Discover workflow definitions in project-over-global priority order: `.paddock/workflows/*.md` -> `~/.config/paddock/workflows/*.md`, with `--workflows-dir` and `PADDOCK_WORKFLOWS_DIR` overrides (mirroring existing Role TOML lookup).
  - Define a Go-stdlib-only "flat structured frontmatter (`+++` delimiters) + Markdown body" format:
    - Header: `name`, `description`, `default_mode` (`fleet` | `swarm`, default `fleet`), optional `version`, and flat slot-to-role bindings (`slot_<slot> = "<role>"`) referencing existing Role TOML names without mutating Role TOMLs.
    - Body: a shared/Commander section plus optional per-slot guidance sections (`## for: <slot>`, ignoring headings inside fenced code blocks) injected only when spawning that slot.
  - Add inspection and offline validation subcommands:
    - `pdk workflow list [--json]`
    - `pdk workflow get <name> [--slot <slot>] [--json]`
    - `pdk workflow validate [<name>] [--json]` (verifies syntax, required header fields, valid `default_mode`, valid slot identifiers, that every `slot_<slot>` references an existing role in the resolved role sources via `--roles-dir` / `DefaultRoleSources`, and that every `## for: <slot>` heading references a declared slot).
- **Run / Work Item / Attempt Identity & Lineage**:
  - Extend `pdk spawn` with `--run <id>`, `--wi <id>`, `--ref <ref>`, `--parent-run <id>`, and `--mode fleet|swarm`.
  - Enforce strict identifier syntax offline: `run_id`, `wi_id`, `attempt_id`, `parent_run`, `workflow`, and `slot` must match `^[a-z0-9][a-z0-9._-]{0,63}$` (rejecting leading `.`, `/`, whitespace, and control characters to keep Phase 2 file-per-event ledgers safe). `ref` accepts arbitrary non-empty strings up to 256 bytes with no ASCII control characters (including newlines and NUL).
  - Enforce flag dependencies offline: `--wi`, `--ref`, `--parent-run`, and `--mode` require an active run (`--run` or `--workflow`); otherwise fail fast. `--mode swarm` and `default_mode = "swarm"` are accepted and recorded as metadata in Phase 1 (Swarm-specific runtime mechanics remain out of scope). When `--workflow` is given without `--run`, auto-generate a new `run_id` (`run-<unix-hex>-<rand-hex>` using `crypto/rand`, conforming to the identifier regex and collision-safe under parallel spawns; callers pass the returned `run_id` via `--run` to correlate subsequent spawns in the same run). Whenever `run_id` is active, auto-generate a unique `attempt_id` (`att-<unix-hex>-<rand-hex>`) per spawn.
  - Extend `state.json` metadata backward-compatibly (existing `{role, purpose}` files load cleanly, and `pdk role set` updates only `role`/`purpose` while preserving existing identity/lineage fields without erasing them) to record `workflow`, `slot`, `run_id`, `wi_id`, `attempt_id`, `parent_run`, `ref`, `mode`, and the target pane's `terminal_id` (captured from `herdr api snapshot` at spawn time) as a liveness/reuse anchor.
  - Surface active identity fields in `SpawnResult` (JSON/text), support filtering in `pdk list` (`--run <id>` in Stage 2; `--workflow <name>` in Stage 3; excluding stale entries whose recorded `terminal_id` mismatches or is absent from the live snapshot), and expose child self-inspection via `pdk context [--state-file <path>] [--json]` (resolving the calling pane's recorded identity from `$HERDR_PANE_ID` + `state.json`, honoring `PADDOCK_STATE_FILE` via `DefaultStatePath()`, verifying `terminal_id` against the live snapshot under `HERDR_ENV=1`, and failing closed on stale/untracked entries with the consulted state path in the error message).
- **Workflow-Aware `pdk spawn` Composition**:
  - Support `pdk spawn --workflow <name> [--slot <slot>]`:
    - If both `--role` and `--slot` are omitted, fail fast.
    - If `--slot` is given without `--workflow`, fail fast.
    - If `--slot` is given and `--role` is omitted, resolve `--role` from the workflow's slot binding; if both are given and disagree, fail fast.
    - If `--workflow` and `--role` are given without `--slot`: match against slot bindings; if exactly 1 slot matches, select it; if >=2 slots bind the same role, fail fast and require explicit `--slot` (avoiding silent guardrail omission); if 0 slots match, inject only the shared workflow section.
  - Compose prompts deterministically for Herdr-native agents: `Role instructions` -> `Workflow context (shared + slot section)` -> `--task`. When `--workflow` resolves to non-empty workflow context, deliver the composed prompt even if `--task` is omitted.
  - Fail fast at config resolution when `--workflow` resolves to non-empty workflow context for non-native (`herdr-pane-run`: `pig`, `octet`) kinds (leaving existing `--task` behavior untouched for backward compatibility).
  - Keep offline `--dry-run` fully functional (previewing resolved role/slot, placeholder/preview IDs explicitly noted as non-persisted, and planned commands without `HERDR_ENV=1`).
- **Starter Workflow, Docs & Skill Sync**:
  - Ship a starter workflow definition under `.paddock/workflows/` distilled from [docs/workflow/team-development.md](../workflow/team-development.md), and sync `README.md`, `AGENTS.md`, the built-in `paddock` skill, and [docs/ROADMAP.md](../ROADMAP.md).

# Non-Goals (Out of Scope)

- **Workflow Execution Engine (Graph Runner / Script Replay)**: `paddock` will not embed a state-machine runner, JS/TS runtime, background daemon, or SQLite database to drive agent turns, parse LLM output, or auto-retry. Future engine drivers (if ever built) sit *above* the four external pillars as optional clients.
- **Shared Event Ledger, Review Gate Enforcement & Project Memory (Phase 2)**: Recording `reviewer` PASS/FAIL verdicts bound to commit SHAs, enforcing join gates, and persisting deferred nits/decisions belong to a follow-on Design Doc built on the identity keys introduced here.
- **External Guardrail Evaluator (`pdk guard`) & Capability Enforcement (Phase 2)**: Thin CLI hook adapters, per-kind capability tables, and git/OS enforcement belong to Phase 2.
- **Structured Report Protocol (`pdk report`) & Agent Inbox (`pdk inbox`) (Phase 3)**: Cross-harness completion/failure reporting, pull-based messaging, and exception monitoring (`paddock-check`) belong to Phase 3.
- **Swarm Mode Runtime Mechanics**: Peer-to-peer messaging, push delivery, consensus/voting, and budget enforcement are deferred until manual Swarm dogfooding surfaces concrete requirements. Phase 1 preserves only the structural invariants (`parent_run`, optional `ref`, `mode`).
- **Built-in Ticket Management**: `paddock` will not create, mirror, or synchronize external issue trackers. External trackers remain the source of truth via optional opaque `ref`.
- **Pane-Level Parent Tracking (`parent_pane` / `parent_agent`)**: This design tracks run-level lineage (`parent_run`); pane-level tree tracking and mechanical naming remain in [docs/ROADMAP.md](../ROADMAP.md#independent-candidates-not-yet-scheduled).
- **Adversarial Threat Model**: Guardrails and identity resolution are designed to prevent accidental drift and skipped checks, not malicious spoofing by untrusted agents. Recorded identity fields are for correlation and observability only—never as an authorization boundary.
- **Garbage-Collecting Stale `state.json` Entries & Changing Existing `pdk close` / `pdk list` Role Matching**: While `terminal_id` anchoring prevents `pdk context` and `pdk list --run` from returning stale identity fields, pruning orphaned `state.json` entries (after manual pane closure or Herdr restart) and extending anchor checks to existing `pdk close` / `pdk list` role display remain out of scope here.
- **Changing Existing Non-Native `--task` Behavior**: Today, passing `--task` to `pig` / `octet` fails post-launch in `submitInitialTask` and is ignored in `--dry-run`; changing that existing contract is out of scope here.
- **Declarative Launch Layouts & Role TOML Workflow Fields**: Tab/pane layout templates remain separate, and Role TOML files remain strictly workflow-agnostic.

# Overview

Phase 1 adds three cohesive boundaries on top of existing role, spawn, and state primitives:

1. **Workflow Loader & Validator**: Discovers `.paddock/workflows/*.md` -> `~/.config/paddock/workflows/*.md`, parses flat frontmatter and `## for: <slot>` Markdown sections using Go stdlib only, and validates syntax and slot-to-role bindings offline.
2. **Run Identity & Lineage Resolver**: Validates identifier syntax and flag dependencies, auto-generates `run_id` (when needed) and `attempt_id`, persists identity backward-compatibly in `state.json` (preserving fields across `pdk role set`), and resolves the calling pane's identity via `$HERDR_PANE_ID` (`pdk context`).
3. **Workflow-Aware Spawn Composer**: Integrates slot-to-role resolution, deterministic prompt composition (`Role` -> `Workflow` -> `Task`), fail-fast non-native workflow guards, and offline `--dry-run` preview into `pdk spawn`, while leaving non-workflow `pdk spawn --role ...` 100% backward-compatible.

## Map of Changes

### Boundaries and Delta (Static)

#### Before

```mermaid
flowchart TD
    RoleFiles["Layered Role TOMLs (.paddock/roles -> ~/.config/paddock/roles)"] --> RoleLoader["Role Loader"]
    CLI["CLI Parser (pdk spawn --role --task ...)"] --> SpawnCfg["Spawn Config Resolver"]
    RoleLoader --> SpawnCfg
    SpawnCfg --> Prompt["Prompt Composer (Role instructions + --task)"]
    SpawnCfg --> Launcher["Herdr / wt Launcher"]
    Prompt --> Launcher
    Launcher --> State["state.json (pane/agent -> role, purpose)"]
    State --> List["pdk list (workspace, worktree, role, kind)"]
```

#### After

```mermaid
flowchart TD
    RoleFiles["Layered Role TOMLs (workflow-agnostic)"] --> RoleLoader["Role Loader"]
    WfFiles["Layered Workflow Docs (.paddock/workflows -> ~/.config/paddock/workflows)"] --> WfLoader["Workflow Loader & Validator"]
    RoleLoader --> WfLoader
    WfLoader --> WfCLI["pdk workflow list | get | validate"]

    CLI["CLI Parser (pdk spawn + --workflow --slot --run --wi --ref --parent-run --mode)"] --> SpawnCfg["Spawn Config & Slot Resolver"]
    RoleLoader --> SpawnCfg
    WfLoader --> SpawnCfg
    SpawnCfg --> Identity["Run Identity & Lineage Resolver (validated IDs)"]
    SpawnCfg --> Prompt["Prompt Composer (Role -> Workflow shared/slot -> --task)"]
    Identity --> Launcher["Herdr / wt Launcher"]
    Prompt --> Launcher
    Launcher --> State["state.json (backward-compatible + run/wi/attempt/lineage; preserved on role set)"]
    State --> List["pdk list (+ --run, --workflow filters, terminal_id-verified)"]
    State --> Context["pdk context (HERDR_PANE_ID + state.json, terminal_id-verified)"]
```

### Data Flow (Dynamic)

```mermaid
sequenceDiagram
    participant Caller as Caller (Human / Commander)
    participant Wf as Workflow Loader & Slot Resolver
    participant Id as Run Identity Resolver
    participant Spawn as Spawn Composer & Launcher
    participant State as state.json
    participant Child as Child Agent Process (Herdr Pane)

    Caller->>Spawn: pdk spawn --workflow issue-to-pr --slot reviewer --run run-abc --wi wi-1 --task "..."
    Spawn->>Wf: Load workflow & resolve slot/role binding
    alt Unknown workflow, invalid syntax, missing role, role/slot mismatch, or ambiguous slot
        Wf-->>Caller: Error (fail-fast, no side effects)
    else Valid Workflow & Resolved RoleSpec
        Wf-->>Spawn: RoleSpec + shared/slot workflow sections + default_mode
        Spawn->>Id: Validate ID syntax/deps, generate attempt_id
        alt Invalid ID format, invalid mode, or non-native kind with workflow context
            Id-->>Caller: Error (fail-fast, no side effects)
        else Valid Resolved Spawn
            alt --dry-run
                Spawn-->>Caller: SpawnResult (dry_run=true, preview IDs, planned_commands)
            else Live execution (HERDR_ENV=1)
                Spawn->>Child: Launch agent & deliver composed prompt (Role -> Workflow -> Task)
                Spawn->>State: Atomically record pane/agent metadata (role, purpose, workflow, slot, run_id, wi_id, attempt_id, parent_run, ref, mode, terminal_id)
                Spawn-->>Caller: SpawnResult (pane, agent, role, workflow, slot, run_id, wi_id, attempt_id, mode)
                Child->>State: pdk context --json (resolves identity via HERDR_PANE_ID, verifies terminal_id)
            end
        end
    end
```

# Detailed Design

## Key Design Decisions and Trade-offs

| Topic | Decision | Scenario Considered | Revisit Trigger |
| :--- | :--- | :--- | :--- |
| Execution model (Engine vs External Foundation) | Do not embed a graph execution engine or JS/TS replay runtime in `paddock`. Keep the LLM in the driver's seat and build four external pillars ([docs/ROADMAP.md](../ROADMAP.md)) beneath thin Workflow Definitions. | In-process engines assume direct SDK control over a single runtime. For heterogeneous external CLIs under Go stdlib-only constraints, an engine conflicts with LLM-driven judgment and forces per-CLI output parsing. Building the four external pillars keeps `paddock` lightweight while still permitting external engine drivers later. | If recurring deterministic pipelines prove too costly for an LLM Commander after Phases 1–3 land. |
| Workflow definition format | Use Markdown with flat `+++`-delimited frontmatter (`.paddock/workflows/<name>.md`), flat `slot_<name> = "<role>"` bindings, and `## for: <slot>` Markdown sections (ignoring fenced code blocks). | Workflow guidance is primarily prose for LLMs; pure JSON hurts authoring ergonomics, while adding nested tables/arrays-of-tables to the hand-written stdlib TOML parser adds significant maintenance cost. Flat frontmatter + Markdown stays minimal and readable. | If Phase 2 gate/capability declarations require deeply nested schemas that warrant a companion structured manifest. |
| Role-to-Workflow decoupling | Workflows reference roles by name via slot bindings; Role TOMLs never reference workflows or workflow-specific rules. | Embedding workflow rules in Role TOMLs breaks reuse of generic roles (`coder`, `reviewer`, `coordinator`) across projects and workflows. | None expected; decoupling is a core architectural invariant. |
| Ticket tracking boundary | Keep ticket management strictly external. Store only an optional opaque `ref` string on runs; never sync or mutate external trackers from `paddock`. | Teams use different trackers (GitHub Issues, Linear, local markdown), and exploratory runs have no ticket at all. Mirroring tickets creates dual sources of truth. | If a dedicated external tracker adapter layer is introduced outside `paddock` core. |
| Identifier granularity & strict syntax | Separate work granularity (`run_id`, optional `wi_id`) from per-spawn execution (`attempt_id`), add optional `parent_run` and `mode` (`fleet` \| `swarm`), and restrict IDs to `^[a-z0-9][a-z0-9._-]{0,63}$` (`ref` allows up to 256 bytes without control chars). | Without `attempt_id`, retries collide in Phase 2/3 ledgers. Accepting leading `.`, `/`, or newlines in Phase 1 would cause path traversal or breaking schema changes when Phase 2 introduces 1-file-per-event ledgers keyed by `run_id`. | If Phase 2 ledger implementation requires additional correlation keys (e.g., `node_id`) or wider ID character sets. |
| Child identity resolution (`$HERDR_PANE_ID` + `state.json` + `terminal_id` anchor) | Resolve child identity from `state.json` using Herdr's built-in `$HERDR_PANE_ID` (`pdk context [--state-file <path>] [--json]`, honoring `PADDOCK_STATE_FILE` via `DefaultStatePath()`) instead of injecting `PADDOCK_*` env vars at spawn time. Record the pane's `terminal_id` at spawn time and fail closed when the live snapshot's `terminal_id` mismatches or is absent. Keeping `--state-file` aligned between parent and child is the caller's responsibility; `--parent-run` is always explicit. | `herdr agent start` launches inside an existing interactive shell pane and has no `--env` flag, so caller env vars cannot reliably reach native agents. Using `$HERDR_PANE_ID` + `state.json` works uniformly across all 7 native and non-native kinds and structurally eliminates stale env inheritance on nested spawns. Recording `terminal_id` prevents returning stale identity if Herdr reuses a pane ID after manual close or restart; naming the consulted state path on `untracked` errors makes custom `--state-file` mismatches immediately obvious. | If `paddock` needs to run child agents outside Herdr, if `herdr` exposes `terminal_id` via env or a cheaper single-pane query, if `terminal_id` proves unstable across `herdr agent start`, or if snapshot latency becomes material for high-frequency Phase 2 `pdk guard` hooks. |
| Fleet vs Swarm coexistence boundary | Treat Fleet (convergence) and Swarm (divergence) as modes on the same identity foundation, modeling Swarm as a bounded nested sub-run (`parent_run`) inside a Fleet. Accept and record `mode = "swarm"` as metadata in Phase 1 while deferring Swarm runtime mechanics. | Mixing ungated Swarm outputs directly into Fleet gates undermines guardrails and leaks context across fresh-context boundaries. Deferring Swarm mechanics avoids speculative design while preserving `parent_run`, optional `ref`, and `mode` keeps the door open cheaply. | After running 2–3 manual Swarm dogfooding experiments (`1 question = N agents`) using `pdk spawn` and Phase 2/3 primitives. |
| Non-native kinds (`pig` / `octet`) with `--workflow` | Fail fast at config resolution when `--workflow` resolves to non-empty workflow context for non-native kinds; leave existing `--task` post-launch error and `--dry-run` behavior unchanged for backward compatibility. | Silently dropping workflow instructions on `pig`/`octet` misleads callers into believing guardrails were injected, while altering existing `--task --dry-run` exit codes would break existing expectations outside this scope. | When `herdr` adds native prompt delivery for `pig`/`octet` or a separate change unifies `--task` fail-fast validation. |
| Threat model | Fix the threat model explicitly to **accidental drift prevention** (forgotten steps, misrouting, stale verdicts), not adversarial spoofing by untrusted agents. | Under `$HERDR_PANE_ID` + `state.json` resolution, any same-UID process can spoof `HERDR_PANE_ID` to read or act as another pane's identity (and sidestep the `pdk close` self-pane guard), edit `state.json` directly or via `pdk role set`, redirect `PADDOCK_STATE_FILE` / `--state-file` to a fabricated state, or pass forged identity flags (`--run`, `--wi`, `--ref`, `--parent-run`, `--mode`) that are recorded as caller-asserted without verification. Defending against these requires process/credential isolation and a privileged server, contradicting `paddock`'s lightweight CLI design. | If `paddock` is ever used to run untrusted third-party agents against privileged production environments. |

## Stages of Change

Each Stage is an independently verifiable outcome unit intended to map 1:1 to a future GitHub Issue and OpenSpec Change (`docs/workflow/team-development.md`).

- **Stage 1: Layered Workflow Schema, Loader & Inspection CLI (`pdk workflow`)**
  - **Outcome**: Users and orchestrators can author layered workflow definitions (`.paddock/workflows/*.md` -> `~/.config/paddock/workflows/*.md`, with `--workflows-dir` / `PADDOCK_WORKFLOWS_DIR` overrides), inspect them via `pdk workflow list [--json]` and `pdk workflow get <name> [--slot <slot>] [--json]`, and validate syntax, slot declarations, fenced code blocks, and role references offline via `pdk workflow validate [<name>] [--json]`.
  - **How to verify**:
    - Placing a valid workflow in `.paddock/workflows/sample.md` and a same-named file in `~/.config/paddock/workflows/sample.md` causes `pdk workflow list --json` to show the project-scoped definition overriding the global one.
    - `pdk workflow get sample --slot reviewer` outputs the resolved role name and only the shared + `## for: reviewer` sections (ignoring `## for:` inside fenced code blocks).
    - `pdk workflow validate` exits `0` on valid definitions and exits non-zero with an actionable error when a slot references a missing role, a `## for: <slot>` heading names an undeclared slot, `default_mode` is invalid, or required header fields are missing.
    - `mise run ci` passes with offline unit tests covering parsing, precedence, slot filtering, and validation errors.
  - **Dependencies**: None.

- **Stage 2: Run / Work Item / Attempt Identity, Lineage Persistence & `pdk list --run`**
  - **Outcome**: `pdk spawn` accepts validated identity flags (`--run`, `--wi`, `--ref`, `--parent-run`, `--mode`), auto-generates a unique `attempt_id` per spawn when `run_id` is active, records the target pane's `terminal_id` (from `herdr api snapshot` after pane creation) as an identity anchor alongside identity fields (also reserving optional `workflow` and `slot` JSON fields so Stage 4 can proceed in parallel with Stage 3) in `state.json` (backward-compatibly, with `pdk role set` preserving existing identity fields), surfaces identity fields in `SpawnResult`, and supports filtering via `pdk list --run <id>`.
  - **How to verify**:
    - Loading an existing `state.json` containing only `{role, purpose}` succeeds without error, and running `pdk role set` on a pane with recorded `run_id`/`attempt_id` updates `role`/`purpose` without erasing identity fields.
    - `pdk spawn --role inspector --run run-1 --wi wi-1 --ref "gh:org/repo#12" --parent-run run-0 --mode fleet --dry-run --json` exits `0`, emits `run_id`, `wi_id`, preview `attempt_id`, `parent_run`, `ref`, and `mode`, records no anchor, and does not invoke `herdr` or mutate `state.json`.
    - Invalid ID characters (e.g., `--run ../escape`, newlines in `--ref`), invalid `--mode`, or orphan flags (`--wi wi-1` without `--run`) fail fast offline with non-zero exit codes.
    - Offline unit tests with snapshot + state fixtures verify that `pdk list --run run-1 --agents-only` returns matching live panes and excludes entries whose recorded `terminal_id` differs from the live pane's `terminal_id` (pane ID reuse) or whose pane is absent from the snapshot.
    - `mise run ci` passes cleanly.
  - **Dependencies**: None (can run in parallel with Stage 1 once flag and JSON field names are locked).

- **Stage 3: Workflow-Aware `pdk spawn` Composition, Slot Resolution & `pdk list --workflow`**
  - **Outcome**: `pdk spawn --workflow <name> [--slot <slot>]` resolves roles from slot bindings, auto-generates `run_id` when omitted, composes prompts deterministically (`Role` -> `Workflow` -> `Task`, delivering workflow context even when `--task` is omitted), fails fast on missing/mismatched/ambiguous slots and non-native kind workflow prompts, and adds `pdk list --workflow <name>` filtering.
  - **How to verify**:
    - `pdk spawn --workflow <name> --slot <slot> --task "..." --dry-run --json` resolves the bound role, emits preview `run_id` and `attempt_id`, and displays the composed prompt order and planned launch command.
    - `pdk spawn --workflow <name> --slot <slot> --dry-run --json` (without `--task`) still includes the composed `Role` -> `Workflow` prompt in the planned command when workflow context is non-empty, and `pdk spawn --workflow <name> --role <unbound-role> --dry-run --json` (0 matching slots) injects only the shared workflow section.
    - Omitting both `--role` and `--slot`, passing `--slot` without `--workflow`, combining `--slot` with a conflicting `--role`, passing `--role` when >=2 slots bind that same role (ambiguous), or passing a `--workflow` with non-empty workflow context to `pig`/`octet` all fail fast offline with non-zero exit codes.
    - `pdk list --workflow <name>` filters strictly to panes/agents spawned under `<name>` (verified via unit tests with fixtures).
    - `mise run ci` passes cleanly.
  - **Dependencies**: Depends on Stage 1 and Stage 2.

- **Stage 4: Pane Self-Context Lookup (`pdk context`)**
  - **Outcome**: Child agents and future hook adapters can query their own recorded identity via `pdk context [--state-file <path>] [--json]` (resolved from `$HERDR_PANE_ID` + `state.json`, honoring `PADDOCK_STATE_FILE` via `DefaultStatePath()`, verified against the live snapshot's `terminal_id` under `HERDR_ENV=1`, and failing closed with the consulted state path when `HERDR_ENV != 1`, `HERDR_PANE_ID` is unset/untracked, or the recorded `terminal_id` anchor is stale).
  - **How to verify**:
    - Offline unit tests verify that `pdk context --json --state-file <tmp>` returns the exact identity (`pane_id`, `role`, `purpose`, `workflow`, `slot`, `run_id`, `wi_id`, `attempt_id`, `parent_run`, `ref`, `mode`) for a given `HERDR_PANE_ID` when `terminal_id` matches the snapshot fixture, honors `PADDOCK_STATE_FILE` when `--state-file` is omitted, exits non-zero naming the consulted state path when `HERDR_PANE_ID` is empty or untracked, exits non-zero when `HERDR_ENV != 1`, and exits non-zero with a stale-identity error (emitting no identity fields) when `terminal_id` mismatches or is missing on an identity-bearing entry.
    - `mise run ci` passes cleanly.
  - **Dependencies**: Depends on Stage 2 (can run in parallel with Stage 3 because Stage 2 reserves optional `workflow` and `slot` fields in `state.json`).

- **Stage 5: Starter Workflow Definition, Docs & Skill Sync, and Live Verification**
  - **Outcome**: A validated starter workflow definition distilled from [docs/workflow/team-development.md](../workflow/team-development.md) is shipped at `.paddock/workflows/issue-to-pr.md` (keeping `docs/workflow/team-development.md` as the human overview referencing it), `README.md`, `AGENTS.md`, the built-in `paddock` skill, and [docs/ROADMAP.md](../ROADMAP.md) are synced with all Phase 1 commands, and the full workflow + identity lifecycle is verified end-to-end under live `HERDR_ENV=1`.
  - **How to verify**:
    - `pdk workflow validate` exits `0` on `.paddock/workflows/issue-to-pr.md`.
    - `README.md`, `AGENTS.md`, `docs/ROADMAP.md`, and `pdk skill print` document `pdk workflow`, `pdk context`, `pdk spawn --workflow/--slot/--run/--wi/--ref/--parent-run/--mode`, and `pdk list --run/--workflow`.
    - Under live `HERDR_ENV=1` (using the default state path or a shared `PADDOCK_STATE_FILE`), spawning a native agent with `--workflow` and `--slot` delivers the composed prompt, confirms `terminal_id` is unchanged before and after `herdr agent start`, persists full workflow/identity metadata + `terminal_id` in `state.json`, returns matching `run_id` / `attempt_id` / `workflow` / `slot` when `pdk context --json` is executed inside that spawned child pane, filters correctly in `pdk list --run` and `pdk list --workflow`, and closes cleanly via `pdk close`.
    - `mise run ci` passes cleanly.
  - **Dependencies**: Depends on Stage 3 and Stage 4.
