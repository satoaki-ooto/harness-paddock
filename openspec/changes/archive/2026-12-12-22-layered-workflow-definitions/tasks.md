# Tasks

## 1. Core Workflow Loader, Parser & Validator (`internal/paddock`)

- [x] 1.1 Implement `WorkflowSpec`, `WorkflowSource`, layered discovery (`DefaultWorkflowSources`, `PADDOCK_WORKFLOWS_DIR`, `--workflows-dir` override, project-over-global precedence keyed by frontmatter `name`), and `+++` flat frontmatter + `## for: <slot>` Markdown section parser (ignoring fenced code blocks) in `internal/paddock/workflows.go`. 検証: `go test -v ./internal/paddock -run TestLoadWorkflow`
- [x] 1.2 Implement offline validation (`ValidateWorkflow` / `ValidateWorkflows`) checking required fields (`name`, `description`), `default_mode` (`fleet` | `swarm`), `name` and slot identifier regex (`^[a-z0-9][a-z0-9._-]{0,63}$` via `isValidWorkflowIdent`), bound role existence against role sources, and undeclared `## for: <slot>` headings. 検証: `go test -v ./internal/paddock -run TestValidateWorkflow`
- [x] 1.3 Add comprehensive offline unit tests (`TestLoadWorkflow*`, `TestValidateWorkflow*`) in `internal/paddock/workflows_test.go` covering precedence, `--workflows-dir` / `PADDOCK_WORKFLOWS_DIR`, slot section filtering, fenced code blocks, and all validation failure modes. 検証: `go test -v ./internal/paddock -run 'TestLoadWorkflow|TestValidateWorkflow'`

## 2. CLI Subcommands (`pdk workflow list|get|validate`)

- [x] 2.1 Implement `pdk workflow list [--workflows-dir <dir>] [--json]`, `pdk workflow get <name> [--slot <slot>] [--workflows-dir <dir>] [--json]`, and `pdk workflow validate [<name>] [--workflows-dir <dir>] [--roles-dir <dir>] [--json]` in `internal/cli/workflow.go` and wire dispatch in `internal/cli/cli.go`. 検証: `go test -v ./internal/cli -run TestWorkflowCLI`
- [x] 2.2 Add CLI tests (`TestWorkflowCLI*`) in `internal/cli/workflow_test.go` covering text/JSON list fields (`name`, `scope`, `default_mode`, `description`, `path`), `--workflows-dir` / `PADDOCK_WORKFLOWS_DIR`, `get --slot`, unknown workflow/undeclared slot non-zero exits, and `validate` text/JSON output without `HERDR_ENV=1`. 検証: `go test -v ./internal/cli -run TestWorkflowCLI`

## 3. Verification

- [x] 3.1 Verify full test suite and build pass offline. 検証: `mise run ci`

## Workflow follow-up

- In Stage 3 (#24), consolidate `isValidWorkflowIdent` in `workflows.go` onto `ValidateIdentifier` from Stage 2 (#23).
- Record any deferred nits or micro-decisions affecting Stage 3 (#24) before closing reviewer/tech-lead sessions.
- Deferred nits from review:
  - Fail-closed policy: a single malformed `.md` file in a workflows dir fails the entire `list`/`get`/`validate` load, matching `roles.go` behavior for malformed TOML. Kept as-is; revisit only if partial results are ever needed.
  - `workflow get`/`validate` ignore surplus positional arguments (consistent with `role` subcommands); a strict arity check could be added later.
  - `pdk workflow validate` on a directory with zero workflows exits `0` with no output; a "no workflows found" note could improve UX.
