# workflow-definitions Specification (Delta)

## MODIFIED Requirements

### Requirement: Flat frontmatter and slot section parsing
The system SHALL parse `+++`-delimited flat frontmatter (`name`, `description`, optional `default_mode` defaulting to `fleet`, optional `version`, `slot_<slot> = "<role>"` bindings, and optional `gate_<name> = ["<role>:<result>", ...]` string array declarations) and Markdown body sections split by top-level `## for: <slot>` headings while ignoring headings inside fenced code blocks.

#### Scenario: Inspecting a specific slot returns bound role and scoped sections
- **WHEN** `pdk workflow get sample --slot reviewer` (text or `--json`) is executed on a workflow containing shared guidance, `## for: reviewer`, `## for: coder`, and a fenced code block containing `## for: reviewer`
- **THEN** the output returns the role bound to `slot_reviewer` and includes only the shared section plus the real `## for: reviewer` section, excluding `## for: coder` and leaving fenced code blocks intact

#### Scenario: Inspecting a workflow without a slot returns full metadata and body
- **WHEN** `pdk workflow get sample` is executed without `--slot`
- **THEN** the output returns workflow metadata (`name`, `scope`, `default_mode`, `description`, `path`), all slot-to-role bindings, any declared gate requirements, and the workflow body

#### Scenario: Inspecting a workflow with gate_<name> declarations surfaces parsed gates map in JSON
- **WHEN** `pdk workflow get sample --json` is executed on a workflow declaring `gate_integrate = ["reviewer:pass"]` and `gate_push = ["reviewer:pass", "tech-lead:pass"]`
- **THEN** the JSON output includes `"gates": {"integrate": ["reviewer:pass"], "push": ["reviewer:pass", "tech-lead:pass"]}`

#### Scenario: Unknown workflow or undeclared slot fails fast
- **WHEN** `pdk workflow get <unknown>` or `pdk workflow get sample --slot undeclared` is executed
- **THEN** the command exits non-zero with a descriptive error message

### Requirement: Offline workflow validation
The system SHALL validate workflow definitions offline via `pdk workflow validate [<name>] [--json]` without requiring `HERDR_ENV=1`, including validating all `gate_<name>` declarations.

#### Scenario: Valid workflow definitions pass validation in text and JSON
- **WHEN** `pdk workflow validate`, `pdk workflow validate <name>`, or `pdk workflow validate --json` is run on valid definitions whose slot bindings and `gate_<name>` declarations all reference existing roles with `<result>` equal to `pass`
- **THEN** the command exits `0` and emits validation results (structured JSON when `--json` is set)

#### Scenario: Missing required frontmatter, invalid name/slot identifier, or invalid mode fails validation
- **WHEN** a workflow omits `name` or `description`, sets `name` or any slot name to a value violating `^[a-z0-9][a-z0-9._-]{0,63}$`, or sets `default_mode` to a value other than `fleet` or `swarm`
- **THEN** `pdk workflow validate` exits non-zero with an actionable error naming the workflow and violation

#### Scenario: Missing bound role or undeclared slot section fails validation
- **WHEN** a `slot_<slot>` binding references a role absent from configured role sources (`--roles-dir` / `PADDOCK_ROLES_DIR` / project / global) or a `## for: <slot>` heading references an undeclared slot
- **THEN** `pdk workflow validate` exits non-zero with an actionable error identifying the missing role or undeclared slot

#### Scenario: Invalid gate_<name> frontmatter type, empty array, duplicates, invalid gate name, unknown role, or non-pass result fails validation
- **WHEN** a workflow declares a `gate_<name>` key whose value is not a string array (e.g. a plain string), is an empty array (`[]`), contains duplicate entries, has `<name>` violating `^[a-z0-9][a-z0-9._-]{0,63}$`, has `<role>` (split on the last `:`) not present in the configured Role TOML names (`roleNameSet`), or has `<result>` other than `pass`
- **THEN** `pdk workflow validate` exits non-zero with an actionable error identifying the workflow, gate, and violation
