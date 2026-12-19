---
name: paddock
description: "Orchestrate role-assigned coding agents across Herdr panes and worktrunk (wt) worktrees using pdk / pdkctl. Use when the user asks to inspect running agents/roles, spawn role-based child agents (claude, agy, codex, devin, droid, pi, pig, octet), delegate worktree tasks with roles or workflow slots, or safely close finished paddock-managed agents. Requires HERDR_ENV=1."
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
  - **Herdr-native (`herdr-agent`)**: `claude`, `agy`, `codex`, `devin`, `droid`, `pi` — support `--task`, `--wait`, and `herdr agent read`/`prompt`. `codex` supports `--model` but rejects `--effort` (matching `devin`).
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
- **`blocked`**: The child agent is waiting on an approval or question UI. **Do not approve prompts on the user's behalf and do not force-close the pane.** Read the screen and ask the user how to proceed. The human answers the prompt directly; after the interaction, record one structured approval observation per the Phase 2b procedure in Section 7 (`pdk approval record`).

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

## 6. Record verdicts, memory & enforce join gates (Phase 2a)

`pdk` keeps an append-only per-run event ledger under XDG state (`$XDG_STATE_HOME/paddock/ledger`, default `~/.local/state/paddock/ledger`; override with `PADDOCK_LEDGER_DIR` or `--ledger-dir`) at `<repo-key>/runs/<run_id>/events/`. `<repo-key>` derives from the canonical `git rev-parse --git-common-dir`, so normal repos and linked `wt` worktrees share the same ledger.

- **Verdicts (facts)**: inside a spawned Herdr pane, record gate verdicts with `pdk verdict record --sha <SHA|HEAD> --result pass|fail [--target wi|spec|final] [--summary "..."]` — this binds `provenance: "verified"` to the pane's verified `run_id`/`role`/`slot`/`attempt_id` and live `terminal_id` anchor, and fails closed on untracked or stale panes; explicit `--run`/`--role` outside Herdr record `provenance: "asserted"` instead. Read them back with `pdk verdict list --run <id> [--wi <id>] [--sha <sha>] [--json]`.
- **Memory (derived notes)**: `pdk memory add --type decision|nit|handoff --body "..." [--ref <ref>...]` and `pdk memory list [--run <id>] [--wi <id>] [--type <t>] [--json]` persist advisory notes (deferred nits, mid-phase decisions, handoff context). Memory never feeds gate evaluation, and `pdk verdict list` never returns it (and vice versa).
- **Join gates**: `pdk gate check --run <id> --sha <SHA|HEAD> [--wi <id>] [--workflow <name> --gate <name> | --require <role>:pass ...] [--allow-asserted] [--json]` exits `0` on pass, `3` on gate failure, `1` on runtime error, `2` on usage error. It counts only the latest `verified` `fleet` verdict per required `<role>:pass` on the exact commit SHA unless `--allow-asserted` is passed; requirement precedence is `--require` > `--workflow`+`--gate` > default `reviewer:pass`. Workflows declare named gates in `+++` frontmatter as `gate_<name> = ["<role>:pass", ...]` (validated by `pdk workflow validate`, surfaced by `pdk workflow get --json` under `gates`).
- **Opt-in pre-push hook**: `pdk hook install pre-push` installs a paddock-managed `.git/hooks/pre-push` (refuses to overwrite non-paddock hooks; honors `core.hooksPath`); `pdk hook status|uninstall pre-push` inspect/remove it, and git invokes `pdk hook run pre-push`. When a run is active it evaluates the push gate on every non-deletion pushed tip SHA without `--allow-asserted`: a verified pane supplies its active workflow so a declared `gate_push` applies, while `PADDOCK_RUN_ID`-only activation outside a verified pane has an unknown workflow and falls back to the default `reviewer:pass`. Any failing ref aborts the push; pushes with no active run pass through; stale/unanchored tracked run panes or `PADDOCK_RUN_ID` mismatches fail closed.
- **Role relabel clears the anchor**: `pdk role set <target> <role>` with a **pane-ID target** (ID containing `:`, the `ByPaneID` entry that `pdk context`/`pdk hook`/`pdk list` verify) assigning a *different* role clears the recorded `terminal_id` anchor (run identity fields are preserved) — the pane then fails closed in `pdk context`, `pdk list --run/--workflow`, and `pdk hook run pre-push` until it is re-spawned; purpose-only updates keep the anchor. An agent-name target updates only the `ByAgentName` entry and leaves a spawned pane's `ByPaneID` anchor untouched.

## 7. Record approval observations (Phase 2b)

`pdk approval record|list` keeps a user-wide, append-only approval-observation stream of versioned events at `<ledger-root>/approvals/events/`, isolated from run ledgers and join gates. Use it to capture what an approval prompt offered, what was recommended, and what the human chose — evidence for external retrospectives, never authorization.

- **Human control first**: the human answers approval prompts directly; never send approval keys on their behalf and never treat a past decision as authorization for a new request.
- **Record once after the interaction**: `pdk approval record [--repo-context] [--ledger-dir DIR] [--json] < payload.json` — one JSON payload on stdin. The scalar fields `kind`, `harness`, `request_kind`, `operation`, `recommendation`, `choice`, and `choice_source` are closed enumerations — as are each `offered` option's `choice`/`match` and the `effective_scope` dimensions (`duration`, `match`, `target`) — while optional `subject` is a structured object whose `run_id`/`role` identifiers are regex-validated rather than enum-checked. `offered` is required: `null` = missed/partially seen, `[]` = confirmed no options, nonempty array = full canonically ordered option list.
- **Preserve unknowns**: when only resumed work is visible, leave `choice`, `choice_source`, and unconfirmed `effective_scope` dimensions `"unknown"`; never ask follow-up questions just to complete a record, and never assume effective permission from an offered option or a confirmed choice alone.
- **No raw content**: keep raw commands, arguments, filesystem paths, dialog text, and rule strings out of approval CLI arguments, stored records, and Memory — map unfamiliar UI concepts to `unknown` and omit unrepresentable details.
- **Optional Memory link**: when a run exists, `pdk memory add --run <id> --type decision|nit|handoff --body "..." --ref <event_id>` links a non-sensitive note to the approval `event_id` (`apv-<unixnano>-<16hex>`); Memory stays advisory and never feeds gates.
- **Failures**: exit `2` = validation rejection (nothing written, rejected input never echoed); exit `1` = write/runtime failure. Surface the failure visibly without blind retries, and never repeat or undo the human's action.
- **Read back**: `pdk approval list [--ledger-dir DIR] [--json]` returns all observations under the ledger root in `(ts, event_id)` order — no run, pane, or Herdr connection required.
- In-run observations may include explicit `subject` (`run_id`, `role`) and opt in to `--repo-context` (opaque `rc1-<32hex>` key, requires a git checkout); out-of-run prompts omit both. Full procedure and reference walkthroughs: `docs/workflow/team-development.md` "Approval Observation Procedure (Phase 2b)".

## Manual role tagging

To attach or remove a role on an already-running pane/agent:

```bash
pdk role set "<pane-id-or-agent-name>" "<role>" --purpose "<short purpose>"
pdk role unset "<pane-id-or-agent-name>"
```
