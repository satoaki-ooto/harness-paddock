# harness-paddock (`pdk` / `pdkctl`)

A lightweight Go CLI for role-based AI coding agent orchestration on top of [Herdr](https://herdr.dev) and `worktrunk` (`wt`).

## Glossary

| Term | Meaning | Example |
|---|---|---|
| **Workspace** | A Herdr workspace (maps to one repository or git worktree) | `w1Q` |
| **Tab** | A tab inside a workspace | `w1Q:t1` |
| **Pane** | A split terminal frame inside a tab (hosts a shell or agent) | `w1Q:p1` |
| **Agent (`kind`)** | The coding agent binary running in a pane | `claude`, `agy`, `codex`, `devin`, `droid`, `pi` (Herdr-native); `pig`, `octet` (pane-wrapped) |
| **Role** | A reusable role blueprint defined in TOML (purpose, default kind, model/effort, `extra_args`, instructions) | `planner`, `tech-lead`, `researcher`, `reviewer`, `coder`, `inspector` |
| **Workflow** | A layered Markdown definition binding role names to workflow slots plus shared/per-slot prompt context | `issue-to-pr` |
| **Run / Work Item** | Optional execution correlation recorded at spawn: `run_id` groups related spawns, `wi_id` names a work item inside a run, `attempt_id` identifies one spawn attempt | `run-6b1d44c5-190df939`, `wi-1`, `att-6b1d44c5-c32244d7` |
| **State (`state.json`)** | Runtime mapping of active panes/agents to assigned roles, purposes, and run identity | `~/.local/state/paddock/state.json` |
| **Skill (`SKILL.md`)** | Instructions teaching a parent agent how to drive `pdk` | `~/.agents/skills/.../SKILL.md` |

## Configuration & State Paths

- **Role definitions** (merged in priority order; project overrides global on name collision):
  1. `.paddock/roles/*.toml` (searched upward from `cwd` to `.git`)
  2. `~/.config/paddock/roles/*.toml` (or `$XDG_CONFIG_HOME/paddock/roles/*.toml`)
  - `PADDOCK_ROLES_DIR` replaces discovery entirely.
- **Workflow definitions** (same project-over-global precedence; project wins on name collision):
  1. `.paddock/workflows/*.md` (searched upward from `cwd` to `.git`)
  2. `~/.config/paddock/workflows/*.md` (or `$XDG_CONFIG_HOME/paddock/workflows/*.md`)
  - `PADDOCK_WORKFLOWS_DIR` replaces discovery entirely; `--workflows-dir` overrides per command.
- **Runtime state**:
  - `~/.local/state/paddock/state.json` (override with `--state-file` or `$PADDOCK_STATE_FILE`)
- **Shared event ledger** (Phase 2a; `pdk verdict` / `pdk memory` / `pdk gate check` / `pdk hook`):
  - `$XDG_STATE_HOME/paddock/ledger` (default `~/.local/state/paddock/ledger`; override with `--ledger-dir` or `$PADDOCK_LEDGER_DIR`)
  - Events are stored per run at `<ledger>/<repo-key>/runs/<run_id>/events/` as immutable one-file-per-event JSON records; `<repo-key>` (`<sanitized-name>-<sha256[:12]>`) derives from the canonical `git rev-parse --git-common-dir`, so normal repos, linked `wt` worktrees, and bare repos resolve to the same ledger.
- **Approval history** (Phase 2b; `pdk approval`):
  - Dedicated append-only observation stream at `<ledger>/approvals/events/<unixnano>-<16hex>.json` (`schema_version: 2`, `kind: "approval"`), isolated from the per-run ledger above and sharing the same ledger-root precedence (`--ledger-dir` / `$PADDOCK_LEDGER_DIR` / XDG state).

## Role Definitions (`*.toml`) & `extra_args`

Role files support these fields:

| Field | Type | Notes |
|---|---|---|
| `name` | string | Role name (defaults to the file basename) |
| `description` | string | Short description shown by `pdk role list` |
| `default_kind` | string | Agent kind used when `--kind` is omitted |
| `model` | string | Optional default model |
| `effort` | string | Optional default effort / thinking / reasoning level |
| `extra_args` | string array | Optional agent CLI startup arguments (see below) |
| `instructions` | string | Prompt prepended to `--task` when spawning |

`extra_args` is a TOML array of double-quoted strings:

```toml
name = "coder"
description = "Implementation role"
default_kind = "claude"
model = "opus"
effort = "high"
extra_args = [
  "--permission-mode", "bypassPermissions",
  "--allowed-tools", "Bash(git *)",
]
instructions = """
Implement the task ...
"""
```

Array rules: elements must be `"..."` strings (escape sequences allowed); `'...'` literals, numbers, booleans, and `"""..."""` multiline elements are rejected with line-numbered errors. `#` comments, trailing commas, empty arrays, and multi-line arrays are supported. When `extra_args` is non-empty, `default_kind` must be set — the loader rejects the role otherwise. A project `.paddock/roles/<name>.toml` completely shadows a global role of the same name (no field-level merging).

### Argument resolution & conflict checks

Agent arguments are assembled in a fixed order:

1. `model` / `effort` — `--model` / `--effort` flags override the role's `model` / `effort`
2. Role `extra_args`
3. CLI trailing arguments after `--`

`pdk spawn` fails fast on:

- **Cross-boundary duplicate flags** — the same flag name (any token starting with `-`, compared up to `=`) appearing in both role `extra_args` and CLI `--` args. Repeating a flag within one side is allowed.
- **Reserved flags** — the model/effort flags owned by each agent kind (`--model`, `--effort`, `--thinking`, or `--reasoning`, depending on `kind`) are rejected in `extra_args` and CLI args. Use `pdk --model` / `--effort` or the role's `model` / `effort` fields instead. `codex` supports `--model` but rejects `--effort` (matching `devin`).

### Breaking change (v0.2.0): `--kind` vs `default_kind`

`--kind` can no longer override a role's `default_kind`: when `default_kind` is set, `--kind` must be omitted or match it, and a differing value is an error. Only `--model` and `--effort` remain runtime-overridable — role `extra_args` are CLI-specific, so switching kinds means editing the role (or using a role without `default_kind`).

### Pre-flight inspection

```bash
pdk role get coder            # shows model, effort, extra_args, instructions (--json for machine-readable)
pdk spawn --role coder --dry-run   # prints planned wt/herdr commands with resolved agent args
```

`<wt_path>`, `<workspace_id>`, `<tab_pane_id>`, and `<pane_id>` in `--dry-run` output are placeholders filled in at execution time.

### Known limitations & security

- **Dash-leading values**: a value token starting with `-` (e.g. `-1`) is scanned as a flag name and can trigger false duplicate-flag errors. Use `--flag=value` form instead (e.g. `--max-turns=-1`).
- **`--` inside `extra_args`**: a literal `--` stops flag scanning; tokens at and after it are treated as positional and skip duplicate/reserved checks. CLI trailing args are concatenated after role `extra_args`, so a `--` in `extra_args` also makes the target agent CLI treat trailing CLI flags as positional.
- **Short aliases**: the reserved-flag guard only recognizes the long flags (`--model`, `--effort`, `--thinking`, `--reasoning`); short aliases such as `-m` are not detected.
- **Untrusted repositories**: `.paddock/roles/*.toml` in a cloned repo can declare arbitrary `extra_args`. Run `pdk` inside a process-level sandbox (e.g. `nono`) when working on untrusted repositories.

## Workflow Definitions (`*.md`)

Workflow files live in `.paddock/workflows/` (project) or `~/.config/paddock/workflows/` (global) and use a flat `+++`-delimited TOML frontmatter plus a Markdown body:

```markdown
+++
name = "issue-to-pr"
description = "Issue -> OpenSpec Change -> parallel implementation -> PR"
default_mode = "fleet"
slot_planner = "planner"
slot_coder = "coder"
slot_reviewer = "reviewer"
+++

# Shared Commander overview (injected into every slot's prompt)

## for: coder

Coder-specific guardrails ...
```

- **Frontmatter keys**: `name` and `description` are required; `default_mode` is `fleet` or `swarm` (default `fleet`); `version` is optional; `slot_<slot> = "<role>"` binds a slot identifier to an existing role name; `gate_<name> = ["<role>:pass", ...]` declares a named join gate evaluated by `pdk gate check --workflow <name> --gate <name>` (entries must be non-empty, duplicate-free `"<role>:pass"` strings naming existing roles). Slot, gate, and workflow names must match `^[a-z0-9][a-z0-9._-]{0,63}$`.
- **Body**: the shared section (everything before the first `## for:` heading) plus one section per `## for: <slot>` heading. Slot boundaries require column 0: headings inside fenced code blocks and standalone HTML comment blocks are ordinary body text kept in their original section, 4-space/tab-indented lines stay ordinary body text, and otherwise-valid `## for:` headings indented 1-3 spaces (e.g. nested in a list item) fail loading and validation with the 1-based body line number rather than silently becoming section boundaries. `pdk spawn --workflow <name> --slot <slot>` injects the shared section plus only the matching slot section.
- Role TOMLs stay workflow-agnostic — workflows reference roles by name and never modify them.

```bash
pdk workflow list                 # NAME SCOPE DEFAULT_MODE DESCRIPTION PATH (--json for machine-readable)
pdk workflow get issue-to-pr      # full definition + body
pdk workflow get issue-to-pr --slot coder   # bound role + shared & coder sections only
pdk workflow validate             # validate all discovered workflows (exit 0 = valid)
pdk workflow validate issue-to-pr # validate one workflow
pdk workflow validate --roles-dir /path/to/roles   # check slot bindings against a custom role dir
```

`validate` checks frontmatter syntax, required fields, `default_mode`, slot identifier syntax, that every `slot_<slot>` references a role resolvable from the role sources (`--roles-dir`, else `PADDOCK_ROLES_DIR`, else project `.paddock/roles/` -> global `~/.config/paddock/roles/`), and that every `## for: <slot>` heading names a declared slot and starts at column 0 (otherwise-valid headings indented 1-3 spaces outside fences/HTML comments are rejected with the 1-based body line). The starter workflow `.paddock/workflows/issue-to-pr.md` binds the standard team roles (`planner`, `tech-lead`, `researcher`, `coder`, `reviewer`, `coordinator`), so it validates only where those roles are installed.

## Run Identity & Workflow-Aware Spawn

`pdk spawn` accepts run-identity flags that are recorded in `state.json` and surfaced in `SpawnResult` (JSON and text output):

| Flag | Meaning |
|---|---|
| `--workflow <name>` | Workflow definition to apply (resolves slot-bound role, injects workflow context, activates a run) |
| `--slot <slot>` | Workflow slot identifier (requires `--workflow`; resolves `--role` from the slot binding) |
| `--workflows-dir <dir>` | Override workflow discovery (skips `PADDOCK_WORKFLOWS_DIR` and project/global merge) |
| `--run <id>` | Run ID grouping related spawns (auto-generated when `--workflow` is given without `--run`) |
| `--wi <id>` | Work item ID inside the run |
| `--ref <ref>` | Opaque external reference (e.g. a ticket key; <=256 bytes, no control chars) |
| `--parent-run <id>` | Parent run ID for lineage |
| `--mode fleet\|swarm` | Execution mode metadata (defaults to the workflow's `default_mode`) |

Rules:

- `--wi`, `--ref`, `--parent-run`, and `--mode` require an active run (`--run` or `--workflow`). IDs must match `^[a-z0-9][a-z0-9._-]{0,63}$`; a fresh `attempt_id` (`att-<unix-hex>-<rand-hex>`) is generated per spawn whenever a run is active.
- With `--workflow` + `--slot`, the role resolves from the slot binding; passing a conflicting `--role` fails fast. With `--workflow` + `--role` and no `--slot`, exactly one matching slot is auto-selected, zero matches inject only the shared section, and multiple matches fail fast asking for `--slot`.
- The delivered prompt is composed deterministically as **Role instructions -> Workflow context (shared + slot) -> `--task`**; workflow context is delivered even when `--task` is omitted. Non-native kinds (`pig`, `octet`) fail fast when workflow context is non-empty.
- `--dry-run` previews the resolved role/slot and planned commands fully offline, including generated run/attempt IDs that are not persisted.
- `state.json` records `workflow`, `slot`, `run_id`, `wi_id`, `attempt_id`, `parent_run`, `ref`, `mode`, and the pane's `terminal_id` anchor; `pdk role set` preserves identity fields.

```bash
pdk spawn --workflow issue-to-pr --slot coder --wi wi-1 --ref "gh:org/repo#26" \
  --task "Implement tasks 1.1-1.2" --dry-run --json
pdk spawn --branch feat/x --role coder --run run-6b1d44c5-190df939 --wi wi-2 --task "..."
```

Filter live panes by run or workflow (entries match only while their recorded `terminal_id` anchor verifies against the live pane):

```bash
pdk list --run run-6b1d44c5-190df939
pdk list --workflow issue-to-pr --agents-only --json
```

Note: `pdk role set <target> <role>` assigning a *different* role clears the pane's recorded `terminal_id` anchor (run identity fields are preserved) — the pane then fails closed in `pdk context`, `pdk list --run/--workflow`, and `pdk hook run pre-push` until it is re-spawned. Purpose-only updates keep the anchor. This fail-closed guarantee applies to **pane-ID targets** (IDs containing `:`, the `by_pane_id` entry that `pdk context`, `pdk hook`, and `pdk list` verify); an agent-name target updates only the `by_agent_name` entry and leaves a spawned pane's `by_pane_id` anchor untouched.

### `pdk context` — pane self-identity

A spawned agent (or hook) can inspect its own recorded identity from inside its pane:

```bash
pdk context          # pane_id, role, purpose, workflow, slot, run_id, wi_id, attempt_id, ...
pdk context --json   # machine-readable PaneContext
```

Resolution uses `$HERDR_PANE_ID` + `state.json` (honoring `PADDOCK_STATE_FILE`, override with `--state-file`) and verifies the recorded `terminal_id` against the live Herdr snapshot, so it requires `HERDR_ENV=1`. It fails closed — naming the consulted state file — when `HERDR_ENV != 1`, `HERDR_PANE_ID` is unset/untracked, or the anchor is stale (pane ID reuse).

## Shared Event Ledger, Memory & Join Gates (Phase 2a)

`pdk` keeps an append-only per-run event ledger (one JSON file per event, written via atomic rename) that strictly separates review **facts** (`kind: "verdict"`) from **derived memory** (`kind: "memory"`), plus a deterministic join-gate evaluator and an opt-in `git pre-push` hook.

### Verdicts (`pdk verdict record|list`)

```bash
pdk verdict record --sha HEAD --result pass --target wi --summary "reviewed WI-1"
pdk verdict record --sha <commit-sha> --result fail --target final --summary "..."
pdk verdict list --run run-6b1d44c5-190df939 [--wi wi-1] [--sha <sha>] [--json]
```

- `--sha` accepts `HEAD` or a lowercase hex SHA prefix (4-64 chars); the repo's object format is auto-detected (SHA-1 40-hex or SHA-256 64-hex). `--target` is `wi` (default), `spec`, or `final`.
- Under `HERDR_ENV=1` inside a spawned pane, the verdict records `provenance: "verified"` bound to the pane's verified `run_id`/`role`/`slot`/`attempt_id` and live `terminal_id` anchor; untracked or stale panes fail closed (never falling back to `asserted`), and explicit flags may only confirm the recorded identity — `--run`/`--role`/`--slot` can never backfill or override it, while `--wi`/`--mode` may backfill when the pane's corresponding field is empty (a non-empty pane field contradicted by the flag still fails closed). Outside Herdr (`HERDR_ENV != 1`), `--run` and `--role` are required and the verdict records `provenance: "asserted"`.

### Memory (`pdk memory add|list`)

```bash
pdk memory add --type nit --body "deferred nit" --ref "internal/paddock/state.go:42"
pdk memory add --type decision --body "chose ff-only integration"
pdk memory list [--run run-6b1d44c5-190df939] [--wi wi-1] [--type nit] [--json]
```

- `--type` is `decision`, `nit`, or `handoff`; `--ref` is repeatable. Memory is advisory derived context — it never feeds join-gate evaluation and `pdk verdict list` never returns it (and vice versa). Inside Herdr the pane context supplies defaults with explicit-flag fallback; `--run` is required when no verified pane `run_id` is available. `pdk memory list` filters by `--run`/`--wi`/`--type`; omitting `--run` scans all runs for the repo.

### Join gates (`pdk gate check`)

```bash
pdk gate check --run run-6b1d44c5-190df939 --sha HEAD \
  --workflow issue-to-pr --gate push [--json]
pdk gate check --run <id> --sha <sha> --require reviewer:pass --require tech-lead:pass
```

- Evaluates the **latest** `verified` `fleet` verdict per required `<role>:pass` on the exact normalized commit SHA (a newer `pass` supersedes an earlier `fail` and vice versa; `fail` wins exact-`ts` ties). `--wi` scopes evaluation to one work item; omitting it evaluates across all WIs for `(run_id, commit_sha)`.
- Requirement precedence: repeatable `--require <role>:pass` > `--workflow <name>` + `--gate <name>` (resolves `gate_<name>` frontmatter) > default `reviewer:pass`. `--allow-asserted` also accepts `provenance: "asserted"` verdicts (offline/CI only — never used by `pdk hook`).
- Exit codes: `0` = passed, `3` = gate failed, `1` = runtime error, `2` = usage/validation error.

### Opt-in `pre-push` hook (`pdk hook`)

```bash
pdk hook install pre-push     # writes managed .git/hooks/pre-push (honors core.hooksPath)
pdk hook status pre-push [--json]
pdk hook uninstall pre-push
pdk hook run pre-push [-- <remote-name> [<remote-url>]]   # what git invokes
```

- `install` refuses to overwrite a non-paddock hook and `uninstall` removes only paddock-managed files. The hook script is a thin `exec pdk hook run pre-push`.
- On `git push`, `pdk hook run pre-push` resolves the active run — a verified pane's `run_id` (which also supplies its active workflow), `PADDOCK_RUN_ID` alone, or pass-through — skips branch deletions, and runs the push gate on every non-deletion pushed tip SHA without `--allow-asserted`. The gate is the active workflow's declared `gate_push` when a verified pane supplies that workflow, else the default `reviewer:pass` — a `PADDOCK_RUN_ID`-only activation outside a verified pane has no known workflow, so it always uses `reviewer:pass`. Any failing ref aborts the push (exit `3`); pushes with no active run pass through, while stale/unanchored tracked run panes or `PADDOCK_RUN_ID` mismatches fail closed (exit `1`).

## Approval History (Phase 2b)

`pdk` can record and list structured **approval observations** — which options a harness offered, what it recommended, what the human actually chose, and the effective permission granted — in a dedicated append-only stream under `<ledger-root>/approvals/events/`. It records and lists only: no aggregation, ranking, `eval`, or `max_scope`, and no automatic approval, key sending, or permission enforcement. Observations never require a Git checkout, Herdr session, or active run, so the same history serves every repository under one ledger root.

### Recording (`pdk approval record`)

```bash
pdk approval record [--repo-context] [--ledger-dir DIR] [--json] < payload.json
```

Minimal valid payload (a Git command observation):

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
  "choice": "unknown",
  "choice_source": "unknown",
  "effective_scope": {"duration": "unknown", "match": "unknown", "target": "unknown"}
}
```

Required fields: `kind`, `harness`, `request_kind`, `operation`, `offered`, `recommendation`, `choice`, `choice_source`, `effective_scope` (`subject` is optional). Inside `offered`, `match` is required for `session`/`persistent` options and must be omitted for `once`/`deny`. Full enumerations and constraints live in [`openspec/specs/approval-history/spec.md`](openspec/specs/approval-history/spec.md) (requirements and scenarios); the full closed-enum tables are in the Stage 1 design snapshot at [`openspec/changes/archive/2026-12-19-62-approval-history/design.md`](openspec/changes/archive/2026-12-19-62-approval-history/design.md).

- Reads a single JSON observation payload (at most 65536 bytes) from **stdin**; all content comes from the payload — there are no field, subject, run, or role flags. `--json` prints the stored event.
- `--repo-context` (opt-in) attaches an opaque `repository` correlation key (`rc1-<32hex>`) derived via HMAC-SHA256 with a per-ledger-root `0600` secret over the canonical `git-common-dir` — identical across linked `wt` worktrees, never disclosing repository names or paths. Without it no `repository` key is stored; outside Git it fails (exit `1`).
- `subject` (`run_id`, `role`) is **explicit-only**: taken solely from the payload and never auto-populated from observer Herdr/run state; `pane_id` is never stored.
- Every field validates against closed code-defined enumerations (`kind`, `harness`, `request_kind`, `operation`, `offered`, `recommendation`, `choice`, `choice_source`, `effective_scope`). `offered` has three explicit states — `null` (unseen/partial), `[]` (confirmed none), or a canonically ordered option array — and `recommendation` distinguishes `none` (no recommendation given) from `unknown` (not observed).
- Events are written with `schema_version: 2`; `pdk approval list` accepts stored events with `schema_version` from `1` through the current version, so records written before the v2 bump remain readable.
- Invalid input exits `2` before any directory or file is created, with fixed schema-constant diagnostics that never echo rejected input — unsupported fields, raw command text, and token-like enum values are all rejected.

### Listing (`pdk approval list`)

```bash
pdk approval list [--ledger-dir DIR] [--json]
```

- Reads `<ledger-root>/approvals/events/` independently of cwd and never invokes Git; skips dotfiles, `*.tmp`, non-`.json` files, and subdirectories.
- Events sort deterministically by ascending UTC `ts`, then lexical `event_id`. An empty history prints `[]` under `--json`.
- A malformed stored record fails the whole list visibly (exit `1`) without echoing file contents; run-ledger `memory`, `verdict`, and `gate` operations are unaffected.

## Spawn Placement (`--target` / `--tab` / `--direction`)

`pdk spawn` chooses where the new agent's pane goes with four optional flags. Omitting all of them keeps the historical behavior: split the current pane to the right.

| Flag | Values | Default | Meaning |
|---|---|---|---|
| `--target` | `pane`, `tab` | `pane` | `pane` splits a pane (the current pane, or inside `--tab`); `tab` creates a dedicated tab |
| `--tab` | `<tab-id>` or `<label>` | — | Split inside an existing tab of the current workspace |
| `--tab-label` | `<text>` | Herdr default | Label for the tab created by `--target tab` (omit to use Herdr's default label) |
| `--direction` | `right`, `down` | `right` | Split direction for pane splits |

### Placement rules

- `--branch` (worktree mode) is mutually exclusive with every placement flag — `--target`, `--tab`, `--tab-label`, and `--direction`, including explicitly passed defaults like `--target pane` or `--direction right`. Combining them is an error.
- `--target tab` conflicts with `--tab` and with an explicit `--direction` (a new tab always starts with a single root pane).
- `--tab-label` requires `--target tab`; it cannot be combined with `--target pane`, `--tab`, or no `--target` at all.
- Empty or whitespace-only `--tab` / `--tab-label` values are rejected, as are unknown `--target` / `--direction` values.
- `--target pane --tab <id|label>` is valid: it splits a pane inside the named tab.
- `--target tab` and `--tab` require `HERDR_WORKSPACE_ID` (exported by Herdr when `HERDR_ENV=1`); live execution fails fast when it is unset or empty, while `--dry-run` stays offline and prints `<workspace_id>` as a placeholder. `--tab` resolves strictly inside that workspace — exact `tab_id` match first, then a unique exact `label` match; zero matches, ambiguous labels, and tabs with no panes all fail fast.
- Every non-`--branch` placement mode passes `--cwd <caller CWD>` to Herdr, so new tabs and splits inherit the directory `pdk` was invoked from.

### Examples

```bash
# Dedicated tab for the agent
pdk spawn --role reviewer --target tab --tab-label review --task "..."

# Split a companion agent into that tab by tab_id (see Output below)
pdk spawn --role coder --target tab --task "..." --json   # -> "tab_id": "w1Q:t2"
pdk spawn --role reviewer --tab w1Q:t2 --direction right --task "..."

# Split inside an existing tab by label or id
pdk spawn --role tech-lead --tab "planning" --direction down --task "..."

# Split the current pane downward
pdk spawn --role researcher --direction down --task "..."

# Preview any placement offline (placeholders: <wt_path>, <workspace_id>, <tab_pane_id>, <pane_id>)
pdk spawn --role coder --target tab --tab-label coder --dry-run
pdk spawn --role reviewer --tab w1Q:t2 --direction right --dry-run
```

Output: text mode prints `tab=<tab_id>` and `tab_label=<label>` (when set) alongside `workspace=`/`pane=`/`agent=`; `tab_label=` is appended last with control characters escaped via `escapeForTerminal` while spaces are preserved as-is. `--json` emits `tab_id` and `tab_label` fields — prefer it for strict machine parsing. Chain `tab_id` from a `--target tab` spawn into a follow-up `--tab <tab_id>` spawn to co-locate companion agents (e.g. `coder` + `reviewer`, `planner` + `tech-lead`) without extra lookups.

## Install

### Via `mise` (recommended)

```bash
mise use -g "github:satoaki-ooto/harness-paddock"
```

This installs both `pdk` and `pdkctl` from GitHub Releases.

### From source

```bash
mise run build
```

### Agent Skill

`SKILL.md` is embedded in the `pdk` binary. Install it into `~/.agents/skills/paddock/SKILL.md` (default) or target specific agents via `--agent`:

```bash
pdk skill install                        # ~/.agents/skills/paddock/SKILL.md
pdk skill install --agent claude         # ~/.claude/skills/paddock/SKILL.md
pdk skill install --agent claude,agy     # install for multiple agents
pdk skill install --dir /custom/path     # explicit directory
pdk skill print                          # print embedded SKILL.md
pdk skill uninstall --agent claude       # remove installed skill
```

## Usage

```bash
# 1. Inspect live Herdr workspaces, tabs, panes, agents, and assigned roles
pdk list
pdk list --agents-only
pdk list --role reviewer --json
pdk list --run run-6b1d44c5-190df939 --workflow issue-to-pr   # filter by run identity / workflow

# 1b. Inspect and validate workflow definitions
pdk workflow list
pdk workflow get issue-to-pr --slot coder
pdk workflow validate issue-to-pr

# 2. Inspect and assign roles
pdk role list
pdk role get inspector
pdk role get inspector --instructions-only
pdk role set w1Q:p1 researcher --purpose "investigate spec"
pdk role unset w1Q:p1

# 3. Spawn a role-assigned agent (use --dry-run to preview commands)
pdk spawn --role inspector --task "Summarize this directory in 3 lines"
pdk spawn --branch feat/auth --create --role coder --task "..."
pdk spawn --role reviewer --target tab --tab-label review --task "..."   # dedicated tab
pdk spawn --role reviewer --tab <tab_id> --direction right --task "..."  # split inside existing tab

# 3b. Spawn with a workflow slot and run identity
pdk spawn --workflow issue-to-pr --slot coder --wi wi-1 --ref "gh:org/repo#26" \
  --task "Implement the assigned Work Item" --wait --json

# 4. Inspect own identity from inside a spawned pane (requires HERDR_ENV=1)
pdk context --json

# 5. Record review facts & derived memory, and check join gates
pdk verdict record --sha HEAD --result pass --target wi --summary "..."
pdk verdict list --run run-6b1d44c5-190df939 --json
pdk memory add --type nit --body "deferred nit" --ref "file.go:12"
pdk memory list --run run-6b1d44c5-190df939
pdk gate check --run run-6b1d44c5-190df939 --sha HEAD --workflow issue-to-pr --gate push
pdk hook install pre-push   # opt-in: enforce the push gate on git push

# 5b. Record and list approval observations (Phase 2b; stdin JSON payload)
pdk approval record --repo-context --json < payload.json
pdk approval list --json

# 6. Close a paddock-managed pane/agent and clean up state.json
pdk close inspector-w0p6
```
