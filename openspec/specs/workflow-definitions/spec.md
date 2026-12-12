# workflow-definitions Specification

## Purpose

Layered discovery, `+++` frontmatter parsing, slot-to-role binding, `## for: <slot>` section filtering, inspection, and offline validation of workflow definition files (`.paddock/workflows/*.md` -> `~/.config/paddock/workflows/*.md`) via `pdk workflow list`, `pdk workflow get`, and `pdk workflow validate`.

## Requirements

### Requirement: Layered workflow discovery and precedence
The system SHALL discover workflow definition files (`*.md`) in project-over-global priority order (`.paddock/workflows/` ascending from the working directory, then `~/.config/paddock/workflows/`), keyed by the frontmatter `name` field, and SHALL honor `--workflows-dir` over `PADDOCK_WORKFLOWS_DIR` over default sources.

#### Scenario: Project workflow overrides same-named global workflow
- **WHEN** a valid workflow file exists at `.paddock/workflows/sample.md` and a same-named file exists at `~/.config/paddock/workflows/sample.md`
- **THEN** `pdk workflow list --json` reports a single `sample` entry with `scope: "project"` pointing to the project file path

#### Scenario: List displays required fields in both text and JSON offline
- **WHEN** `pdk workflow list` and `pdk workflow list --json` are run without `HERDR_ENV=1`
- **THEN** both formats display each discovered workflow's `name`, `scope`, `default_mode`, `description`, and `path`

#### Scenario: Explicit directory overrides default discovery
- **WHEN** `--workflows-dir <dir>` (or `PADDOCK_WORKFLOWS_DIR=<dir>` when `--workflows-dir` is omitted) is supplied
- **THEN** `pdk workflow list --json` discovers workflows only from `<dir>` without requiring `HERDR_ENV=1`

### Requirement: Flat frontmatter and slot section parsing
The system SHALL parse `+++`-delimited flat frontmatter (`name`, `description`, optional `default_mode` defaulting to `fleet`, optional `version`, and `slot_<slot> = "<role>"` bindings) and Markdown body sections split by top-level `## for: <slot>` headings while ignoring headings inside fenced code blocks.

#### Scenario: Inspecting a specific slot returns bound role and scoped sections
- **WHEN** `pdk workflow get sample --slot reviewer` (text or `--json`) is executed on a workflow containing shared guidance, `## for: reviewer`, `## for: coder`, and a fenced code block containing `## for: reviewer`
- **THEN** the output returns the role bound to `slot_reviewer` and includes only the shared section plus the real `## for: reviewer` section, excluding `## for: coder` and leaving fenced code blocks intact

#### Scenario: Inspecting a workflow without a slot returns full metadata and body
- **WHEN** `pdk workflow get sample` is executed without `--slot`
- **THEN** the output returns workflow metadata (`name`, `scope`, `default_mode`, `description`, `path`), all slot-to-role bindings, and the workflow body

#### Scenario: Unknown workflow or undeclared slot fails fast
- **WHEN** `pdk workflow get <unknown>` or `pdk workflow get sample --slot undeclared` is executed
- **THEN** the command exits non-zero with a descriptive error message

### Requirement: Offline workflow validation
The system SHALL validate workflow definitions offline via `pdk workflow validate [<name>] [--json]` without requiring `HERDR_ENV=1`.

#### Scenario: Valid workflow definitions pass validation in text and JSON
- **WHEN** `pdk workflow validate`, `pdk workflow validate <name>`, or `pdk workflow validate --json` is run on valid definitions whose slot bindings all reference existing roles
- **THEN** the command exits `0` and emits validation results (structured JSON when `--json` is set)

#### Scenario: Missing required frontmatter, invalid name/slot identifier, or invalid mode fails validation
- **WHEN** a workflow omits `name` or `description`, sets `name` or any slot name to a value violating `^[a-z0-9][a-z0-9._-]{0,63}$`, or sets `default_mode` to a value other than `fleet` or `swarm`
- **THEN** `pdk workflow validate` exits non-zero with an actionable error naming the workflow and violation

#### Scenario: Missing bound role or undeclared slot section fails validation
- **WHEN** a `slot_<slot>` binding references a role absent from configured role sources (`--roles-dir` / `PADDOCK_ROLES_DIR` / project / global) or a `## for: <slot>` heading references an undeclared slot
- **THEN** `pdk workflow validate` exits non-zero with an actionable error identifying the missing role or undeclared slot
