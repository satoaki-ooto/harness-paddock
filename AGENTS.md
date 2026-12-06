# AGENTS.md

Development and operational rules for `harness-paddock` (binaries: `pdk` / `pdkctl`).

## Layout

- `cmd/pdk/`, `cmd/pdkctl/` — CLI entrypoints (shared implementation in `internal/cli`)
- `internal/paddock/` — Core logic
  - `snapshot.go` — Fetch, parse, join, and filter `herdr api snapshot`
  - `roles.go` — Layered role TOML loader (`.paddock/roles/*.toml` -> `~/.config/paddock/roles/*.toml`)
  - `state.go` — Atomic read/write of `~/.local/state/paddock/state.json`
  - `agents.go` — Profiles and CLI flag mapping for `claude`, `agy`, `devin`, `droid`, `pi`, `pig`, `octet`
  - `spawn.go` — Worktree/pane/agent spawn pipeline (`wt` + `herdr`)
  - `close.go` — Safe pane/agent shutdown (`herdr pane close`) with self-pane and managed-state guards
- `.paddock/roles/` — Repository-local role definitions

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
