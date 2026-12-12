# pane-self-context Specification

## Purpose

TBD - created by archiving change 25-pane-self-context. Update Purpose after archive.

## Requirements

### Requirement: terminal_id-verified pane self-identity lookup
The system SHALL provide `pdk context [--state-file <path>] [--json]` to resolve the calling pane's recorded identity from `state.json` (by `ByPaneID` only, ignoring `ByAgentName`), verified against the live Herdr snapshot's `terminal_id` under `HERDR_ENV=1`. Checks SHALL run in deterministic order: `HERDR_ENV == 1` -> non-empty `$HERDR_PANE_ID` -> load state file -> pane tracked in `ByPaneID` -> fetch live snapshot -> live `terminal_id` non-empty and matches recorded `terminal_id`.

#### Scenario: Valid tracked pane with matching terminal_id returns identity
- **WHEN** `pdk context [--state-file <path>] [--json]` is run under `HERDR_ENV=1` with `$HERDR_PANE_ID` matching a `ByPaneID` entry whose recorded `terminal_id` equals the live snapshot's `terminal_id`
- **THEN** the command exits `0` and emits `pane_id`, `role`, `purpose`, `workflow`, `slot`, `run_id`, `wi_id`, `attempt_id`, `parent_run`, `ref`, and `mode` (JSON omits empty optional strings via `omitempty` except `pane_id` and `role`; text output prints `key=value` lines omitting empty optional fields; errors go to stderr only)

#### Scenario: State file precedence honors --state-file over PADDOCK_STATE_FILE over default
- **WHEN** `--state-file <explicit>` is passed alongside `PADDOCK_STATE_FILE=<env>`, or `--state-file` is omitted with `PADDOCK_STATE_FILE=<env>` set
- **THEN** `pdk context` reads `<explicit>` when `--state-file` is provided, `<env>` when only `PADDOCK_STATE_FILE` is set, and the default state path otherwise

#### Scenario: Unset HERDR_PANE_ID or untracked pane fails naming consulted state path
- **WHEN** `$HERDR_PANE_ID` is unset/empty or not present in `ByPaneID` of the consulted state file
- **THEN** `pdk context` exits non-zero and includes the consulted state file path in the error message

#### Scenario: Stale, missing terminal_id anchor, absent pane, or snapshot error fails closed
- **WHEN** the live snapshot lookup fails, the pane is absent from the snapshot, the recorded `terminal_id` is empty (including legacy `{role, purpose}` entries without an anchor), or the recorded `terminal_id` differs from the live snapshot's `terminal_id`
- **THEN** `pdk context` exits non-zero with a stale-identity / snapshot error (including the consulted state path) and emits no identity fields

#### Scenario: Outside Herdr fails closed
- **WHEN** `HERDR_ENV != 1`
- **THEN** `pdk context` exits non-zero without emitting unverified identity fields
