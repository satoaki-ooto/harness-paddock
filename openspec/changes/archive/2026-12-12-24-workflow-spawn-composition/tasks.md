# Tasks

## 0. Pre-Apply Sync (Completed)

- [x] 0.1 Add `MODIFIED` delta at `openspec/changes/24-workflow-spawn-composition/specs/run-identity/spec.md` so `--workflow` (without `--run`) counts as an active run for identity flags and triggers pre-launch `terminal_id` capture, then run `openspec validate 24-workflow-spawn-composition --strict`. 検証: `openspec validate 24-workflow-spawn-composition --strict`

## 1. Workflow Prompt Composition, Run ID Generation & Consolidation (`internal/paddock`)

- [x] 1.1 Add `GenerateRunID()` (`run-<unix-hex>-<rand-hex>`) in `internal/paddock/identity.go`, consolidate `workflows.go` onto `ValidateIdentifier`, and add `ComposeWorkflowPrompt` in `internal/paddock/agents.go`. 検証: `go test -v ./internal/paddock -run 'TestGenerateRunID|TestComposeWorkflowPrompt'`
- [x] 1.2 Wire `Workflow`, `Slot`, and `WorkflowsDir` into `SpawnRequest`/`SpawnResult` in `internal/paddock/spawn.go`: resolve slot/role bindings, inherit `default_mode`, auto-generate `run_id`, enforce fail-fast guards (including non-native workflow context), compose prompts when `workflowContext != "" || task != ""`, and persist `workflow`/`slot` in `state.json`. 検証: `go test -v ./internal/paddock -run TestSpawnWorkflow`

## 2. `pdk list --workflow` & CLI Flag Wiring

- [x] 2.1 Add `Workflow` to `Filter` and `terminal_id`-verified workflow filtering in `internal/paddock/snapshot.go`. 検証: `go test -v ./internal/paddock -run TestFilterWorkflow`
- [x] 2.2 Wire `--workflow`, `--slot`, `--workflows-dir` in `internal/cli/spawn.go` and `--workflow` in `internal/cli/cli.go`, with CLI tests `TestSpawnWorkflowCLI*` and `TestListWorkflowFilterCLI*`. 検証: `go test -v ./internal/cli -run 'TestSpawnWorkflowCLI|TestListWorkflowFilterCLI'`

## 3. Verification

- [x] 3.1 Verify full test suite and build pass offline. 検証: `mise run ci`

## Workflow follow-up

- Re-check against merged Wave 1 (#22/#23) and add `MODIFIED` delta for `run-identity` before Track B1 reviewer gate.
- N4 (deferred): `--slot` alone without `--workflow` or `--role` reports `--role is required` at CLI parse time instead of `--slot requires --workflow`.
- N5 (deferred): `resolveWorkflowBinding` and `GetRoleSpecFromSources` each call `LoadRoleSpecsFromSources`, so role TOMLs are read twice per workflow spawn; share the loaded specs if it ever matters.
