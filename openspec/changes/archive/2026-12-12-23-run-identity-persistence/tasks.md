# Tasks

## 1. Identity Validation, Generation & State Schema (`internal/paddock`)

- [x] 1.1 Implement `ValidateIdentifier` (`^[a-z0-9][a-z0-9._-]{0,63}$`), `ref` validation (non-empty, <=256 bytes, no ASCII control chars), `mode` validation (`fleet` | `swarm`), orphan-flag dependency checks, and `crypto/rand`-backed `attempt_id` generation (`att-<unix-hex>-<rand-hex>`) in `internal/paddock/identity.go` with tests `TestValidateIdentity*` and `TestGenerateAttemptID*` in `identity_test.go`. 検証: `go test -v ./internal/paddock -run 'TestValidateIdentity|TestGenerateAttemptID'`
- [x] 1.2 Extend `RoleMeta` in `internal/paddock/state.go` with optional `workflow`, `slot`, `run_id`, `wi_id`, `attempt_id`, `parent_run`, `ref`, `mode`, and `terminal_id` fields, update `SetRole` to preserve existing identity fields, add `SetRoleMeta` for full entry replacement, and add `TestStateIdentity*` tests in `internal/paddock/state_test.go` covering legacy load, `workflow`/`slot` round-trip, `SetRole` preservation, and `SetRoleMeta` replacement. 検証: `go test -v ./internal/paddock -run TestStateIdentity`

## 2. Spawn Identity Wiring & `pdk list --run` Filtering

- [x] 2.1 Wire identity fields into `SpawnRequest` / `SpawnResult` in `internal/paddock/spawn.go`, enforce offline validation before side effects, emit preview identity fields with `dry_run: true` in `--dry-run` (without invoking `herdr` or setting `terminal_id`), capture `terminal_id` before `launchAgent` on live `--run` spawns (failing closed on missing/failed snapshot), and persist full `RoleMeta` via `SetRoleMeta` (clearing stale identity on non-`--run` spawns), with tests `TestSpawnIdentity*` in `spawn_test.go`. 検証: `go test -v ./internal/paddock -run TestSpawnIdentity`
- [x] 2.2 Add `RunID` to `Filter` and `terminal_id`-verified run filtering in `BuildEntries` / `FilterEntries` (`internal/paddock/snapshot.go`) excluding entries with mismatched, missing, or absent-pane `terminal_id`, with fixture tests `TestFilterRunID*` in `snapshot_test.go`. 検証: `go test -v ./internal/paddock -run TestFilterRunID`
- [x] 2.3 Wire `--run`, `--wi`, `--ref`, `--parent-run`, `--mode` flags and text/JSON output formatting in `internal/cli/spawn.go`, and wire `--run` filter flag in `internal/cli/cli.go`, with CLI tests `TestSpawnIdentityCLI*` and `TestListRunFilterCLI*` (including `--run` + `--agents-only` + `--json`). 検証: `go test -v ./internal/cli -run 'TestSpawnIdentityCLI|TestListRunFilterCLI'`

## 3. Verification

- [x] 3.1 Verify full test suite and build pass offline. 検証: `mise run ci`

## Workflow follow-up

- In Stage 3 (#24), add a `MODIFIED` delta for `run-identity` so `--workflow` also counts as an active run (allowing `--wi`/`--ref`/`--parent-run`/`--mode` with `--workflow` without `--run`), and consolidate `workflows.go` onto `ValidateIdentifier`.
- Record any deferred nits or micro-decisions affecting Stage 3 (#24) and Stage 4 (#25) before closing reviewer/tech-lead sessions.
- Deferred reviewer nits:
  - N1: on live `--run` spawns, a pane created by `ensureTargetPane` is left behind (unclosed, no agent launched) when the `terminal_id` snapshot lookup fails before `launchAgent`; decide in a follow-up whether to close the orphaned pane or document the behavior.
  - N4: add CLI text-mode coverage for live `pdk spawn --run` output and `pdk list --run --agents-only` (text table) in a follow-up; current CLI tests cover the dry-run/JSON paths.
  - N5: when #24 invokes `paddock.Spawn` from workflow resolution, populate the `*Set` explicit-flag fields on `SpawnRequest` consistently (or deliberately bypass them) so empty-value validation keeps failing fast.
