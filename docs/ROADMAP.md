# Roadmap

Informal backlog and future direction for `harness-paddock` (`pdk` / `pdkctl`). Items under **Candidates** are not yet committed to a milestone or GitHub Issue; they are captured from real-world orchestration dogfooding so both humans and agents share the same context.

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

## Candidates (Not Yet Scheduled)

### 2. Multi-Hop Agent Naming Conventions & Parent-Child Tracking
- **Problem**: Passing `--name <custom>` (e.g., `rs-q4`) currently bypasses `MakeAgentName(role, paneID)`, dropping both the role identifier and pane suffix and reducing searchability/uniqueness across workspaces.
- **Ideas**:
  - Support an optional short `name_prefix` in Role TOML (e.g., `researcher` -> `rs`, `tech-lead` -> `tl`).
  - Add `--tag` / `--slug` to `pdk spawn` to synthesize `<prefix>-<tag>-<pane>` (e.g., `rs-q4-w1tp7`) within the 32-character limit.
  - Record `parent_pane` / `parent_agent` in `state.json` to enable tree views (`pdk list --tree`) and parent-scoped cleanup.

### 3. Permission / Bypass Modes with Process-Level Sandboxing
- **Problem**: Running child agents such as `devin` under `ask` mode causes frequent approval pauses, while switching to bypass/auto modes safely requires clear execution boundaries.
- **Ideas**:
  - Pair Role-scoped `extra_args` (e.g., `devin` permission/bypass flags, `agy --mode`, `claude --permission-mode`) with process/worktree-level sandboxing (e.g., `nono`).
  - Document recommended safe combinations per role class (read-only roles like `researcher` / `reviewer` vs write-enabled `coder` in isolated worktrees).

### 4. Periodic Monitoring Skill (`paddock-check`)
- **Problem**: During multi-agent orchestration across worktrees and PRs, checking for `blocked` approval dialogs, finished (`idle`/`done`) agents, stalled workers, and PR CI/bot-review updates currently requires ad-hoc shell commands (`pdk list`, `herdr agent read --source visible`, `git status`, `gh pr view`).
- **Ideas**:
  - Add a dedicated `paddock-check` skill (callable on demand or via `/schedule`) that produces a concise status snapshot across target workspaces and PRs:
    - Live agent states (`blocked` screen preview without auto-approving, `idle`/`done` ready for collection, long-running `working` stall detection).
    - Target worktree `git status` / recent commits.
    - PR `statusCheckRollup` and unresolved `reviewThreads`.
  - Pair with the separated role model (`worktree-lead` in root repo, parallel `coder` worktrees with local commits, pure read-only `reviewer`/`tech-lead`/`researcher`, lightweight `coordinator` for push/PR/bot-watch/merge).

### 5. Per-Work-Item Review Gate Enforcement (Orchestrator Guardrail)
- **Problem**: In parallel `coder` worktree flows, relying on the Commander's memory to run `reviewer` on every Work Item before integrating into a base branch makes it easy to accidentally skip per-WI reviews and lose small, localized fix loops.
- **Ideas**:
  - Track per-Work-Item lifecycle state (e.g., `implemented` -> `reviewed:pass` -> `integrated`) in paddock's orchestration layer or state metadata.
  - Enforce a gate requiring a `reviewer` PASS verdict for each Work Item before integrating/merging its commits into the base branch.

### 6. Layered Workflow Definitions & Prompt Injection (`pdk workflow`)
- **Problem**: `paddock` intentionally keeps Roles (`planner`, `coder`, `reviewer`, `coordinator`, etc.) decoupled from any single workflow so roles stay reusable. Today, passing orchestration workflows like [docs/workflow/team-development.md](workflow/team-development.md) into spawned agents requires manually repeating instructions in `--task`, which risks drift or missed guardrails across sessions.
- **Ideas**:
  - Support layered workflow definitions (project `.paddock/workflows/*.md` -> global `~/.config/paddock/workflows/*.md`), mirroring the role lookup model.
  - Add `pdk workflow list` / `pdk workflow get <name>` for inspection and `pdk spawn --workflow <name>` to compose workflow context alongside role instructions and `--task` cleanly, without coupling workflow steps into Role TOML files.

### 7. Declarative Agent Launch Layout & Pre-Allocated Topology
- **Problem**: Even with `pdk spawn` placement primitives (#1, now Completed), repeatedly orchestrating structured multi-agent layouts (e.g., `planner` + `tech-lead` side-by-side in one tab, `coder` + `reviewer` per worktree tab) manually via imperative commands puts layout responsibility on the caller. Embedding placement defaults inside Role TOMLs would couple layout to reusable roles and conflict across team topologies.
- **Ideas**:
  - Support declarative launch-layout definitions (TOML/YAML, distinct from prompt-level process workflows in #6) that define the agent set, tab/pane topology, and optional pre-allocated panes for `paddock` to launch and track consistently.
  - Combine with mechanical naming conventions (#2) so both humans and agents can locate and recognize panes/tabs predictably, while keeping `pdk spawn` CLI primitives available for ad-hoc scaling.

### 8. Project-Scoped Decision & Nit Memory
- **Problem**: During multi-agent orchestration, non-blocking `reviewer` nits and mid-phase `tech-lead` micro-decisions (e.g., pulling a small change into Phase 1 to eliminate a Phase 2 merge conflict) live only inside ephemeral child-agent scrollback. Once panes are closed, downstream `coder`s and PR reviewers lose that context.
- **Ideas**:
  - Maintain a lightweight, project- or milestone-scoped memory layer (separate from live pane state in `state.json`) for recording deferred nits, micro-decisions, and cross-phase handoff notes.
  - Surface relevant project memory automatically to newly spawned `coder`, `reviewer`, and `coordinator` sessions.

### 9. Command Code (`commandcode`) Agent Support
- **Problem**: `paddock` currently supports `claude`, `agy`, `devin`, `droid`, `pi`, `pig`, and `octet`, but does not include Command Code (`commandcode` / `cmd`), preventing teams from assigning Command Code to roles or spawning it via `pdk spawn`.
- **Ideas**:
  - Register `commandcode` in `agentProfiles` (`internal/paddock/agents.go`) with `Binary: "commandcode"`, `ModelFlag: "--model"`, and `EffortFlag: "--effort"`.
  - Start with `HerdrNative: false` (pane command launch, matching `pig` and `octet`) until `herdr agent start --kind` adds native `commandcode` support, then promote to `HerdrNative: true` if appropriate.
  - Document compatible `extra_args` options (e.g., `--permission-mode`, `--trust`, `--plan`, `--skip-onboarding`) and update CLI help, README, `AGENTS.md`, and the `paddock` skill.
