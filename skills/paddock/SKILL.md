---
name: paddock
description: "Orchestrate role-assigned coding agents across Herdr panes and worktrunk (wt) worktrees using pdk / pdkctl. Use when the user asks to inspect running agents/roles, spawn role-based child agents (claude, agy, devin, droid, pi, pig, octet), delegate worktree tasks with roles or workflow slots, or safely close finished paddock-managed agents. Requires HERDR_ENV=1."
---

# Paddock (`pdk` / `pdkctl`)

Use `pdk` (alias: `pdkctl`) to discover Herdr workspaces/tabs/panes/agents with their assigned roles, spawn role-assigned agents in git worktrees or sibling panes, and safely close finished agents.

Combine this skill with the base `herdr` skill for reading output (`herdr agent read`) and inspecting blocked dialogs.

## Prerequisites

Verify that you are running inside Herdr and `pdk` is available:

```bash
test "${HERDR_ENV:-}" = 1 && command -v pdk >/dev/null
```

If `HERDR_ENV` is not `1`, stop and tell the user you are not running inside Herdr.

## 1. Discover roles and live agents

Always inspect available roles and currently running agents before spawning new ones:

```bash
pdk role list --json
pdk list --agents-only
```

- Roles are merged in priority order: project `.paddock/roles/*.toml` -> global `~/.config/paddock/roles/*.toml`.
- Inspect a role with `pdk role get <role>` — output shows `model`, `effort`, and `extra_args` alongside the instructions (`--instructions-only` prints only the instructions body; `--json` for machine-readable output).
- Filter active panes/agents with `--workspace <id|label>`, `--worktree <path>`, `--role <role>`, `--kind <kind>`, `--run <run-id>`, `--workflow <name>`, or `--json`. `--run`/`--workflow` match only entries whose recorded `terminal_id` anchor still verifies against the live pane (stale pane-ID reuse is excluded).
- Inspect workflow definitions with `pdk workflow list [--json]` and `pdk workflow get <name> [--slot <slot>] [--json]`; validate them offline with `pdk workflow validate [<name>] [--json]` (`--workflows-dir` / `--roles-dir` override discovery). Workflows live in `.paddock/workflows/*.md` -> `~/.config/paddock/workflows/*.md` (project wins on name collision; `PADDOCK_WORKFLOWS_DIR` replaces discovery).

## 2. Spawn a role-assigned agent

### In a git worktree (`wt` + `herdr`)

```bash
# New branch worktree
pdk spawn --branch "<branch>" --create --role "<role>" \
  --purpose "<short purpose>" \
  --task "<self-contained task instructions>" \
  --wait --json

# Existing branch worktree (reuses workspace and splits a new pane)
pdk spawn --branch "<branch>" --role "<role>" \
  --task "<self-contained task instructions>" \
  --wait --json
```

### In a sibling pane of the current workspace

```bash
pdk spawn --role "<role>" [--kind "<kind>"] [--model "<model>"] [--effort "<effort>"] \
  --purpose "<short purpose>" \
  --task "<self-contained task instructions>" \
  --wait --json [-- <native-agent-args...>]
```

- `--kind` is only for roles without `default_kind`; a role that pins `default_kind` rejects a differing `--kind` (omitted or matching `--kind` is fine). At runtime only `--model` and `--effort` may override role values.
- Agent arguments resolve in order: model/effort flags -> role `extra_args` (declared in the role TOML) -> CLI args after `--`.
- `pdk spawn` errors when the same flag name appears in both role `extra_args` and CLI `--` args (repeats on the same side are allowed), and when reserved model/effort flags (`--model`, `--effort`, `--thinking`, `--reasoning` — per kind) appear in either; use `--model`/`--effort` or role `model`/`effort` instead.
- Use `--dry-run` to preview the exact `wt` / `herdr` commands without mutating state; `<wt_path>`, `<workspace_id>`, `<tab_pane_id>`, and `<pane_id>` in the output are placeholders resolved at run time.
- Supported kinds:
  - **Herdr-native (`herdr-agent`)**: `claude`, `agy`, `devin`, `droid`, `pi` — support `--task`, `--wait`, and `herdr agent read`/`prompt`.
  - **Pane-wrapped (`herdr-pane-run`)**: `pig`, `octet` — launched via `herdr pane run`; pass extra flags after `--`.
- Pass native flags (for example `--mode auto` for `agy`) after `--`. Pass dash-prefixed values in `--flag=value` form (e.g. `--max-turns=-1`) to avoid false duplicate-flag errors; short aliases (e.g. `-m`) are not caught by the reserved-flag guard.

### Placement: dedicated tab or existing tab

By default `pdk spawn` splits the current pane to the right. Use placement flags to organize multi-agent layouts; `--target tab` and `--tab` require `HERDR_WORKSPACE_ID` (exported by Herdr) — live execution fails fast when it is unset or empty, while `--dry-run` stays offline and prints `<workspace_id>` as a placeholder:

```bash
# Dedicated tab for this agent (--tab-label optional; omit for Herdr's default label)
pdk spawn --role "<role>" --target tab [--tab-label "<label>"] \
  --task "<self-contained task instructions>" --wait --json

# Split a companion agent into an existing tab by tab-id or unique label
pdk spawn --role "<role>" --tab "<tab-id|label>" [--direction right|down] \
  --task "<self-contained task instructions>" --wait --json
```

- `pdk spawn` reports `tab_id` in every placement mode (text output: `tab=<id>`; JSON: `tab_id`), plus `tab_label` when set — e.g. from `--target tab --tab-label` or an existing `--tab` match. Chain it for companion agents: pass `tab_id` to the next spawn, e.g. `pdk spawn --role reviewer --tab <tab_id> --direction right ...`. Typical pairs: `coder` + `reviewer`, `planner` + `tech-lead`.
- `--direction` (default `right`) applies to current-pane splits and `--tab` splits; `--target tab` always yields a single root pane.
- Rules: `--branch` cannot combine with any placement flag (`--target`, `--tab`, `--tab-label`, `--direction` — even explicit defaults); `--target tab` rejects `--tab` and explicit `--direction`; `--tab-label` requires `--target tab`; empty `--tab`/`--tab-label` are rejected. `--target pane --tab <id|label>` is valid.
- `--tab` resolves inside the current workspace only: exact `tab_id` first, then a unique exact label — ambiguous labels and empty tabs fail fast; prefer `tab_id` when a label matches multiple tabs.

### Workflow slots and run identity

Prefer `--workflow`/`--slot` over repeating orchestration rules in `--task`: the spawned agent receives `Role instructions -> Workflow context (shared + matching ## for: <slot> section) -> --task`, and workflow context is delivered even when `--task` is omitted.

```bash
# Resolve the role from the workflow's slot binding (slot IDs for issue-to-pr: planner/tech_lead/researcher/coder/reviewer/coordinator)
pdk spawn --workflow "<name>" --slot "<slot>" \
  --run "<run-id>" --wi "<wi-id>" --ref "<external-ref>" --parent-run "<run-id>" --mode fleet|swarm \
  --task "<self-contained task instructions>" --wait --json
```

- `--slot` requires `--workflow`; with `--workflow` + `--slot` the role resolves from the slot binding (a conflicting `--role` fails fast). With `--workflow` + `--role` and no `--slot`, exactly one matching slot is auto-selected, zero matches inject only the shared section, and multiple matches fail fast asking for `--slot`. Omitting both `--role` and `--slot` fails fast.
- `--run`/`--wi`/`--ref`/`--parent-run`/`--mode` record run identity in `state.json` and `SpawnResult`; `--wi`, `--ref`, `--parent-run`, and `--mode` require an active run (`--run` or `--workflow`). IDs must match `^[a-z0-9][a-z0-9._-]{0,63}$` (`--ref` allows any non-empty string up to 256 bytes without control characters). When `--workflow` is given without `--run`, a `run-<unix-hex>-<rand-hex>` ID is auto-generated — reuse the returned `run_id` via `--run` to correlate spawns in the same run; every spawn gets a fresh `attempt_id`.
- `--mode` defaults to the workflow's `default_mode` when unset. `--workflows-dir <dir>` overrides workflow discovery for the spawn.
- Non-native kinds (`pig`, `octet`) fail fast when the resolved workflow context is non-empty — use a Herdr-native kind for workflow spawns.
- `--dry-run` previews resolved role/slot, generated (non-persisted) run/attempt IDs, and planned commands fully offline.

## 3. Run multiple agents in parallel and wait safely

When running multiple Herdr-native agents in parallel and waiting for completion:

- Prefer running `pdk spawn ... --task "..." --wait --json` concurrently (e.g., background jobs + `wait`) rather than `pdk spawn` without `--wait` followed immediately by `herdr agent wait`.
  - Reason: `herdr agent prompt --wait` enforces the `idle -> working -> settled` activity gate, whereas standalone `herdr agent wait` can return immediately if the agent has not transitioned to `working` yet.

## 4. Inspect output and handle `blocked`

Check status and read output before taking any next action:

```bash
pdk list --agents-only
herdr agent read "<agent-name>" --source recent-unwrapped --lines 120
```

A spawned agent can also query its own recorded identity from inside its pane:

```bash
pdk context          # pane_id, role, purpose, workflow, slot, run_id, wi_id, attempt_id, ...
pdk context --json   # machine-readable; honors PADDOCK_STATE_FILE, --state-file overrides
```

`pdk context` resolves `$HERDR_PANE_ID` against `state.json` and verifies the recorded `terminal_id` against the live snapshot, so it requires `HERDR_ENV=1` and fails closed (naming the consulted state file) on untracked panes or stale anchors.

- **`idle` or `done`**: Read the output, verify results (and `git status`/`diff` if code was changed), and summarize for the user.
- **`blocked`**: The child agent is waiting on an approval or question UI. **Do not approve prompts on the user's behalf and do not force-close the pane.** Read the screen and ask the user how to proceed.

## 5. Safely close finished agents

Only close a pane after confirming its status is `idle` or `done` and you have read its output:

```bash
pdk close "<agent-name-or-pane-id>"
```

- `pdk close` refuses to close:
  1. The current calling pane (`$HERDR_PANE_ID`)
  2. Any pane not tracked in `state.json`
  3. Any agent whose status is `working` or `blocked`
- Do **not** pass `--force` unless the user explicitly asks to force-close a pane.
- Do **not** automatically run `git push`, `wt merge`, `wt remove`, or `herdr workspace close` unless the user explicitly requests it.

## Manual role tagging

To attach or remove a role on an already-running pane/agent:

```bash
pdk role set "<pane-id-or-agent-name>" "<role>" --purpose "<short purpose>"
pdk role unset "<pane-id-or-agent-name>"
```
