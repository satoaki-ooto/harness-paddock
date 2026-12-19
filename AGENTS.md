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
  - `agents.go` — Profiles and CLI flag mapping for Herdr-native `claude`, `agy`, `codex`, `devin`, `droid`, `pi` and pane-wrapped `pig`, `octet`
  - `spawn.go` — Worktree/pane/agent spawn pipeline (`wt` + `herdr`) incl. `--workflow`/`--slot` prompt composition (Role -> Workflow -> Task)
  - `close.go` — Safe pane/agent shutdown (`herdr pane close`) with self-pane and managed-state guards
  - `repokey.go` — Canonical `<repo-key>` resolution (`git rev-parse --git-common-dir`, shared across linked worktrees; canonical `cwd` fallback outside git)
  - `gitsha.go` — Commit SHA normalization (`HEAD`/hex prefix -> full lowercase SHA via `git rev-parse`, SHA-1/SHA-256 aware)
  - `ledger.go` — Append-only run event ledger (`<ledger>/<repo-key>/runs/<run_id>/events/`, one atomic JSON file per event; XDG state / `PADDOCK_LEDGER_DIR` / `--ledger-dir`)
  - `verdict.go` — `pdk verdict record|list`: commit-bound review facts (`kind: "verdict"`, `provenance: "verified"` under `HERDR_ENV=1` via `terminal_id`-anchored `ResolvePaneContext`, `"asserted"` outside Herdr)
  - `memory.go` — `pdk memory add|list`: derived run memory (`kind: "memory"`, `decision`/`nit`/`handoff`), advisory only — never feeds gates
  - `gate.go` / `gate_check.go` — `pdk gate check`: deterministic join-gate evaluation (`verified` `fleet` verdicts on exact commit SHA; exit `0`/`3`/`1`/`2`) and `gate_<name>` workflow frontmatter resolution (`--require` > `--workflow`+`--gate` > default `reviewer:pass`)
  - `hook_manage.go` / `hook_run.go` — `pdk hook install|uninstall|status|run pre-push`: opt-in paddock-managed `git pre-push` hook enforcing the push gate (pass-through with no active run, fail-closed on stale/unanchored run panes or `PADDOCK_RUN_ID` mismatch)
  - `approval.go` — `pdk approval record|list`: dedicated cross-repo approval observation stream (`<ledger-root>/approvals/events/`, `schema_version: 2`, `kind: "approval"`, closed enums, strict non-echoing stdin payload parser, deterministic `(ts, event_id)` ordering; isolated from run ledgers)
  - `approval_repo.go` — Opt-in opaque repository correlation (`--repo-context`): `ApprovalRepoCorrelationKey` derives `rc1-<32hex>` via HMAC-SHA256 with a per-ledger-root `0600` secret over the symlink-resolved canonical `git-common-dir` (shared across linked worktrees, no name/path disclosure)
- `.paddock/roles/` — Repository-local role definitions
- `.paddock/workflows/` — Optional repository-local workflow definitions (discovered before the global user directory when present)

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
- Define workflows in `.paddock/workflows/<name>.md` (or `~/.config/paddock/workflows/<name>.md`) with `+++` flat frontmatter (`name`, `description`, `default_mode` = `fleet`|`swarm`, optional `version`, `slot_<slot> = "<role>"`, `gate_<name> = ["<role>:pass", ...]` join-gate declarations binding Role TOML names) and a Markdown body (shared section + `## for: <slot>` sections). Validate offline with `pdk workflow validate [<name>]` before committing; every slot and gate role must bind an existing role and every `## for:` heading must name a declared slot.
- CLI surface to keep documented: `pdk workflow list|get|validate`, `pdk context [--json] [--state-file]`, `pdk spawn --workflow/--slot/--workflows-dir/--run/--wi/--ref/--parent-run/--mode`, `pdk list --run/--workflow` (the latter two filters match only entries whose recorded `terminal_id` anchor verifies against the live pane), `pdk verdict record|list`, `pdk memory add|list`, `pdk gate check` (`--run/--sha/--wi/--workflow/--gate/--require/--allow-asserted/--ledger-dir/--workflows-dir`), `pdk hook install|uninstall|status|run pre-push`, and `pdk approval record|list` (`--repo-context`/`--ledger-dir`/`--json`).
- `SetRole` anchor safety: `pdk role set` with a **pane-ID target** (ID containing `:`, the `ByPaneID` entry that `pdk context`/`pdk hook`/`pdk list` verify) assigning a *different* role clears the recorded `terminal_id` anchor (run identity fields are preserved), so the pane fails closed in `pdk context`, `pdk list --run/--workflow`, and `pdk hook run pre-push` until re-spawned; purpose-only updates keep the anchor. An agent-name target updates only the `ByAgentName` entry and leaves a spawned pane's `ByPaneID` anchor untouched.
