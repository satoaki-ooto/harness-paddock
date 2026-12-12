# AGENTS.md

Development and operational rules for `harness-paddock` (binaries: `pdk` / `pdkctl`).

## Layout

- `cmd/pdk/`, `cmd/pdkctl/` — CLI entrypoints (shared implementation in `internal/cli`)
- `internal/paddock/` — Core logic
  - `snapshot.go` — Fetch, parse, join, and filter `herdr api snapshot`
  - `roles.go` — Layered role TOML loader (`.paddock/roles/*.toml` -> `~/.config/paddock/roles/*.toml`)
  - `workflows.go` — Layered workflow Markdown loader/validator (`.paddock/workflows/*.md` -> `~/.config/paddock/workflows/*.md`; `+++` frontmatter + `## for: <slot>` sections)
  - `identity.go` — Run/WI/attempt ID validation & generation (`--run`, `--wi`, `--ref`, `--parent-run`, `--mode`)
  - `context.go` — `pdk context` pane self-identity resolution (`$HERDR_PANE_ID` + `state.json` + `terminal_id` anchor)
  - `state.go` — Atomic read/write of `~/.local/state/paddock/state.json`
  - `agents.go` — Profiles and CLI flag mapping for `claude`, `agy`, `devin`, `droid`, `pi`, `pig`, `octet`
  - `spawn.go` — Worktree/pane/agent spawn pipeline (`wt` + `herdr`) incl. `--workflow`/`--slot` prompt composition (Role -> Workflow -> Task)
  - `close.go` — Safe pane/agent shutdown (`herdr pane close`) with self-pane and managed-state guards
- `.paddock/roles/` — Repository-local role definitions
- `.paddock/workflows/` — Repository-local workflow definitions (e.g. `issue-to-pr.md`)

## Guidelines

- Use Go standard library only; avoid adding external dependencies.
- Only invoke `herdr` control commands when `HERDR_ENV=1`.
- In `.github/workflows/`, always pin every action to a full commit SHA with a version comment (e.g., `actions/setup-go@<sha> # v7.1.0`).
- Run tests and build via `mise` tasks (defined in `mise.toml`):
  ```bash
  mise run test
  mise run build
  mise run ci
  ```
- Define roles in `.paddock/roles/<name>.toml` (or `~/.config/paddock/roles/<name>.toml`) with `name`, `description`, `default_kind`, `instructions`, and optional `model` / `effort` / `extra_args` (string array; requires `default_kind` when non-empty). A set `default_kind` cannot be overridden by `pdk spawn --kind` — only `--model` / `--effort` may be overridden at runtime.
- Define workflows in `.paddock/workflows/<name>.md` (or `~/.config/paddock/workflows/<name>.md`) with `+++` flat frontmatter (`name`, `description`, `default_mode` = `fleet`|`swarm`, optional `version`, `slot_<slot> = "<role>"`) and a Markdown body (shared section + `## for: <slot>` sections). Validate offline with `pdk workflow validate [<name>]` before committing; every slot must bind an existing role and every `## for:` heading must name a declared slot.
- CLI surface to keep documented: `pdk workflow list|get|validate`, `pdk context [--json] [--state-file]`, `pdk spawn --workflow/--slot/--workflows-dir/--run/--wi/--ref/--parent-run/--mode`, and `pdk list --run/--workflow` (the latter two filters match only entries whose recorded `terminal_id` anchor verifies against the live pane).
