# Shared Event Ledger, Join Gates & Project Memory (Phase 2a)

# Background

Phase 1 ([docs/design/2026-12-12-workflow-definitions-and-run-identity.md](2026-12-12-workflow-definitions-and-run-identity.md)) established layered workflow definitions (`pdk workflow`, `.paddock/workflows/*.md`) and a first-class Run / Work Item / Attempt identity layer (`run_id`, `wi_id`, `attempt_id`, `parent_run`, `ref`, `mode`) persisted in `state.json` and resolved from child panes via `$HERDR_PANE_ID` + live `terminal_id` anchoring (`pdk context`).

Even with workflow-aware prompt injection and correlation keys in place, dogfooding [docs/workflow/team-development.md](../workflow/team-development.md) reveals three recurring operational gaps that prose instructions alone cannot close:

1. **Unverified review handoffs and stale verdicts**: Every Work Item (WI) commit, fix commit, and archive commit requires a `reviewer` PASS bound to the exact commit SHA before integration or `git push`. Today, verdicts live only in ephemeral agent scrollback. If a `coder` adds a commit after a review or `coordinator` pushes the wrong HEAD, nothing outside the agent runtimes mechanically verifies that the exact commit SHA holds a valid, current `fleet` PASS verdict.
2. **Concurrent write contention on `state.json`**: `state.json` is a single JSON file rewritten atomically via read-modify-write. Recording verdicts, decisions, or handoff notes inside `state.json` would create write contention across parallel `coder` / `reviewer` worktrees and conflate live pane tracking with append-only run history.
3. **Context loss across closed agents**: Ephemeral `reviewer` and phase-scoped `tech-lead` panes are closed once a gate or phase finishes, causing deferred non-blocking nits, mid-phase micro-decisions, and cross-phase handoff notes to vanish unless manually copied into PR descriptions or downstream Issues. Meanwhile, mixing unverified notes or exploratory `swarm` observations with review verdicts would pollute gate evaluation.

In [docs/ROADMAP.md](../ROADMAP.md#architecture-direction-heterogeneous-fleet--swarm-foundation), Phase 2 originally grouped Pillar 3 (Shared Event Ledger & Join Gates) and Pillar 4 (Capability Contract & External Guardrail Evaluator / `pdk guard`). Splitting Phase 2 into **Phase 2a (Pillar 3)** and **Phase 2b (Pillar 4)** keeps each Design Doc and Milestone focused while delivering CLI-agnostic review gates and project memory first, and establishes a stable read-only contract for Phase 2b's `pdk guard` to consume later.

# Goal

Introduce a **concurrency-safe, append-only Shared Event Ledger** keyed by canonical `<repo-key>` and `run_id`, separating **provenance-tagged Facts (`verdict`)** from **Derived Project Memory (`memory`)**, paired with a **deterministic Join Gate evaluator (`pdk gate check`)**, flat workflow `gate_<name>` declarations, and an **opt-in `git pre-push` hook** (`pdk hook`)—while exposing a clean read-only contract for Phase 2b (`pdk guard`).

# Expected Impact

- **Mechanically prevents unreviewed or stale-SHA pushes across all 7 agent kinds**: Whether work is driven by `claude`, `agy`, `devin`, `droid`, `pi`, `pig`, or `octet`, `pdk gate check` and the opt-in `git pre-push` hook verify that each pushed tip commit SHA holds a fresh, `verified`, `fleet`-origin `reviewer` PASS verdict.
- **Eliminates parallel write contention**: Storing one immutable JSON file per event via atomic rename under XDG state avoids read-modify-write races during parallel WI reviews without introducing a daemon or SQLite.
- **Preserves cross-phase context without polluting gates**: Deferred nits, `tech-lead` micro-decisions, and handoff notes survive pane closure in the same run ledger under `kind: "memory"`, strictly excluded from Join Gate evaluation.
- **De-risks Phase 2b (`pdk guard`)**: Exporting a stable `pdk gate check --json` CLI contract, deterministic exit codes, and side-effect-free `internal/paddock` query functions lets Phase 2b add capability checks and command/file guards without changing ledger schemas.
- **Preserves Go stdlib-only simplicity**: Adds no external dependencies, no background daemon, and no embedded scripting runtime.

# Goals (In Scope)

- **Canonical `<repo-key>` Normalization & 1-File-Per-Event Ledger**:
  - Store ledger events under XDG state by default: `~/.local/state/paddock/ledger/<repo-key>/runs/<run_id>/events/<unix-ns>-<rand-hex>-<kind>.json` (honoring `XDG_STATE_HOME`). `PADDOCK_LEDGER_DIR` and `--ledger-dir` override the **ledger root** directory (under which `<repo-key>/runs/<run_id>/events/` is created), mirroring `DefaultStatePath()`.
  - Resolve `<repo-key>` uniformly across a root repository, linked `wt` worktrees, and bare repositories:
    - Inside git, run `git rev-parse --path-format=absolute --git-common-dir` and canonicalize the returned path via `filepath.EvalSymlinks`. Compute `sha256[:12]` from this **pre-sanitization** canonical absolute `commonDir` path.
    - Derive the human-readable name prefix: if `filepath.Base(commonDir) == ".git"`, use `filepath.Base(filepath.Dir(commonDir))` (the repository parent directory); otherwise (bare repository) strip any trailing `.git` suffix from `filepath.Base(commonDir)`.
    - Sanitize the name prefix: lowercase, replace characters outside `[a-z0-9._-]` with `-`, strip/disallow any leading `.` (falling back to `"repo"` if empty), and truncate the sanitized name to at most 64 characters (guarding against `NAME_MAX`). Combine as `<name>-<sha256[:12]>`.
    - Outside a git repository (used only for `pdk memory`), fall back to canonical `cwd` (`filepath.EvalSymlinks`) using the same sanitization and hash derivation.
  - Persist every event via `writeFileAtomic` (temporary dotfile + `os.Rename`, without `fsync`), making concurrent writes from parallel worktrees lock-free. `LoadRunEvents` skips dotfiles and `.tmp` files, and fails with exit `1` on corrupt JSON event files.
  - Enforce Phase 1 identifier syntax (`^[a-z0-9][a-z0-9._-]{0,63}$`) on `run_id` and `wi_id` so ledger paths remain safe against traversal.
- **Shared Commit SHA Normalization (SHA-1 & SHA-256)**:
  - Normalize commit SHAs in a single shared helper used by `pdk verdict record --sha`, `pdk verdict list --sha`, and `pdk gate check --sha`: inspect the repository object format via `git rev-parse --show-object-format` (`sha1` -> 40 lowercase hex, `sha256` -> 64 lowercase hex), execute `git rev-parse --verify --end-of-options <in>^{commit}` in `cwd` (preventing option injection), and verify the output is lowercase hex matching that object-format length.
  - Reject `pdk verdict record` in non-git directories (non-git `cwd` fallback applies to `pdk memory` only).
- **Strict Fact (`verdict`) vs Derived Memory (`memory`) Separation**:
  - Share a common versioned JSON envelope (`schema_version: 1`, `event_id` formatted as `evt-<unix-ns>-<rand-hex>`, `kind`, `ts` in RFC3339Nano UTC derived from the same `time.Now().UTC()` instant as `event_id` and the filename `<unix-ns>` prefix, `run_id`, optional `wi_id`, `attempt_id`, `workflow`, `slot`, `actor_role`, `origin_mode`, optional `pane_id`).
  - **Fact events (`kind: "verdict"`)** record `provenance` (`"verified"` | `"asserted"`), `verdict` (`"pass"` | `"fail"`), `commit_sha` (normalized full lowercase hex SHA: 40-hex for SHA-1 or 64-hex for SHA-256), informational `target` (`"wi"` | `"spec"` | `"final"`, default `"wi"`—not filtered by `pdk gate check`; in `issue-to-pr.md`, `target: "spec"` binds to the base-branch HEAD SHA prior to committing `openspec/changes/`), and optional `summary`:
    - `pdk verdict record --sha <commit-sha> --result pass|fail [--run <id>] [--wi <id>] [--target wi|spec|final] [--summary <text>] [--role <role>] [--slot <slot>] [--mode fleet|swarm] [--ledger-dir <dir>] [--state-file <path>] [--json]`
    - `pdk verdict list --run <id> [--wi <id>] [--sha <commit-sha>] [--ledger-dir <dir>] [--json]`
    - **Provenance rules**:
      - Under `HERDR_ENV=1`, `pdk verdict record` resolves the calling pane's identity via `ResolvePaneContext` (`$HERDR_PANE_ID` + `state.json` + live `terminal_id` anchor) and records `provenance: "verified"`. Untracked, unanchored, or stale panes fail closed (no fallback to `"asserted"`; error directs the caller to spawn via `pdk spawn --slot reviewer --run <id>`).
      - Under `HERDR_ENV=1`, if explicit `--role`, `--run`, `--wi`, `--mode`, or `--slot` disagrees with a non-empty verified context field, fail fast. When a verified context field is empty, only `--wi` and `--mode` may be supplied via flags; `run_id`, `role`, `slot`, and `workflow` cannot be backfilled via flags (a pane without a verified `run_id` cannot record a verdict).
      - **Empty `origin_mode` normalization**: A pane spawned with `--run` only (no `--workflow` / `--mode`) has `mode == ""`; normalize empty `origin_mode` to `"fleet"` on record (matching Phase 1's default `fleet`). A `swarm` pane always carries `mode == "swarm"`, so passing `--mode fleet` fails fast as a contradiction.
      - Outside Herdr (`HERDR_ENV != 1`, offline/CI), accept explicit provenance flags and record `provenance: "asserted"`.
      - **`SetRole` anchor safety (`internal/paddock/state.go`)**: When `pdk role set` changes `Role` on an anchored entry to a different role, clear `TerminalID` while preserving `run_id` and other identity fields (changing `Purpose` alone preserves `TerminalID`). This prevents a relabelled pane from accidentally recording a `"verified"` verdict under the new role.
  - **Derived Memory events (`kind: "memory"`)** record `memory_type` (`"decision"` | `"nit"` | `"handoff"`), `body`, and optional `refs` (string array, e.g., `file:line` or commit SHA):
    - `pdk memory add --type decision|nit|handoff --body <text> [--run <id>] [--wi <id>] [--ref <ref>...] [--role <role>] [--mode fleet|swarm] [--ledger-dir <dir>] [--state-file <path>] [--json]`
    - `pdk memory list [--run <id>] [--wi <id>] [--type decision|nit|handoff] [--ledger-dir <dir>] [--json]`
    - Under `HERDR_ENV=1`, `pdk memory add` attempts to populate defaults from `pdk context` and falls back to explicit flags when the pane is untracked or stale (since derived memory never affects Join Gate evaluation). Derived memory events are never returned by `pdk verdict list` and never considered during Join Gate evaluation.
- **Deterministic Join Gate Evaluator (`pdk gate check`) & Workflow `gate_<name>` Declarations**:
  - Extend `WorkflowSpec` with `Gates map[string][]string` (surfaced in `pdk workflow get --json`) and extend `validateWorkflowFrontmatter` to enforce that `gate_<name>` keys in flat `+++` frontmatter are string arrays (`[]string`), reusing the existing stdlib TOML array parser.
  - Validate `gate_<name>` in `pdk workflow validate`: `<name>` must match `paddockIdentPattern`; each entry is split on the **last** `:` into `<role>:<result>` where `<role>` is a Role TOML name validated against `roleNameSet` (matched against `actor_role`) and `<result>` must be `pass`; reject empty arrays `[]`, duplicate entries, and unsupported results.
  - Add `pdk gate check --run <id> [--wi <id>] --sha <commit-sha> [--workflow <name>] [--gate <name>] [--require <role:result>...] [--allow-asserted] [--ledger-dir <dir>] [--workflows-dir <dir>] [--json]`:
    - **Requirement precedence & flag validation**: explicit CLI `--require` flags > `--workflow` + `--gate` (resolved from `gate_<name>` frontmatter) > default (`reviewer:pass`). On the CLI, `--gate` requires `--workflow` (and passing `--workflow` without `--gate` or `--gate` without `--workflow` exits `2`), and `--workflow X --gate Y` exits `2` if workflow `X` does not define `gate_Y`.
    - **Strict fact-only & provenance-gated evaluation**: Inspect only `kind == "verdict"` events matching `run_id` (and `wi_id` when specified; when `--wi` is omitted, evaluate across all WIs for `(run_id, commit_sha)` per required role), normalized full lowercase hex `commit_sha` (40-hex SHA-1 or 64-hex SHA-256), `actor_role == <role>`, `origin_mode == "fleet"`, and `provenance == "verified"` (or `"asserted"` only when `--allow-asserted` is explicitly passed on the CLI; `--allow-asserted` cannot be set in `gate_<name>` frontmatter and `pdk hook` never passes it).
    - **Total ordering for "latest" verdict**: Order matching verdicts by the single total-order key `(parsed ts UTC, fail wins over pass on exact ts tie, lexical event_id)`. On the same SHA, `fail` followed by a newer `pass` (re-review) passes; `pass` followed by a newer `fail` fails.
    - **Deterministic exit codes & JSON**: `0` = gate passed, `3` = gate failed, `1` = runtime/I/O error, `2` = CLI usage/validation error. `pdk gate check --json` includes `passed`, `run_id`, `wi_id`, `commit_sha`, `allow_asserted`, `requirements`, matched events (with `event_id` and `provenance`), and `failures`.
- **Opt-in `git pre-push` Hook (`pdk hook`)**:
  - Add `pdk hook install|uninstall|status|run pre-push` managing a thin paddock-owned `pre-push` hook script (which invokes `pdk hook run pre-push` in-process) in the directory returned by `git rev-parse --git-path hooks` (respecting `core.hooksPath`; note that a global `core.hooksPath` applies to all repositories sharing that path, and `pdk` must be on `PATH` when git invokes the hook).
  - `install` refuses to overwrite an existing non-paddock `pre-push` hook; `uninstall` removes only a paddock-managed hook (identified by a sentinel marker).
  - `ResolvePaneContext` exposes distinguishable typed errors (`untracked`, `no-run`, `stale`, `snapshot-error`) so `pdk hook run pre-push` applies the decision table below deterministically without string-matching error messages.
  - At push time, `pdk hook run pre-push` reads stdin lines (`<local ref> <local sha> <remote ref> <remote sha>`), skips branch deletions (all-zero `local sha` matching the repository's object-format length: 40 or 64 `'0'`s), checks only each pushed ref's tip commit SHA (not intermediate commits), and aborts the entire push if any ref fails. Unlike the standalone `pdk gate check` CLI, `pdk hook run pre-push` applies `--workflow <wf> --gate push` only when the active workflow defines `gate_push`, falling back to default `reviewer:pass` when the workflow is unknown (e.g. via `PADDOCK_RUN_ID`) or defines no `gate_push`.
  - **Failure-mode decision table (evaluated in order)**:

    | Condition | Hook Behavior |
    | :--- | :--- |
    | `HERDR_ENV != 1` (or `HERDR_PANE_ID` empty) and `PADDOCK_RUN_ID` empty | Pass-through (`exit 0`) |
    | `HERDR_ENV == 1`, pane untracked in `state.json`, and `PADDOCK_RUN_ID` empty | Pass-through (`exit 0`) |
    | `HERDR_ENV == 1`, pane tracked with empty recorded `RunID` (e.g. human pane labelled via `pdk role set` only), and `PADDOCK_RUN_ID` empty | Pass-through (`exit 0`) |
    | `HERDR_ENV == 1`, pane tracked with non-empty recorded `RunID`, but `terminal_id` anchor is stale or missing (including a run pane cleared by `SetRole`), or `herdr api snapshot` fails | Block (`exit 1`, fail-closed) |
    | Both `pdk context` (`run_id`) and `PADDOCK_RUN_ID` present and disagree | Block (`exit 1`) |
    | `pdk gate check` exits `1`, `2`, or `3` | Block (abort push) |

- **Phase 2b Read-Only Contract**:
  - Stabilize the `pdk gate check --json` output structure and exit codes (`0` / `3` / `1` / `2`), expose side-effect-free `LoadRunEvents` and `EvaluateGate` in `internal/paddock`, and preserve `state.json` (`RoleMeta`) compatibility for Phase 2b (`pdk guard`). Exact Go function signatures, `schema_version` details, and exit `1`/`2` error payload conventions are locked in each Stage's OpenSpec `design.md`.
- **Starter Workflow, Docs & Skill Sync + Live Verification**:
  - Update `.paddock/workflows/issue-to-pr.md` with `gate_integrate` / `gate_push` declarations and slot guidance, sync `docs/workflow/team-development.md`, `README.md`, `AGENTS.md`, `docs/ROADMAP.md`, and the built-in `paddock` skill, and verify end-to-end under live `HERDR_ENV=1`.

# Non-Goals (Out of Scope)

- **Capability Contract, `pdk guard`, CLI Hook Adapters & OS Sandbox Integration (Phase 2b / Pillar 4)**: Per-kind capability tables in `agents.go`, `pdk spawn` capability enforcement, normalized `pdk guard` command/file evaluation (including lightweight local `$HERDR_PANE_ID` + `state.json` lookup without `herdr api snapshot`), Claude/CLI `PreToolUse` hook adapters, and external OS sandbox (`nono`) integration belong to the follow-on Phase 2b Design Doc.
- **Derived Memory Resolution Lifecycle (`pdk memory resolve` / `--open-only`)**: Phase 2a ships append-only `add` and `list` only. Tracking resolved vs open nits via resolution events is deferred until real-world dogfooding proves the need.
- **Ledger Retention Policy & Garbage Collection**: Pruning old run directories or compacting historical event files under XDG state is out of scope for Phase 2a.
- **Structured Report Protocol (`pdk report`), Pull-Based Inbox (`pdk inbox`) & Exception Monitoring (`paddock-check`) (Phase 3 / Pillar 2)**: Cross-harness completion/blocked reporting, inbox messaging, and automated exception polling belong to Phase 3.
- **Swarm Mode Runtime Mechanics**: Phase 2a enforces only the isolation boundary (`origin_mode == "swarm"` verdicts are excluded from Fleet Join Gates); Swarm fan-out, consensus, and budget controls remain deferred to Phase 3.
- **Git Wrapper Commands (`pdk push` / `pdk integrate`) & Mandatory Unscoped Hook Blocking**: `paddock` will not wrap `git merge`/`git push` commands or block personal git pushes that have no active `run_id`.
- **Background Daemon, SQLite, or Git-Tracked Ledger Storage**: The ledger stays file-per-event JSON under XDG state using Go stdlib only; ledger files are never committed into repository working trees.
- **Adversarial Threat Model**: Consistent with Phase 1, provenance checks, `SetRole` anchor clearing, and join gates prevent accidental drift (stale SHAs, wrong-role or relabelled-pane recordings, forgotten reviews), not malicious bypass by untrusted processes (`git push --no-verify`, direct ledger edits, or same-UID `HERDR_PANE_ID` spoofing).

# Overview

Phase 2a adds four cohesive boundaries on top of Phase 1's workflow definitions, run identity, and pane context primitives:

1. **Repo-Key, SHA Normalizer & Append-Only Event Ledger**: Normalizes any root checkout, linked worktree, or bare repo to a single `<repo-key>`, validates SHA-1 (40-hex) and SHA-256 (64-hex) commit SHAs safely, and writes immutable 1-file-per-event JSON records atomically under XDG state.
2. **Fact Verdict & Derived Memory Writers/Readers**: Separates provenance-tagged `verdict` facts (`pdk verdict record|list`, with `SetRole` anchor clearing on role change) from `decision`/`nit`/`handoff` derived memory (`pdk memory add|list`).
3. **Join Gate Evaluator & Workflow `gate_*` Schema**: Parses flat `gate_<name>` arrays into `WorkflowSpec.Gates`, validates them offline, and evaluates commit-SHA-bound `verified` `fleet` verdicts deterministically (`pdk gate check`).
4. **Opt-in `git pre-push` Hook Manager**: Installs and manages a non-destructive `pre-push` hook (`pdk hook`) that delegates active-run tip-SHA validation to `pdk gate check` while passing through non-run pushes.

## Map of Changes

### Boundaries and Delta (Static)

#### Before

```mermaid
flowchart TD
    WfFiles["Layered Workflow Docs (.paddock/workflows -> ~/.config/paddock/workflows)"] --> WfLoader["Workflow Loader & Validator"]
    Spawn["pdk spawn (+ --workflow --slot --run --wi --mode)"] --> State["state.json (pane/agent -> role, workflow, run/wi/attempt, terminal_id)"]
    State --> Context["pdk context (HERDR_PANE_ID + terminal_id verified)"]
    State --> List["pdk list (+ --run, --workflow)"]
    Rev["reviewer Agent (ephemeral scrollback PASS/FAIL)"] -.->|"manual copy-paste"| Coord["coordinator Agent (git push / gh pr)"]
```

#### After

```mermaid
flowchart TD
    WfFiles["Layered Workflow Docs (+ gate_name frontmatter arrays)"] --> WfLoader["Workflow Loader & Validator (WorkflowSpec.Gates)"]
    Spawn["pdk spawn"] --> State["state.json (RoleMeta preserved; SetRole clears terminal_id on role change)"]
    State --> Context["pdk context (HERDR_PANE_ID + terminal_id verified)"]

    Rev["reviewer Pane"] -->|"pdk verdict record"| VerdictCLI["Verdict Writer & Reader (kind=verdict, provenance=verified/asserted)"]
    Context --> VerdictCLI
    Agents["tech-lead / reviewer / coder Panes"] -->|"pdk memory add"| MemoryCLI["Memory Writer & Reader (kind=memory Derived)"]
    Context -.->|"optional defaults"| MemoryCLI

    VerdictCLI --> Ledger["XDG Event Ledger (repo-key/runs/run_id/events/*.json)"]
    MemoryCLI --> Ledger

    Ledger -->|"verified fleet verdicts only"| Gate["Join Gate Evaluator (pdk gate check / LoadRunEvents + EvaluateGate)"]
    WfLoader -->|"gate_name rules"| Gate
    Coord["coordinator / Opt-in git pre-push hook (pdk hook)"] -->|"check pushed tip SHA"| Gate
    Gate -.->|"Phase 2b read-only contract"| Guard["Future Phase 2b: pdk guard"]
```

### Data Flow (Dynamic)

```mermaid
sequenceDiagram
    participant Rev as Reviewer Pane (HERDR_ENV=1)
    participant Ctx as pdk context (terminal_id anchor)
    participant Ledger as XDG Event Ledger (1-file-per-event)
    participant TL as Tech-Lead / Reviewer Pane
    participant Hook as Coordinator / git pre-push hook
    participant Gate as pdk gate check

    Rev->>Ctx: pdk verdict record --sha HEAD --result pass
    Ctx-->>Rev: Verified PaneContext (role=reviewer, run_id, wi_id, mode)
    alt Untracked/stale pane, missing run_id, or contradictory flag
        Rev-->>Rev: Fail closed (non-zero, no event written)
    else Verified provenance (empty mode normalized to fleet)
        Rev->>Ledger: Atomic rename ts-rand-verdict.json (provenance=verified, sha=full-hex)
    end

    opt Deferred nit or micro-decision
        TL->>Ledger: pdk memory add --type nit --body "..." (kind=memory)
    end

    Hook->>Ctx: pdk hook run pre-push -> resolve run_id (typed errors + PADDOCK_RUN_ID check)
    alt Non-run push (untracked, empty RunID, or outside Herdr with no PADDOCK_RUN_ID)
        Hook-->>Hook: Pass-through (exit 0)
    else Stale/unanchored tracked run pane or run_id mismatch
        Hook-->>Hook: Block push (exit 1, fail-closed)
    else Active run_id (per non-deletion pushed ref tip SHA)
        Hook->>Gate: pdk gate check --run run_id --sha tip-sha [--workflow wf --gate push]
        Gate->>Ledger: LoadRunEvents(repoKey, runID)
        Ledger-->>Gate: Event files (skip dotfiles/.tmp; fail on corrupt JSON)
        Gate->>Gate: Filter verified fleet verdicts on exact SHA; order (ts, fail>pass, event_id)
        alt Latest verdict is PASS for every required role
            Gate-->>Hook: exit 0 (JSON passed=true)
        else Missing, stale SHA, asserted-only, or latest FAIL
            Gate-->>Hook: exit 3 (JSON passed=false, abort push)
        end
    end
```

# Detailed Design

## Key Design Decisions and Trade-offs

| Topic | Decision | Scenario Considered | Revisit Trigger |
| :--- | :--- | :--- | :--- |
| Splitting Phase 2 into 2a (Pillar 3) and 2b (Pillar 4) | Split Phase 2 into two Design Docs: Phase 2a delivers the Shared Event Ledger, Join Gates, Project Memory, and opt-in `git pre-push` hook; Phase 2b delivers the Capability Table and `pdk guard` / CLI hook adapters. Phase 2a locks a read-only CLI + Go contract for Phase 2b. | Combining both pillars into one Design Doc inflates review scope to 8–10 Stages and couples CLI-agnostic git/ledger primitives to CLI-specific hook semantics (`claude` `PreToolUse`, etc.). Splitting lets us ship and dogfood CLI-agnostic gates first before scoping `pdk guard`. | If Phase 2b design discovers missing fields in the `pdk gate check --json` schema or `LoadRunEvents` / `EvaluateGate` signatures. |
| Ledger storage location, `<repo-key>` & atomic writes | Store events under XDG state (`ledger/<repo-key>/runs/<run_id>/events/`, root overridable via `PADDOCK_LEDGER_DIR` / `--ledger-dir`) as 1-file-per-event written via `writeFileAtomic` (atomic rename, no `fsync`; `LoadRunEvents` skips dotfiles/`.tmp` and exits `1` on corrupt JSON). Derive `<repo-key>` from canonical `git-common-dir` (`<sanitized-name>-<sha256[:12]>`, handling `.git` parent dir, bare `.git` suffix, and leading `.`), with canonical `cwd` fallback for `pdk memory` outside git. | Writing events into `state.json` causes read-modify-write races across parallel spawns/reviews. Storing ledger files inside `.paddock/ledger/` splits state across linked `wt` worktrees and dirties `git status`. Hashing pre-sanitization canonical `commonDir` unifies root, linked worktrees, and bare repos without collisions or hidden-directory names. | If teams need ledger events committed to git for cross-machine sharing or audit export, or if durability across power loss requires `fsync`. |
| Fact (`verdict`) vs Derived Memory (`memory`) separation | Keep both in the same run ledger directory for simple correlation, but strictly separate them by `kind` (`"verdict"` vs `"memory"`). Join Gate evaluation considers only `kind == "verdict"` with `origin_mode == "fleet"` and exact full lowercase hex `commit_sha` (40-hex SHA-1 or 64-hex SHA-256, normalized via `git rev-parse --show-object-format` + `--verify --end-of-options <in>^{commit}`). | Mixing deferred nits, handoff notes, or exploratory `swarm` observations into gate inputs risks false PASSes or spurious blocks. Supporting both SHA-1 and SHA-256 repositories matches real repos (including this repository's `extensions.objectformat = sha256`) while `--end-of-options` prevents git flag injection. | If memory volume per run slows `LoadRunEvents` scans (triggering separate subdirectories). |
| Provenance (`verified` vs `asserted`), `SetRole` anchor clearing & `origin_mode` default | Tag every verdict with `provenance: "verified"` (under `HERDR_ENV=1`, via `ResolvePaneContext`; untracked/stale panes fail closed; no backfilling `run_id`/`role`/`slot`/`workflow`; empty `mode` normalized to `"fleet"`) or `"asserted"` (`HERDR_ENV != 1`, offline/CI). `pdk gate check` counts only `"verified"` by default (`--allow-asserted` opt-in on CLI only, never in `gate_<name>` or `pdk hook`). Clear `TerminalID` in `SetRole` when `pdk role set` changes `Role` to a different role (preserving `run_id`/identity; `Purpose`-only updates keep `TerminalID`). | Without `provenance`, offline/CI explicit flags and Herdr-verified verdicts are indistinguishable. Without clearing `TerminalID` on role change, a pane relabelled via `pdk role set` could accidentally record a `"verified"` `reviewer` verdict. Failing closed under `HERDR_ENV=1` prevents silent downgrade to `"asserted"`, while `--allow-asserted` keeps offline/CI testing clean. | If CI or non-Herdr automated reviewers need a signed/external verification mechanism outside `HERDR_ENV=1`. |
| Total order for "latest" verdict & WI scoping | Order matching verdicts by the single key `(parsed ts UTC, fail wins over pass on exact ts tie, lexical event_id)` where `ts`, `event_id` (`evt-<unix-ns>-<rand-hex>`), and filename `<unix-ns>` share one `time.Now().UTC()` instant. A newer `pass` supersedes an earlier `fail` (re-review), and a newer `fail` supersedes an earlier `pass`. Omitting `--wi` evaluates across all WIs for `(run_id, commit_sha)` per required role. | Relying solely on filename ordering or arbitrary map iteration makes simultaneous verdicts nondeterministic. Fail-safe tie-breaking ensures a concurrent `fail` is never masked by a `pass` at the same timestamp, while allowing clean re-review loops (`fail` -> `pass`) on the same commit when appropriate. | If clock skew across hosts writing to a shared ledger ever becomes relevant (currently single-host XDG state). |
| Join Gate enforcement point & `pre-push` hook failure modes | Center enforcement on `pdk gate check` (`0` pass, `3` fail, `1` runtime error, `2` usage error), invoked by `coordinator` and an opt-in `git pre-push` hook (`pdk hook install pre-push` -> `pdk hook run pre-push`). Using typed `ResolvePaneContext` errors, the hook checks each non-deletion pushed ref's tip SHA (40/64 zero-SHA aware), aborts the push if any ref fails, passes through when no `run_id` is active (outside Herdr, untracked, or tracked with empty `RunID` such as `pdk role set` alone, when `PADDOCK_RUN_ID` is empty), and fails closed (`exit 1`) on stale/unanchored tracked run panes or `pdk context` vs `PADDOCK_RUN_ID` mismatches. | Wrapping `git merge`/`git push` in custom `pdk` subcommands breaks rebase/recovery workflows. Blocking personal non-run pushes or human `pdk role set` panes creates friction, while silently passing through on a stale tracked run pane or conflicting `PADDOCK_RUN_ID` would hide broken guardrails. | If unreviewed commits slip into base-branch integration before push (motivating an opt-in integration/merge gate check). |
| Workflow `gate_<name>` frontmatter format | Extend Phase 1's flat `+++` frontmatter with `gate_<name> = ["<role>:<result>", ...]` string arrays (`WorkflowSpec.Gates`), splitting on the last `:`, validating `<role>` against Role TOML names (`roleNameSet`), rejecting empty arrays/duplicates/non-`pass` results, and resolving priority as `--require` > `--workflow` + `--gate` > default (`reviewer:pass`). | Introducing nested TOML tables or a gate DSL complicates the hand-written stdlib parser. Restricting `<role>` to Role TOML names keeps `actor_role` matching unambiguous without coupling gates to workflow-specific slot aliases. | If workflows need slot-scoped gate targets (when two slots bind the same role), boolean AND/OR expressions, or threshold counts (e.g., `2-of-3 reviewers`). |
| Derived Memory resolution lifecycle | Scope Phase 2a to append-only `pdk memory add` and `pdk memory list` (filtering by `--run`, `--wi`, `--type`); defer `pdk memory resolve` and `--open-only` until dogfooding. | Building a full nit-tracking state machine before real usage risks over-engineering a mini issue tracker inside `paddock`. | If recurring multi-phase runs accumulate enough resolved nits that `pdk memory list` becomes noisy without open/closed filtering. |
| Threat model | Retain Phase 1's **accidental drift prevention** threat model: prevent forgotten reviews, stale-SHA pushes, wrong-role or relabelled-pane recordings, and lost nits—not adversarial bypass (`git push --no-verify`, manual ledger edits, or same-UID spoofing). | Defending against adversarial local processes requires a privileged server and signed credentials, violating `paddock`'s daemon-less stdlib CLI architecture. | If `paddock` is ever operated in an untrusted multi-tenant or adversarial agent environment. |

## Stages of Change

Each Stage is an independently verifiable outcome unit intended to map 1:1 to a future GitHub Issue and OpenSpec Change ([docs/workflow/team-development.md](../workflow/team-development.md)).

- **Stage 1: Canonical `<repo-key>`, 1-File-Per-Event Ledger, `SetRole` Anchor Safety & `pdk verdict record|list`**
  - **Outcome**: `paddock` resolves a canonical `<repo-key>` (sanitized name truncated to <= 64 chars) across normal repos, linked `wt` worktrees, and bare repos, normalizes both SHA-1 (40-hex) and SHA-256 (64-hex) commit SHAs via `git rev-parse --show-object-format` + `--verify --end-of-options <in>^{commit}`, persists immutable 1-file-per-event JSON records via `writeFileAtomic` under XDG state (`PADDOCK_LEDGER_DIR` / `--ledger-dir` overridable), clears `TerminalID` in `SetRole` when `pdk role set` changes `Role` to a different role (preserving `run_id`/identity and keeping `TerminalID` on `Purpose`-only updates—including the `MODIFIED` delta in `openspec/specs/run-identity/spec.md` and updates to existing tests; a run pane that loses its anchor via role change fails closed in `pdk context`, `pdk list --run`, and `pdk hook run pre-push` until re-spawned), and exposes `pdk verdict record` (`provenance: "verified"` under `HERDR_ENV=1` failing closed on untracked/stale/contradictory context with empty `mode` normalized to `"fleet"`, and `provenance: "asserted"` outside Herdr) and `pdk verdict list`.
  - **How to verify**:
    - Offline unit tests verify that a normal repo, a linked `git worktree` of that repo, and a bare repo all produce `<sanitized-name>-<sha12>` with no leading `.` and name length <= 64, and that the normal repo and its linked worktree resolve to the exact same `<repo-key>`.
    - Concurrent goroutine write tests recording verdicts into the same `run_id` produce zero corrupted or lost event files; `LoadRunEvents` skips dotfiles/`.tmp` files and returns an error on corrupt JSON.
    - Unit tests verify SHA normalization works for `HEAD`, abbreviated SHAs, and full SHAs in both SHA-1 (40-hex) and SHA-256 (64-hex) git repos, while rejecting option-like inputs (e.g. `--all`), non-commit objects, and non-git directories for `pdk verdict record`.
    - Unit tests verify `SetRole` clears `TerminalID` when `Role` changes on an anchored entry while preserving `run_id`/`attempt_id` (causing `pdk context` to fail closed), and preserves `TerminalID` when only `Purpose` changes.
    - Unit tests verify `pdk verdict record` under `HERDR_ENV=1` records `provenance: "verified"`, normalizes empty `mode` to `"fleet"`, fails closed on untracked/stale panes or missing verified `run_id`, rejects contradictory flags (and rejects backfilling `role`/`run_id`/`slot`/`workflow`), and outside Herdr records `provenance: "asserted"`.
    - `pdk verdict list --run <id> [--wi <id>] [--sha <sha>] --json` returns recorded `verdict` events in deterministic order.
    - `mise run ci` passes cleanly.
  - **Dependencies**: None.

- **Stage 2: Derived Project Memory (`pdk memory add|list`)**
  - **Outcome**: Agents and orchestrators can persist `decision`, `nit`, and `handoff` notes into the run ledger via `pdk memory add` (supporting non-git canonical `cwd` fallback and best-effort `pdk context` defaults under `HERDR_ENV=1` with explicit-flag fallback when untracked or stale) and query them via `pdk memory list` (filtered by `--run`, `--wi`, `--type`), strictly isolated from `kind: "verdict"` facts.
  - **How to verify**:
    - `pdk memory add --type nit --body "..." --ref "internal/paddock/state.go:42" --run run-1 --wi wi-1 --json` writes a `kind: "memory"` event atomically and returns the recorded event metadata; invalid `--type` or empty `--body` fails fast offline; running in a non-git directory succeeds using the canonical `cwd` `<repo-key>`.
    - `pdk memory list --run run-1 --type nit --json` returns only matching `memory` events and excludes `verdict` events; conversely, `pdk verdict list --run run-1 --json` excludes all `memory` events.
    - `mise run ci` passes cleanly.
  - **Dependencies**: Depends on Stage 1 (can run in parallel with Stage 3 and Stage 4 in a separate worktree once Stage 1 lands).

- **Stage 3: Join Gate Evaluator (`pdk gate check`), Workflow `gate_*` Frontmatter & Phase 2b Read-Only Contract**
  - **Outcome**: Workflows can declare flat `gate_<name> = ["<role>:<result>", ...]` string arrays stored in `WorkflowSpec.Gates` (exposed in `pdk workflow get --json`) and validated by `pdk workflow validate`, and `pdk gate check` (backed by side-effect-free `LoadRunEvents` / `EvaluateGate` in `internal/paddock`) deterministically evaluates exact-SHA `verified` `fleet` fact verdicts with documented exit codes (`0` / `3` / `1` / `2`) and JSON output (`allow_asserted`, matched event `provenance`).
  - **How to verify**:
    - Offline unit tests verify `pdk gate check --json` exits `0` (`passed: true`) when the latest `verified` `fleet` verdict for the exact normalized commit SHA (tested for SHA-1 and SHA-256) is `pass`, and exits `3` (`passed: false` with actionable `failures`) when no verdict exists, when only a different SHA passed, when a subsequent `fail` superseded an earlier `pass` on the same SHA, when an exact `ts` tie occurs between `pass` and `fail` (`fail` wins), when only `origin_mode: "swarm"` or `kind: "memory"` events exist, or when only `provenance: "asserted"` verdicts exist without `--allow-asserted`.
    - Unit tests verify that `fail` followed by a newer `pass` (re-review) on the same SHA exits `0`, that `--allow-asserted` permits `"asserted"` verdicts and surfaces `allow_asserted: true` and per-event `provenance` in JSON, that omitting `--wi` evaluates across all WIs for `(run_id, commit_sha)`, and that passing `--gate` without `--workflow`, `--workflow` without `--gate`, or an undefined `--gate <name>` exits `2`.
    - Precedence tests verify `--require` overrides `--workflow` + `--gate`, which overrides the default `reviewer:pass`.
    - `pdk workflow validate` accepts valid `gate_<name>` string arrays and exits non-zero on non-array values, empty arrays `[]`, duplicate entries, non-`pass` results, invalid `<name>`, or unknown role names (`roleNameSet`); `pdk workflow get <name> --json` includes `gates`.
    - `mise run ci` passes cleanly.
  - **Dependencies**: Depends on Stage 1 (can run in parallel with Stage 2 in a separate worktree).

- **Stage 4: Opt-in `git pre-push` Hook (`pdk hook install|uninstall|status|run pre-push`)**
  - **Outcome**: Users can install, inspect, and uninstall an opt-in paddock-managed `git pre-push` hook via `pdk hook install|uninstall|status pre-push` (backed by in-process `pdk hook run pre-push` and typed `ResolvePaneContext` errors) without clobbering existing hooks, enforcing `pdk gate check` (never passing `--allow-asserted`) on each non-deletion pushed ref's tip SHA whenever a `run_id` is active while passing through non-run pushes cleanly.
  - **How to verify**:
    - Offline integration tests against a temporary local bare git repo (placing `provenance: "verified"` verdict fixtures directly in the test ledger directory since `pdk hook run pre-push` never passes `--allow-asserted`) verify: `pdk hook install pre-push` fails when a non-paddock hook already exists; `install` -> `status` -> `uninstall` manages the paddock hook cleanly and respects `git rev-parse --git-path hooks`.
    - Integration tests cover every row of the hook failure-mode table: pass-through (`exit 0`) when outside Herdr, untracked, or pushing from a pane labelled only via `pdk role set` (empty `RunID`) with empty `PADDOCK_RUN_ID`; fail-closed (`exit 1`) on stale/unanchored tracked run pane or `pdk context` vs `PADDOCK_RUN_ID` mismatch; aborting the entire push if any pushed ref tip fails `pdk gate check` (`exit 1`/`2`/`3`); skipping branch deletions (all-zero `local sha` for both 40-hex and 64-hex repos); falling back to `reviewer:pass` when workflow is unknown or lacks `gate_push`; and succeeding once a `verified` `fleet` `pass` verdict fixture exists for the pushed tip SHA.
    - `mise run ci` passes cleanly.
  - **Dependencies**: Depends on Stage 1 and Stage 3 (can run in parallel with Stage 2 in a separate worktree).

- **Stage 5: Starter Workflow, Docs & Skill Sync, and Live `HERDR_ENV=1` E2E Verification**
  - **Outcome**: `.paddock/workflows/issue-to-pr.md` declares `gate_integrate` / `gate_push` and documents `pdk verdict` / `pdk memory` / `pdk gate check`, `docs/workflow/team-development.md`, `README.md`, `AGENTS.md`, `docs/ROADMAP.md`, and the built-in `paddock` skill are synced with all Phase 2a commands, and the full ledger + gate + hook lifecycle is verified end-to-end under live `HERDR_ENV=1`.
  - **How to verify**:
    - `pdk workflow validate` exits `0` on `.paddock/workflows/issue-to-pr.md`.
    - `docs/workflow/team-development.md`, `README.md`, `AGENTS.md`, `docs/ROADMAP.md`, and `pdk skill print` document `pdk verdict`, `pdk memory`, `pdk gate check`, `pdk hook`, `SetRole` anchor-clearing behavior, and workflow `gate_<name>` declarations.
    - Under live `HERDR_ENV=1`, spawning a `reviewer` pane and running `pdk verdict record` + `pdk memory add` + `pdk gate check` verifies `terminal_id`-anchored `provenance: "verified"` recording, cross-worktree `<repo-key>` resolution, `pre-push` hook enforcement against a local bare remote, and clean pane shutdown via `pdk close`.
    - `mise run ci` passes cleanly.
  - **Dependencies**: Depends on Stage 2, Stage 3, and Stage 4.
