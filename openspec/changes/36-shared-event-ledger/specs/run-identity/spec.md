# Run Identity (Delta for Role-Change Anchor Clearing)

## MODIFIED Requirements

### Requirement: Backward-compatible state persistence with terminal_id anchor
The system SHALL persist identity and lineage metadata (`run_id`, `wi_id`, `attempt_id`, `parent_run`, `ref`, `mode`, `terminal_id`, `workflow`, and `slot`) in `state.json` while remaining backward-compatible with existing `{role, purpose}` files, preserving identity fields across `pdk role set` while clearing `terminal_id` when `Role` changes to a different role, and replacing the full entry on `pdk spawn`.

#### Scenario: Legacy state file loads, reserved workflow/slot fields round-trip, and role set preserves identity
- **WHEN** an existing `state.json` containing only `{role, purpose}` is loaded, a state file with `workflow` and `slot` fields is loaded and saved, or `pdk role set` is run on a pane that already has recorded `run_id` and `attempt_id`
- **THEN** loading succeeds without error, `workflow` and `slot` fields are preserved across save/load, and `pdk role set` updates `role` and `purpose` without erasing existing identity/lineage fields (clearing `terminal_id` when `role` changes to a different role and preserving `terminal_id` when only `purpose` changes)

#### Scenario: Role set changing role clears terminal_id while preserving run_id and identity fields
- **WHEN** `pdk role set` is run on a pane or agent entry that already has a recorded `role`, `terminal_id`, `run_id`, and other identity fields, and assigns a different `role`
- **THEN** `pdk role set` updates `role` and `purpose`, clears `terminal_id`, and preserves `run_id`, `wi_id`, `attempt_id`, `parent_run`, `ref`, `mode`, `workflow`, and `slot` — causing `pdk context` to fail closed and `pdk list --run <id>` to exclude the pane via filtering rather than returning an error

#### Scenario: Role set changing only purpose preserves terminal_id and identity fields
- **WHEN** `pdk role set` is run on an anchored entry with the same `role` and a different `purpose`
- **THEN** `pdk role set` updates `purpose` while preserving `terminal_id` and all recorded identity/lineage/workflow fields

#### Scenario: Spawn replaces pane state entry completely
- **WHEN** `pdk spawn` runs without `--run` and without `--workflow` on a pane ID that previously held a `run_id` or `workflow` in `state.json`
- **THEN** `pdk spawn` replaces the pane's `RoleMeta` entry completely so stale identity/workflow fields (`run_id`, `wi_id`, `attempt_id`, `parent_run`, `ref`, `mode`, `terminal_id`, `workflow`, `slot`) are cleared

#### Scenario: Live spawn with --run captures terminal_id before launching agent and fails closed on lookup error
- **WHEN** a live `pdk spawn --run <id> ...` runs under `HERDR_ENV=1`
- **THEN** `paddock` captures the target pane's `terminal_id` from `herdr api snapshot` before launching the agent, persists it alongside identity fields in `state.json`, and emits the active identity fields in `SpawnResult` (JSON and text); if snapshot lookup fails or the pane has no `terminal_id`, `pdk spawn` fails closed before launching the agent

#### Scenario: Live spawn with --workflow captures terminal_id before launching agent and fails closed on lookup error
- **WHEN** a live `pdk spawn --workflow <name> ...` (without `--run`) runs under `HERDR_ENV=1`
- **THEN** `paddock` auto-generates `run_id` and `attempt_id`, captures the target pane's `terminal_id` from `herdr api snapshot` before launching the agent, persists them alongside `workflow`/`slot` in `state.json`, and emits the active fields in `SpawnResult`; if snapshot lookup fails or the pane has no `terminal_id`, `pdk spawn` fails closed before launching the agent
