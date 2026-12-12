# Proposal

## Issue

- Issue: #24
- Design doc: `docs/design/2026-12-12-workflow-definitions-and-run-identity.md` — Stage 3

## What Changes

- Wire `--workflow <name>`, `--slot <slot>`, and `--workflows-dir <dir>` (plus `PADDOCK_WORKFLOWS_DIR`) into `pdk spawn`.
- Resolve bound roles from workflow slot declarations (auto-selecting unique role-to-slot matches, injecting shared-only sections on 0 matches, and failing fast on ambiguous >=2 matches, mismatches, or missing `--role`/`--slot`).
- Auto-generate a collision-safe `run_id` (`run-<unix-hex>-<rand-hex>`) when `--workflow` is given without `--run`, inherit the workflow's `default_mode` when `--mode` is omitted, and treat `--workflow` as an active run for identity flags (`--wi`, `--ref`, `--parent-run`, `--mode`).
- Compose prompts deterministically for Herdr-native agents in `Role instructions -> Workflow context (shared + slot) -> --task` order (delivering `Role -> Workflow` even when `--task` is omitted), and fail fast offline when `--workflow` resolves to non-empty workflow context for non-native kinds (`pig`, `octet`).
- Record `workflow` and `slot` in `state.json`, surface them in `SpawnResult`, and add `terminal_id`-verified `pdk list --workflow <name>` filtering.
- Consolidate `workflows.go` identifier validation onto `ValidateIdentifier` from #23.

## Capabilities

### New Capabilities
- `workflow-spawn`: Workflow-aware `pdk spawn` slot/role resolution, deterministic prompt composition, non-native workflow guards, and `pdk list --workflow` filtering.

### Modified Capabilities
- `run-identity`: Allow `--workflow` (without `--run`) to count as an active run for identity flags and trigger pre-launch `terminal_id` capture.

## Impact

- Affected code:
  - `internal/paddock/spawn.go`, `agents.go`, `snapshot.go`, `workflows.go`, `identity.go` (plus tests).
  - `internal/cli/spawn.go`, `internal/cli/cli.go` (plus CLI tests).
- Dependencies: Depends on #22 (`workflow-definitions`) and #23 (`run-identity`) being merged to `main`. Go standard library only.
- Negative scope (intentionally unchanged):
  - Existing non-workflow `pdk spawn --role ...` behavior (including existing non-native `--task` behavior).
  - `pdk context` (#25 / Stage 4).
  - Starter `.paddock/workflows/issue-to-pr.md`, docs/skill sync, and live E2E verification (#26 / Stage 5).
