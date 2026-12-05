# harness-paddock (`pdk` / `pdkctl`)

A lightweight Go CLI for role-based AI coding agent orchestration on top of [Herdr](https://herdr.dev) and `worktrunk` (`wt`).

## Glossary

| Term | Meaning | Example |
|---|---|---|
| **Workspace** | A Herdr workspace (maps to one repository or git worktree) | `w1Q` |
| **Tab** | A tab inside a workspace | `w1Q:t1` |
| **Pane** | A split terminal frame inside a tab (hosts a shell or agent) | `w1Q:p1` |
| **Agent (`kind`)** | The coding agent binary running in a pane | `claude`, `agy`, `devin`, `droid`, `pi`, `pig`, `octet` |
| **Role** | A reusable role blueprint defined in TOML (purpose, default kind, model/effort, instructions) | `researcher`, `implementer`, `reviewer`, `inspector` |
| **State (`state.json`)** | Runtime mapping of active panes/agents to assigned roles and purposes | `~/.local/state/paddock/state.json` |
| **Skill (`SKILL.md`)** | Instructions teaching a parent agent how to drive `pdk` | `~/.agents/skills/.../SKILL.md` |

## Configuration & State Paths

- **Role definitions** (merged in priority order; project overrides global on name collision):
  1. `.paddock/roles/*.toml` (searched upward from `cwd` to `.git`)
  2. `~/.config/paddock/roles/*.toml` (or `$XDG_CONFIG_HOME/paddock/roles/*.toml`)
- **Runtime state**:
  - `~/.local/state/paddock/state.json` (override with `--state-file` or `$PADDOCK_STATE_FILE`)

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
pdk spawn --role inspector --kind claude --task "Summarize this directory in 3 lines"
pdk spawn --branch feat/auth --create --role implementer --model opus --effort high --task "..."

# 4. Close a paddock-managed pane/agent and clean up state.json
pdk close inspector-w0p6
```
