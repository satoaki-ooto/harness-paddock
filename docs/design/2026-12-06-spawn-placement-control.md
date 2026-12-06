# Design Doc: `pdk spawn` Placement Control Primitives

## Background

`harness-paddock` (`pdk` / `pdkctl`) is an orchestration CLI that manages and launches role-assigned coding agents across Herdr panes and `worktrunk` (`wt`) worktrees.

Today, `pdk spawn` supports only two hard-coded placement behaviors:
- Without `--branch`: always splits the current pane to the right (`herdr pane split --current --direction right --cwd <caller CWD>`).
- With `--branch`: if a Herdr workspace already exists for the target worktree, splits the first pane of its active tab (falling back to any pane in that workspace if the active tab has none) to the right; otherwise opens a new workspace via `herdr worktree open`.

During multi-hop or parallel orchestration (for example, placing `planner` and `tech-lead` side by side in a single tab, giving each `coder` its own tab with a `reviewer` split to the right, or isolating `researcher` sessions in separate tabs), splitting only the current pane quickly crowds a single tab and degrades readability for both humans and agents. Workarounds currently rely on invoking `herdr tab create` manually outside `pdk`, leaving orchestrators (Commanders) and future launch-layout tooling without a consistent placement primitive.

## Goal

Introduce conflict-free placement primitives to `pdk spawn`—splitting the current pane, creating a new tab, splitting inside an existing tab, and choosing split direction—so both humans and agents can arrange panes and tabs predictably in a single command.

## Expected Impact

- Eliminates overcrowded single-tab layouts during parallel and multi-hop orchestration by letting callers organize agents by tab and split direction.
- Prevents unintended tab proliferation and cross-workspace misplacement structurally by failing fast on invalid flag combinations, missing tabs, and ambiguous tab labels.
- Surfaces `tab_id` (and `tab_label` when set) directly in `pdk spawn` output so a parent agent can chain "create a new tab -> split a companion agent to the right in that same tab" without extra lookups.
- Keeps placement out of Role TOML definitions, establishing a clean primitive layer for future declarative agent launch layouts (pre-allocated tab/pane topology) and mechanical naming conventions.

## Goals (In Scope)

- Add placement primitive flags to `pdk spawn`:
  - `--target pane|tab` (default: `pane`)
  - `--tab <tab-id|label>` (split inside an existing tab in the current workspace)
  - `--tab-label <text>` (display label when creating a new tab via `--target tab`; when omitted, `--label` is not passed and Herdr's default label is used)
  - `--direction right|down` (default: `right`)
- Introduce an offline, fail-fast validation boundary for placement flag values, inter-flag conflicts, and `--branch` exclusivity:
  - Reject unknown `--target` or `--direction` values, and reject empty `--tab ""` or `--tab-label ""` when explicitly provided.
  - Reject combining `--branch` with any explicit placement flag (`--target`, `--tab`, `--tab-label`, `--direction`).
  - Reject conflicting combinations: `--target tab` with `--tab`, `--target tab` with an explicit `--direction`, and `--tab-label` without `--target tab`. (`--target pane` with `--tab` is valid because `--tab` splits a pane inside that tab.)
- Resolve the current workspace strictly from `HERDR_WORKSPACE_ID` (verified exported by Herdr when `HERDR_ENV=1`); fail fast with an actionable error if `HERDR_WORKSPACE_ID` is unset or empty when executing `new-tab` or `existing-tab` placement.
- Implement fail-fast existing-tab resolution (`--tab <tab-id|label>`) scoped to `HERDR_WORKSPACE_ID`:
  - Match exact `tab_id` first, then exact `label`; fail fast on 0 matches or >=2 label matches (prompting the caller to use `tab_id`).
  - Select the split anchor pane within the matched tab: the pane marked `focused` in the Herdr snapshot if it belongs to the matched tab, otherwise the first pane in snapshot order for that tab (failing fast if the tab has 0 panes).
  - Pass `--cwd <caller CWD>` and `--direction right|down` to `herdr pane split --pane <base_pane_id> --no-focus`.
- Implement new-tab creation (`--target tab`) via `herdr tab create --workspace <HERDR_WORKSPACE_ID> --cwd <caller CWD> [--label <text>] --no-focus`, extracting `workspace_id`, `tab_id`, `tab_label`, and `root_pane` from the response.
- Preserve the offline `--dry-run` contract (no `HERDR_ENV=1` or live `herdr api snapshot` required), emitting planned commands with placeholders for live IDs across all placement modes.
- Extend `SpawnResult` to include `tab_label` (when set) in JSON output, and include `tab=<tab_id>` (plus `tab_label=<label>` when set) in text output.
- Sync documentation, built-in skills, and move `docs/ROADMAP.md` #1 to Completed once implemented (`#7` is already recorded in `docs/ROADMAP.md`).

## Non-Goals (Out of Scope)

- **Role TOML placement defaults (e.g., `default_target`)**: The same role may need either a dedicated tab or a right-split inside an existing tab depending on the workflow topology; keeping roles free of layout hints preserves role reusability and avoids dual sources of truth.
- **Declarative agent launch layouts and pre-allocated tab/pane topology**: Defining a team's tabs/panes up front in a config file and launching/tracking agents into them belongs in a separate Design Doc built on top of these `pdk spawn` primitives (captured in `docs/ROADMAP.md` #7).
- **Mechanical / random naming conventions for agents or tabs**: Short role prefixes and random suffixes (e.g., `plan-t-XXXXXX`) belong to `docs/ROADMAP.md` #2; this design limits tab naming to optional `--tab-label` or Herdr defaults.
- **Combining `--branch` (worktree mode) with placement flags**: Kept strictly mutually exclusive initially so agents do not have to reason about whether a target worktree workspace already exists; can be relaxed backward-compatibly later.
- **Tab-granular `state.json` or `pdk close`**: Keeping `state.json` DRY and pane-granular avoids duplicating live Herdr tab metadata (`tab.label` can change via `herdr tab rename`), and closing the last pane in a dedicated tab already closes the tab in Herdr.
- **Focus (`--focus`) and split-ratio (`--ratio`) controls**: Keep the existing `--no-focus` default and avoid adding extra flags until a concrete need arises.

## Overview

Placement control is separated into three component boundaries:

1. **Placement Validator (Input Contract & Exclusivity)**: During spawn request resolution, validates flag values, inter-flag conflicts, and `--branch` exclusivity offline and fail-fast, producing a normalized placement plan (`current-pane`, `new-tab`, `existing-tab`, or `worktree`).
2. **Target Pane Resolver (Placement Execution & Tab Resolution)**: Executes Herdr control commands according to the normalized plan to obtain the target pane and its `workspace_id` / `tab_id` / `tab_label`. For `existing-tab`, a dedicated Tab Resolver queries only the current workspace snapshot and fails fast on missing, ambiguous, or empty-pane tabs, anchoring the split on the focused pane in that tab or the first pane in snapshot order.
3. **Dry-Run Planner & Result Formatter (Preview & Output Contract)**: `--dry-run` renders planned commands offline from the normalized placement plan without hitting live snapshots, while live execution returns `tab_id` (and `tab_label` when set) in both JSON and text output so callers can immediately pass `tab_id` to a subsequent `--tab` invocation.

## Map of Changes

### Boundaries and Delta (Static)

#### Before

```mermaid
flowchart TD
    CLI["CLI Parser (role, branch, kind, model, effort, extra args)"] --> Config["Spawn Config Resolver"]
    Config --> DryRun["Offline Dry-Run Planner (branch or current right-split)"]
    Config --> Target["Target Pane Resolver (branch vs current right-split)"]
    Target --> WorktreePath["Worktree Path (wt switch -> existing ws right-split or worktree open)"]
    Target --> SplitPath["Current Pane Split (fixed direction: right)"]
    WorktreePath --> Launcher["Herdr Launcher (agent start / pane run)"]
    SplitPath --> Launcher
    Launcher --> State["Pane-Granular State & Output (workspace, pane, agent)"]
```

#### After

```mermaid
flowchart TD
    CLI["CLI Parser (+ target, tab, tab-label, direction)"] --> Config["Spawn Config Resolver"]
    Config --> PlacementVal["Placement Validator (fail-fast: values, conflicts, branch exclusivity)"]
    PlacementVal --> DryRun["Offline Dry-Run Planner (branch / current-pane / new-tab / existing-tab)"]
    PlacementVal --> Target["Target Pane Resolver"]
    Target --> WorktreePath["Worktree Path (unchanged; exclusive with placement flags)"]
    Target --> CurrentSplit["Current Pane Split (direction: right or down)"]
    Target --> NewTab["New Tab Creator (herdr tab create, optional --label)"]
    Target --> TabResolver["Existing Tab Resolver (current ws only, fail-fast ID/label, anchor: focused pane in tab or first in snapshot order)"]
    TabResolver --> TabSplit["Target Tab Pane Split (direction: right or down)"]
    WorktreePath --> Launcher["Herdr Launcher (agent start / pane run)"]
    CurrentSplit --> Launcher
    NewTab --> Launcher
    TabSplit --> Launcher
    Launcher --> State["Pane-Granular State (unchanged) & Output (+ tab_id, tab_label)"]
```

### Data Flow (Dynamic)

```mermaid
sequenceDiagram
    participant Caller as Caller (Human / Orchestrator)
    participant Validator as Placement Validator
    participant DryRun as Offline Dry-Run Planner
    participant Resolver as Target Pane Resolver
    participant Snap as Herdr Snapshot & Tab Resolver
    participant Herdr as Herdr Control CLI

    Caller->>Validator: pdk spawn (role, branch, target, tab, tab-label, direction)
    alt Invalid value, flag conflict, or --branch with placement flag
        Validator-->>Caller: Error (fail-fast, no side effects)
    else Valid Placement Plan
        alt --dry-run
            Validator->>DryRun: Build planned commands offline (placeholders for live IDs)
            DryRun-->>Caller: SpawnResult (dry_run=true, planned_commands)
        else Live execution
            alt HERDR_ENV != 1
                Validator-->>Caller: Error (requires HERDR_ENV=1)
            else HERDR_ENV == 1
                Validator->>Resolver: Execute normalized placement plan
                alt Mode: current-pane
                    Resolver->>Herdr: herdr pane split --current --direction right|down --cwd CWD --no-focus
                    Herdr-->>Caller: SpawnResult (workspace, tab_id, pane_id, agent)
                else Mode: new-tab (--target tab)
                    alt HERDR_WORKSPACE_ID unset or empty
                        Resolver-->>Caller: Error (fail-fast: missing HERDR_WORKSPACE_ID)
                    else HERDR_WORKSPACE_ID present
                        Resolver->>Herdr: herdr tab create --workspace HERDR_WORKSPACE_ID --cwd CWD [--label ...] --no-focus
                        Herdr-->>Caller: SpawnResult (workspace, tab_id, tab_label, pane_id, agent)
                    end
                else Mode: existing-tab (--tab id|label)
                    alt HERDR_WORKSPACE_ID unset or empty
                        Resolver-->>Caller: Error (fail-fast: missing HERDR_WORKSPACE_ID)
                    else HERDR_WORKSPACE_ID present
                        Resolver->>Snap: Fetch snapshot & match within HERDR_WORKSPACE_ID (ID -> label)
                        alt 0 matches, >=2 label matches, or 0 panes in tab
                            Snap-->>Caller: Error (fail-fast, prompt tab_id on label ambiguity)
                        else Unique tab & base pane (focused pane in tab, else first in snapshot order)
                            Resolver->>Herdr: herdr pane split --pane base_pane_id --direction right|down --cwd CWD --no-focus
                            Herdr-->>Caller: SpawnResult (workspace, tab_id, tab_label, pane_id, agent)
                        end
                    end
                else Mode: worktree (--branch)
                    Resolver->>Herdr: Existing worktree flow (unchanged)
                    Herdr-->>Caller: SpawnResult (workspace, tab_id, pane_id, agent)
                end
            end
        end
    end
```

## Detailed Design

### Key Design Decisions and Trade-offs

| Topic | Decision | Scenario Considered | Revisit Trigger |
| :--- | :--- | :--- | :--- |
| CLI placement interface (new tab vs existing tab) | Split into four explicit flags: `--target pane\|tab` (default `pane`), `--tab <tab-id\|label>` (split inside existing tab), `--tab-label <text>` (label for new tab), and `--direction right\|down` (default `right`). Fail fast on conflicts (`--target tab` + `--tab`, `--target tab` + explicit `--direction`, `--tab-label` without `--target tab`). | Overloading `--tab` for both new-tab naming and existing-tab lookup creates ambiguity (unintended tab creation vs missing-tab errors). Meanwhile, real workflows (`planner` + `tech-lead` in one tab; `coder` + `reviewer` right-split) require existing-tab splitting, so separating the flags eliminates collision. | If declarative launch layouts become the primary interface and warrant consolidating CLI placement flags. |
| Scope boundary (primitives vs declarative launch layout) | Scope this design strictly to `pdk spawn` placement primitives; defer declarative launch-layout definitions (pre-allocated tabs/panes) and mechanical naming (`ROADMAP.md` #2) to separate Design Docs. | Combining schema design, mechanical naming, and partial-failure rollback into one doc would delay fixing immediate single-tab crowding. Shipping clean primitives first lets real usage inform the higher-level layout schema. | Once placement primitives are in regular use and recurring multi-agent topologies need declarative pre-allocation. |
| Role TOML placement defaults | Do not add `default_target` or other placement fields to Role TOML (Non-Goal). | The same role is used in different layouts depending on context (e.g., `tech-lead` in its own tab vs right-split next to `planner`). Putting layout defaults in Role TOML forces callers to override hidden defaults and duplicates responsibility with future launch-layout definitions. | If manual ad-hoc CLI invocations repeatedly suffer from specifying `--target tab` for specific roles and declarative layouts do not cover the gap. |
| `--branch` (worktree mode) vs placement flags | Keep `--branch` strictly mutually exclusive with explicit placement flags (`--target`, `--tab`, `--tab-label`, `--direction`); fail fast when combined. | Opening a brand-new worktree workspace via `herdr worktree open` already creates an initial tab + root pane, so allowing placement flags creates divergent behavior between new and existing workspaces and confuses agents. A single exclusivity rule is unambiguous and can be relaxed backward-compatibly later (reusing the initial tab on new workspaces). | When `worktree-lead` frequently needs to spawn dedicated tabs or specific-tab splits inside remote worktree workspaces via `--branch`. |
| Existing-tab resolution (`--tab <id\|label>`) and workspace scoping | Require `HERDR_WORKSPACE_ID` (fail fast if unset/empty rather than falling back to cross-workspace search or implicit pane lookup). Match exact `tab_id` first, then exact `label` within that workspace. Fail fast on 0 matches, >=2 label matches (prompting `tab_id`), or 0 panes in the tab. Anchor splits on the focused pane in that tab, or the first pane in snapshot order for that tab, passing `--cwd <caller CWD>`. | Upserting missing tabs turns agent typos into junk tabs; picking the first of duplicate labels or searching across workspaces risks misplacing agents into unrelated worktrees. Failing fast when `HERDR_WORKSPACE_ID` is missing keeps workspace scoping explicit and matches Herdr's runtime environment (`HERDR_ENV=1`). | If a clear cross-workspace tab-targeting use case emerges outside `--branch`, or if a supported Herdr environment omits `HERDR_WORKSPACE_ID` and requires reverse-lookup from `HERDR_PANE_ID`. |
| `--dry-run` offline boundary | Keep `--dry-run` fully offline (no `HERDR_ENV=1` or live `herdr api snapshot`), emitting placeholders (e.g., `<tab_pane_id>`) for `--tab` just like existing `--branch` dry-runs. | Requiring live snapshots for `--tab` dry-runs breaks running previews outside Herdr and in offline unit tests/CI. Keeping validation offline and deferring live tab existence checks to runtime fail-fast stays consistent with existing `--dry-run` behavior. | If users request an explicit live preflight check mode for `--dry-run`. |
| Output, `state.json`, and `pdk close` boundary | Add `tab=<tab_id>` (and `tab_label=<label>` when set) to `SpawnResult` text output and `tab_label` to JSON output. Keep `state.json` and `pdk close` pane-granular. | Without `tab=<tab_id>` in text output, callers not using `--json` cannot chain `--tab <tab_id>` directly. Duplicating tab metadata in `state.json` violates DRY and can drift after `herdr tab rename`; closing the last pane in a tab already closes the tab in Herdr. | When mechanical naming or declarative layout groups require group-level or tab-level close/tracking in `state.json`. |
| Default tab label for `--target tab` | When `--tab-label` is omitted, do not pass `--label` to `herdr tab create` and rely on Herdr's default label. | Auto-labeling with `<role>` creates duplicate labels whenever multiple tabs of the same role are opened. Structured/random naming belongs to `ROADMAP.md` #2, so keeping default behavior minimal avoids premature naming rules. | When designing automatic tab/agent naming rules together under `ROADMAP.md` #2. |

### Stages of Change

Each stage represents an independently verifiable outcome unit (intended as a future GitHub Issue), structured with dependencies and parallelizability for multi-worktree execution (`docs/workflow/team-development.md`).

- **Phase 1: Placement Contract, Fail-Fast Validation, Dispatch Skeleton, and Offline `--dry-run` Foundation**
  - **Outcome**: Define placement parameters on the spawn request contract (including distinguishing unset vs explicitly passed flags such as `--direction` / `--target` and rejecting empty `--tab ""` / `--tab-label ""`), define the target-pane metadata and placement dispatch skeleton so Phase 2 paths do not collide, implement the offline fail-fast validator (value checks, flag conflicts, `--branch` exclusivity), and implement offline `--dry-run` command planning (including `--cwd`) for all placement modes (`current-pane` right/down, `new-tab` with/without label, `existing-tab` right/down), verified by comprehensive unit tests.
  - **Dependencies**: None (establishes the shared contract and dispatch skeleton for downstream phases).

- **Phase 2: Herdr Placement Execution Paths and `SpawnResult` Metadata**
  - **Outcome**:
    - **Work Item 2a (New-Tab Creation & Current-Pane Direction)**: Implement `HERDR_WORKSPACE_ID` fail-fast check, `herdr tab create --workspace <id> --cwd <caller CWD> [--label ...] --no-focus` execution and response parsing (`workspace_id`, `tab_id`, `tab_label`, `root_pane`), plus `--direction` forwarding for current-pane splits, verified by unit tests.
    - **Work Item 2b (Existing-Tab Fail-Fast Resolution & Split)**: Implement `HERDR_WORKSPACE_ID` fail-fast check, current-workspace-scoped tab lookup (`tab_id` -> `label`), fail-fast errors (0 matches / >=2 label matches / 0 panes), and anchor-pane splitting on the focused pane in that tab, or the first pane in snapshot order, with `--direction` and `--cwd <caller CWD>`, verified by unit tests using snapshot fixtures.
  - **Dependencies**: Depends on Phase 1. **Because Phase 1 fixes the shared types and dispatch skeleton, Work Items 2a and 2b can be implemented in parallel in separate worktrees with minimal merge surface.**

- **Phase 3: CLI Flag Wiring, Output Formatting, Docs/Skill/Roadmap Sync, and Live Verification**
  - **Outcome**:
    - Wire `--target`, `--tab`, `--tab-label`, and `--direction` in the CLI entrypoint (distinguishing explicitly set flags from defaults) and format `SpawnResult` output as `tab=<tab_id>` plus `tab_label=<label>` (when set) in text output and `tab_label` (when set) alongside the existing `tab_id` in JSON output, verified by CLI tests.
    - Sync `README.md`, built-in `paddock` skill instructions, and move `docs/ROADMAP.md` #1 to Completed (`#7` is already recorded).
    - Run live `HERDR_ENV=1` verification covering current-pane right/down splits, new tabs (with and without `--tab-label`, verifying CWD inheritance), existing-tab splits (by ID and label), closing the last pane in a dedicated tab via `pdk close`, and fail-fast error boundaries.
  - **Dependencies**: CLI integration and live verification depend on Phase 2 (documentation drafts can start in parallel with Phase 2).
