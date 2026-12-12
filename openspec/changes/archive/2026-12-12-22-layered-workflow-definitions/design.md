# Design

## Inherited decisions

- `docs/design/2026-12-12-workflow-definitions-and-run-identity.md` — Key Design Decisions:
  - Execution model (Engine vs External Foundation)
  - Workflow definition format (`+++`-delimited flat frontmatter + `## for: <slot>` Markdown sections)
  - Role-to-Workflow decoupling
  - Identifier granularity & strict syntax (`workflow` and `slot` match `^[a-z0-9][a-z0-9._-]{0,63}$`)

## Decisions

1. **Reuse `roles.go` unexported TOML helpers without modifying `roles.go`**: Because `workflows.go` lives in the same `paddock` package, call existing unexported flat TOML parsing helpers in `roles.go` directly without editing `roles.go`. Keys prefixed with `slot_` map to `Slots[strings.TrimPrefix(k, "slot_")] = v`. Frontmatter `name` is the canonical lookup/override key (matching `roles.go`).
2. **Package-local identifier check to keep Wave 1 parallel with #23**: Validate `name` and slot names with an unexported helper `isValidWorkflowIdent` in `workflows.go` enforcing `^[a-z0-9][a-z0-9._-]{0,63}$`, avoiding symbol collision with `ValidateIdentifier` introduced in #23 (`identity.go`). Stage 3 (#24) will consolidate `isValidWorkflowIdent` onto `ValidateIdentifier`.
3. **Fenced code block tracking during Markdown section splitting**: Track triple-backtick (`` ``` ``) and triple-tilde (`~~~`) fence open/close lines while scanning the Markdown body so `## for: <slot>` headings inside code examples are treated as ordinary body text rather than section boundaries.
4. **Role validation source resolution**: `pdk workflow validate` accepts `--roles-dir` (defaulting to `DefaultRoleSources(cwd)`) so role-binding checks work identically offline in CI and across custom role directories.
5. **Disjoint Work Item boundaries**:
   - WI-1 (`internal/paddock/workflows.go`, `workflows_test.go`): core types (`WorkflowSpec`, `WorkflowSource`), layered discovery, frontmatter/section parser, validator, and unit tests.
   - WI-2 (`internal/cli/workflow.go`, `workflow_test.go`, `internal/cli/cli.go`): `pdk workflow list|get|validate` CLI flags (including `--workflows-dir` on `list`, `get`, and `validate`), text/JSON formatters, top-level command dispatch, and CLI tests (depends on WI-1).

## Risks / Trade-offs

- **Global workflow referencing project-only role** -> `pdk workflow validate` resolves roles against the current working directory's layered role sources (`DefaultRoleSources(cwd)`) and reports the exact missing role name and workflow path so callers can supply `--roles-dir` or bind a global role.
- **Shared `internal/cli/cli.go` edit with Stage 2 (#23)** -> Keep `cli.go` change in #22 limited strictly to adding the `case "workflow":` dispatch and usage line so merging alongside #23 stays trivial.

## Escalation

<!-- Empty. Record here and stop if implementation hits a Design Doc Revisit Trigger. -->
