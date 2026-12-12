# Proposal

## Issue

- Issue: #23
- Design doc: `docs/design/2026-12-12-workflow-definitions-and-run-identity.md` — Stage 2

## What Changes

- Add Run / Work Item / Attempt identity validation and collision-safe `attempt_id` generation (`att-<unix-hex>-<rand-hex>` via `crypto/rand`) in `internal/paddock`, enforcing `^[a-z0-9][a-z0-9._-]{0,63}$` for IDs, non-empty <=256-byte no-control-char rules for `--ref`, `fleet|swarm` for `--mode`, and active-run flag dependencies.
- Extend `state.json` `RoleMeta` backward-compatibly with `run_id`, `wi_id`, `attempt_id`, `parent_run`, `ref`, `mode`, `terminal_id` (liveness/reuse anchor), plus reserved optional `workflow` and `slot` fields (enabling Stage 3 #24 and Stage 4 #25 to run in parallel).
- Update `SetRole` so `pdk role set` updates `role` and `purpose` without erasing recorded identity/lineage fields.
- Extend `pdk spawn` with `--run`, `--wi`, `--ref`, `--parent-run`, and `--mode`, emitting preview identity fields in offline `--dry-run` (without invoking `herdr` or mutating `state.json`), and recording `terminal_id` (from `herdr api snapshot`) alongside identity metadata on live spawns.
- Extend `pdk list` with `--run <id>` filtering that excludes entries whose recorded `terminal_id` mismatches the live snapshot, is missing on an identity-bearing entry, or whose pane is absent from the snapshot.

## Capabilities

### New Capabilities
- `run-identity`: Validation, generation, `terminal_id`-anchored persistence, and `pdk list --run` filtering for Run / Work Item / Attempt execution identity and lineage.

### Modified Capabilities
<!-- None: no existing specs under openspec/specs/ are modified. -->

## Impact

- Affected code:
  - `internal/paddock/` — new identity validation/generation module, backward-compatible `RoleMeta` / `SetRole` updates in `state.go`, spawn request/result/anchor capture in `spawn.go`, and `terminal_id`-verified `--run` filtering in `snapshot.go` (plus unit tests).
  - `internal/cli/` — new identity flags and output formatting in `spawn.go`, and `--run` filter flag wiring in `cli.go` (plus CLI tests).
- Dependencies: Go standard library only (`crypto/rand`, `regexp`, etc.).
- Negative scope (intentionally unchanged):
  - `internal/paddock/roles.go` — Role TOMLs remain untouched.
  - `internal/paddock/close.go` and non-identity `pdk list` role matching — existing managed-pane and role display behavior remain untouched.
  - `pdk spawn --workflow` / `--slot` and `pdk list --workflow` — belongs to #24 (Stage 3).
  - `pdk context` — belongs to #25 (Stage 4).
  - Garbage-collecting orphaned `state.json` entries — explicitly out of scope.
