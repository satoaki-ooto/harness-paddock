# docs-and-skill Specification

## Purpose

Ensures repository documentation (`docs/workflow/team-development.md`, `README.md`, `AGENTS.md`, `docs/ROADMAP.md`) and the embedded `paddock` agent skill (`skills/paddock/SKILL.md` / `pdk skill print`) stay accurately synchronized with all Phase 2a CLI commands, guardrails, and semantics.

## Requirements

### Requirement: Repository documentation synchronization for Phase 2a
`docs/workflow/team-development.md`, `README.md`, `AGENTS.md`, and `docs/ROADMAP.md` SHALL accurately document all Phase 2a commands and behaviors without contradicting the implemented CLI flags or exit codes.

#### Scenario: Operator docs cover Phase 2a CLI surface and anchor-clearing semantics
- **WHEN** a contributor or agent reads `docs/workflow/team-development.md`, `README.md`, and `AGENTS.md`
- **THEN** each of `docs/workflow/team-development.md`, `README.md`, and `AGENTS.md` accurately describes `pdk verdict record|list`, `pdk memory add|list`, `pdk gate check` (including exit codes `0`/`3`/`1`/`2`), `pdk hook install|uninstall|status|run pre-push`, role-change `terminal_id` anchor clearing (`SetRole` via `pdk role set`), and workflow `gate_<name>` frontmatter declarations

#### Scenario: Roadmap records Phase 2a completion
- **WHEN** a reader inspects `docs/ROADMAP.md`
- **THEN** Phase 2a (Shared Event Ledger, Join Gates & Project Memory) is listed under `## Completed` with links to its Design Doc (`docs/design/2026-12-13-shared-ledger-and-join-gates.md`), Issues #36–#40, and merged PR references

### Requirement: Embedded paddock skill synchronization
`skills/paddock/SKILL.md` (embedded into the `pdk` binary and printed by `pdk skill print`) SHALL accurately document Phase 2a commands, provenance/anchor-clearing behavior, and workflow `gate_<name>` declarations.

#### Scenario: Embedded skill output includes Phase 2a commands and semantics
- **WHEN** a user runs `go run ./cmd/pdk skill print` (or `bin/pdk skill print`)
- **THEN** the output documents `pdk verdict record|list`, `pdk memory add|list`, `pdk gate check`, `pdk hook install|uninstall|status|run pre-push`, `pdk role set` role-change `terminal_id` anchor clearing, and workflow `gate_<name>` declarations
- **AND** `mise run ci` passes cleanly
