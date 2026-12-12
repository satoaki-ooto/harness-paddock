# Design

## Inherited decisions

- `docs/design/2026-12-12-workflow-definitions-and-run-identity.md` — Key Design Decisions:
  - Role-to-Workflow decoupling
  - Non-native kinds (`pig` / `octet`) with `--workflow` (fail fast on non-empty workflow context; leave existing `--task` behavior unchanged)
  - Identifier granularity & strict syntax (`run-<unix-hex>-<rand-hex>`)

## Decisions

1. **Deterministic prompt separator**: Add `ComposeWorkflowPrompt(roleInstructions, workflowContext, task string) string` in `internal/paddock/agents.go` using the existing `"\n\n---\n\n"` separator between non-empty sections (`Role` -> `Workflow` -> `Task`), guaranteeing byte-identical output to `ComposePrompt` when `workflowContext == ""`. `workflowContext` itself is produced by the same section-joining helper used by `pdk workflow get --slot` (shared + `"\n\n"` + slot section when both are non-empty).
2. **Deliver prompt strictly when `workflowContext != "" || task != ""`**: Update both `submitInitialTask` and `buildDryRunResult` in `internal/paddock/spawn.go` to check `workflowContext != "" || req.Task != ""` (preserving backward compatibility where `--task ""` without workflow sends no prompt), while placing the non-native workflow guard (`!p.HerdrNative && workflowContext != ""`) in `resolveSpawnConfig` (fail-fast before any side effects).
3. **Consolidate identifier validation & anchor helper**: Replace `isValidWorkflowIdent` in `workflows.go` with `ValidateIdentifier` from `identity.go`, add `GenerateRunID()` (`run-<unix-hex>-<rand-hex>` via `crypto/rand`), and reuse the shared `terminal_id` anchor check helper from `state.go`/`snapshot.go`. Cross-workflow consistency within an existing `run_id` is out of scope for Phase 1.
4. **Sync with Wave 1 archive before apply**: Once #22 and #23 merge and archive into `openspec/specs/`, add the `MODIFIED` delta for `openspec/specs/run-identity/spec.md` allowing `--workflow` as an active run, and verify `workflows.go`/`identity.go`/`spawn.go` signatures before running `reviewer` and `coder`.

## Risks / Trade-offs

- **Wave 1 API adjustments** -> Re-check exported signatures in `workflows.go`, `identity.go`, `state.go`, and `spawn.go` once #22/#23 merge.
- **Minor `internal/cli/cli.go` merge overlap with #25** -> Rebase whichever of #24/#25 merges second.

## Escalation

<!-- Empty. Record here and stop if implementation hits a Design Doc Revisit Trigger. -->
