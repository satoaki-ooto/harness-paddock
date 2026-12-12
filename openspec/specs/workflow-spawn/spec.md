# workflow-spawn Specification

## Purpose

TBD - created by archiving change 24-workflow-spawn-composition. Update Purpose after archive.

## Requirements

### Requirement: Slot resolution and role binding on pdk spawn
The system SHALL resolve roles and workflow sections when `pdk spawn --workflow <name> [--slot <slot>]` is invoked, honoring `--workflows-dir` over `PADDOCK_WORKFLOWS_DIR` over default sources, and SHALL fail fast offline on invalid or ambiguous combinations.

#### Scenario: Explicit slot resolves bound role and previews composed prompt in dry-run
- **WHEN** `pdk spawn --workflow <name> --slot <slot> [--task "..."] --dry-run --json` is executed
- **THEN** the command exits `0`, emits `dry_run: true` alongside resolved `role`, `workflow`, `slot`, preview `run_id` (`run-<unix-hex>-<rand-hex>`) and `attempt_id` when `--run` is omitted, inherits the workflow's `default_mode` when `--mode` is omitted, and renders the composed prompt in `Role instructions -> Workflow context (shared + slot) -> --task` order inside `planned_commands` (without persisting IDs or calling `herdr`)

#### Scenario: Workflows directory override precedence applies on pdk spawn
- **WHEN** `pdk spawn --workflow <name> --slot <slot> --dry-run --json` is invoked with `--workflows-dir <dir>` or `PADDOCK_WORKFLOWS_DIR=<dir>`
- **THEN** `--workflows-dir` takes precedence over `PADDOCK_WORKFLOWS_DIR`, which takes precedence over default `.paddock/workflows` -> `~/.config/paddock/workflows` discovery

#### Scenario: Workflow counts as an active run for identity flags
- **WHEN** `pdk spawn --workflow <name> --slot <slot> --wi wi-1 --ref "gh:org/repo#12" --dry-run --json` is invoked without `--run`
- **THEN** the command succeeds, auto-generating `run_id` and `attempt_id` rather than rejecting `--wi` / `--ref` as orphan flags

#### Scenario: Workflow with non-empty context delivers prompt even when --task is omitted
- **WHEN** `pdk spawn --workflow <name> --slot <slot>` is invoked without `--task` and the resolved workflow context is non-empty
- **THEN** `pdk spawn` delivers (and includes in `--dry-run` `planned_commands`) the composed `Role instructions -> Workflow context` prompt for Herdr-native agents

#### Scenario: Role without slot resolves unambiguously or injects shared section only
- **WHEN** `pdk spawn --workflow <name> --role <role>` is invoked without `--slot`
- **THEN** if exactly 1 slot binds `<role>`, that slot is selected; if 0 slots bind `<role>`, only the shared workflow section is injected (and `slot` is empty); if 2 or more slots bind `<role>`, the command fails fast offline with a non-zero exit code

#### Scenario: Invalid workflow/slot combinations and non-native workflow prompts fail fast
- **WHEN** both `--role` and `--slot` are omitted, `--slot` is passed without `--workflow`, `--workflow` or `--slot` is explicitly empty, `--slot` and `--role` disagree with the workflow binding, the workflow is unknown/invalid (including missing bound role or undeclared `## for: <slot>`), or `--workflow` resolves to non-empty workflow context for a non-native kind (`pig`, `octet`)
- **THEN** `pdk spawn` fails fast offline with a non-zero exit code and no side effects

#### Scenario: Workflow with empty context and omitted --task skips prompt delivery on native kinds
- **WHEN** `pdk spawn --workflow <name> --role <role>` resolves to 0 matching slots and an empty shared section with `--task` omitted on a Herdr-native kind
- **THEN** `pdk spawn` does not send an initial prompt and omits `herdr agent prompt` from `--dry-run` `planned_commands`

#### Scenario: Empty workflow context is permitted on non-native kinds
- **WHEN** `--workflow <name> --role <role>` resolves to 0 matching slots and an empty shared section on a non-native kind (`pig`, `octet`)
- **THEN** `pdk spawn` succeeds without attempting prompt delivery and records `workflow` (with empty `slot`) in `state.json`

#### Scenario: Non-workflow spawn behavior remains unchanged and clears prior workflow fields
- **WHEN** `pdk spawn --role <role>` is invoked without `--workflow` or `--slot`
- **THEN** existing behavior (including existing `--task` handling on non-native kinds) is unchanged, and any prior `workflow`/`slot` fields on that pane entry in `state.json` are cleared

### Requirement: Workflow metadata recording and pdk list --workflow filtering
The system SHALL record `workflow` and `slot` in `state.json`, surface them in `SpawnResult`, and support `terminal_id`-verified `pdk list --workflow <name>` filtering.

#### Scenario: Live workflow spawn records metadata and surfaces workflow and slot
- **WHEN** a live `pdk spawn --workflow <name> --slot <slot>` succeeds under `HERDR_ENV=1`
- **THEN** `state.json` records `workflow`, `slot`, `run_id`, `attempt_id`, and `terminal_id` (with `slot` empty on 0-slot match), and `SpawnResult` emits `workflow` and `slot` in both JSON and text output

#### Scenario: Live workflow filter returns only verified matching panes and combines with --run
- **WHEN** `pdk list --workflow <name>` (optionally combined with `--run <id>`, `--agents-only`, and `--json`) is evaluated against a snapshot and state file
- **THEN** only live panes whose `workflow == <name>` (AND `run_id == <id>` when `--run` is given) with a matching live `terminal_id` are returned, excluding entries with mismatched `terminal_id`, empty `terminal_id`, or absent pane (unknown/unmatched workflow names simply return 0 matches without error)
