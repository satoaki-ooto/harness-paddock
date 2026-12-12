# Design

## Inherited decisions

- `docs/design/2026-12-12-workflow-definitions-and-run-identity.md` — Key Design Decisions:
  - Ticket tracking boundary (optional opaque `ref`, never synced)
  - Identifier granularity & strict syntax (`^[a-z0-9][a-z0-9._-]{0,63}$`, `ref` <= 256 bytes without control chars)
  - Child identity resolution (`$HERDR_PANE_ID` + `state.json` + `terminal_id` anchor, fail-closed on mismatch)
  - Fleet vs Swarm coexistence boundary (`--mode swarm` accepted and recorded as metadata only in Phase 1)
  - Threat model (accidental drift prevention; identity is not an authorization boundary)

## Decisions

1. **Collision-safe `attempt_id` format & public `ValidateIdentifier`**: Export `ValidateIdentifier(string) error` enforcing `^[a-z0-9][a-z0-9._-]{0,63}$` in `internal/paddock/identity.go` (Stage 3 #24 will also reuse this from `workflows.go`). Generate `attempt_id` as `att-<unix-hex>-<rand-hex>` using `time.Now().Unix()` in lowercase hex and 4 random bytes from `crypto/rand`.
2. **Reserve optional `workflow` and `slot` fields in `RoleMeta` now**: Include `Workflow string` (`json:"workflow,omitempty"`) and `Slot string` (`json:"slot,omitempty"`) in `RoleMeta` during Stage 2 so Stage 3 (#24) and Stage 4 (#25) can be implemented in parallel without `state.go` merge conflicts.
3. **`SetRole` preservation vs `SetRoleMeta` full replacement**: Update `SetRole` in `internal/paddock/state.go` to preserve existing identity/lineage/anchor fields when updating `Role` and `Purpose`. Add `SetRoleMeta` for `spawn.go` (`recordRoleState`) so every `pdk spawn` replaces the pane's entry completely (preventing stale `run_id` retention on non-`--run` spawns).
4. **Capturing `terminal_id` only when `--run` is active, before `launchAgent`**: In `executeSpawn`, when `req.RunID != ""`, capture `terminal_id` for `target.paneID` from `FetchSnapshot` *after* `ensureTargetPane` and *before* `launchAgent`. If snapshot lookup fails or `terminal_id` is empty, return an error immediately (fail-closed) without launching an untracked agent. `--dry-run` and non-`--run` spawns do not invoke `FetchSnapshot` for anchoring.
5. **Disjoint Work Item boundaries**:
   - WI-1 (`internal/paddock/identity.go`, `identity_test.go`, `internal/paddock/state.go`, `state_test.go`): ID/ref/mode validation, `attempt_id` generator, extended `RoleMeta`, `SetRole` preservation, `SetRoleMeta` replacement, and unit tests.
   - WI-2 (`internal/paddock/spawn.go`, `spawn_test.go`, `internal/paddock/snapshot.go`, `snapshot_test.go`, `internal/cli/spawn.go`, `internal/cli/cli.go`): `SpawnRequest`/`SpawnResult` identity wiring, `--dry-run`, pre-launch `terminal_id` capture, `Filter.RunID` + `BuildEntries`/`FilterEntries` `terminal_id` verification, and CLI/unit tests (depends on WI-1).

## Risks / Trade-offs

- **Concurrent `state.json` read-modify-write during parallel spawns** -> Existing behavior in `spawn.go` (`LoadState` -> `SaveState` via atomic rename). Out of scope to add file locking in Stage 2; Phase 2's 1-event-1-file ledger avoids this contention for high-frequency events.
- **Extra `herdr api snapshot` call during live `--run` spawns** -> Only executed when `--run` is set on live spawns (never on `--dry-run` or non-`--run` spawns), and placed before `launchAgent` so lookup failures never leave an unmanaged agent running.

## Escalation

<!-- Empty. Record here and stop if implementation hits a Design Doc Revisit Trigger. -->
