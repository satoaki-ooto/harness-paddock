# Proposal

## Issue

- Issue: #22
- Design doc: `docs/design/2026-12-12-workflow-definitions-and-run-identity.md` — Stage 1

## What Changes

- Add a layered workflow definition loader and validator in `internal/paddock` (`.paddock/workflows/*.md` -> `~/.config/paddock/workflows/*.md`, overridable via `--workflows-dir` and `PADDOCK_WORKFLOWS_DIR`).
- Parse flat `+++`-delimited frontmatter (`name`, `description`, optional `default_mode` defaulting to `fleet`, optional `version`, and `slot_<slot> = "<role>"` bindings) and Markdown body sections (`## for: <slot>`, ignoring headings inside fenced code blocks) using the Go standard library only.
- Validate workflow definitions offline: required fields, valid `default_mode` (`fleet` | `swarm`), strict slot identifier regex (`^[a-z0-9][a-z0-9._-]{0,63}$`), bound role existence against resolved role sources, and ensuring every `## for: <slot>` references a declared slot.
- Add `pdk workflow list [--json]`, `pdk workflow get <name> [--slot <slot>] [--json]`, and `pdk workflow validate [<name>] [--json]` CLI subcommands.

## Capabilities

### New Capabilities
- `workflow-definitions`: Layered discovery, parsing, slot-to-role binding, section filtering, inspection, and offline validation of workflow definition files.

### Modified Capabilities
<!-- None: no existing specs under openspec/specs/ are modified. -->

## Impact

- Affected code:
  - `internal/paddock/` — new workflow loader, frontmatter/section parser, validator, and unit tests.
  - `internal/cli/` — new `workflow` subcommand implementation/tests and top-level dispatch wiring in `cli.go`.
- Dependencies: Go standard library only (no new external dependencies).
- Negative scope (intentionally unchanged):
  - `internal/paddock/roles.go` — existing `DefaultRoleSources` / `LoadRoleSpecsFromSources` and Role TOML schema remain untouched (roles stay workflow-agnostic).
  - `internal/paddock/spawn.go`, `state.go`, `snapshot.go` — untouched in Stage 1 (`--workflow` / `--slot` spawn wiring belongs to #24; identity persistence belongs to #23).
  - `.paddock/workflows/issue-to-pr.md`, `README.md`, `AGENTS.md`, `docs/ROADMAP.md`, and embedded skill — untouched in Stage 1 (belongs to #26).
