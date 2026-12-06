# harness-paddock (`pdk` / `pdkctl`)

A lightweight Go CLI for role-based AI coding agent orchestration on top of [Herdr](https://herdr.dev) and `worktrunk` (`wt`).

## Glossary

| Term | Meaning | Example |
|---|---|---|
| **Workspace** | A Herdr workspace (maps to one repository or git worktree) | `w1Q` |
| **Tab** | A tab inside a workspace | `w1Q:t1` |
| **Pane** | A split terminal frame inside a tab (hosts a shell or agent) | `w1Q:p1` |
| **Agent (`kind`)** | The coding agent binary running in a pane | `claude`, `agy`, `devin`, `droid`, `pi`, `pig`, `octet` |
| **Role** | A reusable role blueprint defined in TOML (purpose, default kind, model/effort, `extra_args`, instructions) | `planner`, `tech-lead`, `researcher`, `reviewer`, `coder`, `inspector` |
| **State (`state.json`)** | Runtime mapping of active panes/agents to assigned roles and purposes | `~/.local/state/paddock/state.json` |
| **Skill (`SKILL.md`)** | Instructions teaching a parent agent how to drive `pdk` | `~/.agents/skills/.../SKILL.md` |

## Configuration & State Paths

- **Role definitions** (merged in priority order; project overrides global on name collision):
  1. `.paddock/roles/*.toml` (searched upward from `cwd` to `.git`)
  2. `~/.config/paddock/roles/*.toml` (or `$XDG_CONFIG_HOME/paddock/roles/*.toml`)
- **Runtime state**:
  - `~/.local/state/paddock/state.json` (override with `--state-file` or `$PADDOCK_STATE_FILE`)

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
- **Reserved flags** — the model/effort flags owned by each agent kind (`--model`, `--effort`, `--thinking`, or `--reasoning`, depending on `kind`) are rejected in `extra_args` and CLI args. Use `pdk --model` / `--effort` or the role's `model` / `effort` fields instead.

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

# 4. Close a paddock-managed pane/agent and clean up state.json
pdk close inspector-w0p6
```
