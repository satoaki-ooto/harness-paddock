# git-hooks Specification

## Purpose

Opt-in, non-destructive management and execution of a paddock-owned `git pre-push` hook (`pdk hook install|uninstall|status|run pre-push`) that enforces Join Gate evaluation on every non-deletion pushed ref's tip commit SHA during active paddock runs while passing through non-run pushes cleanly.

## Requirements

### Requirement: Opt-in paddock-managed pre-push hook lifecycle
The system SHALL provide `pdk hook install pre-push`, `pdk hook status pre-push [--json]`, and `pdk hook uninstall pre-push` managing an executable paddock-identified `pre-push` hook script in the directory returned by `git rev-parse --git-path hooks` (respecting `core.hooksPath` and linked worktrees), exiting `2` on unsupported hook names or usage errors and `1` outside a git repository.

#### Scenario: Install, inspect status, re-install idempotently, and uninstall in default hooks directory
- **WHEN** `pdk hook install pre-push`, `pdk hook status pre-push [--json]`, a second `pdk hook install pre-push`, `pdk hook uninstall pre-push`, and `pdk hook status pre-push` run in sequence inside a git repository with no existing `pre-push` hook
- **THEN** `install` creates an executable (`0755`) paddock-marked `pre-push` script in `git rev-parse --git-path hooks` and exits `0`, `status` reports `installed` (`managed: true`, `executable: true`) and exits `0`, re-running `install` updates the paddock script idempotently and exits `0`, `uninstall` removes the script and exits `0`, and subsequent `status` reports `not_installed` and exits `0`

#### Scenario: Hook path respects core.hooksPath and linked worktrees
- **WHEN** a git repository configures a relative or absolute `core.hooksPath` (including a not-yet-existing directory) or the command runs from a linked `git worktree`
- **THEN** `pdk hook install|status|uninstall pre-push` resolves the hook file inside the exact directory returned by `git rev-parse --git-path hooks`, creating the hooks directory on `install` if absent

#### Scenario: Unsupported hook name or missing subcommand argument exits 2
- **WHEN** `pdk hook install|uninstall|status|run` is invoked with no hook name, an unsupported hook name (such as `pre-commit`), excess trailing positional arguments (more than `<remote-name>` and `<remote-url>` on `run`), or an unknown flag
- **THEN** the command exits `2` with a usage/validation error on stderr and writes no hook files

#### Scenario: Running hook lifecycle commands outside a git repository exits 1
- **WHEN** `pdk hook install|uninstall|status pre-push` runs in a directory outside any git repository
- **THEN** the command exits `1` with an error on stderr

### Requirement: Non-destructive protection of existing non-paddock hooks
`pdk hook install pre-push` SHALL refuse with exit `1` to overwrite an existing non-paddock `pre-push` hook (including symlinks or directories), and `pdk hook uninstall pre-push` SHALL remove only a paddock-managed regular file while refusing with exit `1` to remove a non-paddock hook or a missing hook.

#### Scenario: Install refuses to overwrite an existing non-paddock pre-push hook
- **WHEN** a `pre-push` file without the paddock sentinel marker already exists in `git rev-parse --git-path hooks` and `pdk hook install pre-push` runs
- **THEN** the command exits `1` with an error naming the hook path, leaves the existing file's contents and permissions untouched, and `pdk hook status pre-push` reports a non-paddock hook (`other`, `managed: false`)

#### Scenario: Uninstall refuses to remove a non-paddock pre-push hook or missing hook
- **WHEN** `pdk hook uninstall pre-push` runs while the `pre-push` hook either lacks the paddock sentinel marker or does not exist
- **THEN** the command exits `1` with an error naming the hook path and leaves any existing non-paddock file untouched

### Requirement: Deterministic non-run pass-through and fail-closed context classification
`pdk hook run pre-push` SHALL pass through (`exit 0`) when no run is active across all three non-run cases, and SHALL fail closed (`exit 1`, aborting the push) when a tracked run pane has a stale/missing anchor or snapshot failure or when verified pane `run_id` disagrees with `PADDOCK_RUN_ID`.

#### Scenario: Pass-through outside Herdr or with empty HERDR_PANE_ID when PADDOCK_RUN_ID is empty
- **WHEN** `pdk hook run pre-push` runs with (`HERDR_ENV != 1` or empty `HERDR_PANE_ID`) and empty `PADDOCK_RUN_ID`
- **THEN** the command passes through and exits `0` without evaluating the ledger or aborting the push

#### Scenario: Pass-through under HERDR_ENV=1 for an untracked pane when PADDOCK_RUN_ID is empty
- **WHEN** `pdk hook run pre-push` runs with `HERDR_ENV=1`, non-empty `HERDR_PANE_ID` absent from `ByPaneID` in `state.json` (including missing state file or `ByAgentName`-only entry), and empty `PADDOCK_RUN_ID`
- **THEN** the command passes through and exits `0` without querying the live snapshot or aborting the push

#### Scenario: Pass-through under HERDR_ENV=1 for a tracked pane with empty recorded run_id when PADDOCK_RUN_ID is empty
- **WHEN** `pdk hook run pre-push` runs with `HERDR_ENV=1`, `HERDR_PANE_ID` tracked in `ByPaneID` with an empty recorded `run_id` (such as a human pane labelled only via `pdk role set`, even with empty `terminal_id`), and empty `PADDOCK_RUN_ID`
- **THEN** the command classifies empty `run_id` before anchor verification, passes through, and exits `0` without aborting the push

#### Scenario: Fail-closed when tracked run pane has stale or missing terminal_id anchor or snapshot lookup fails
- **WHEN** `pdk hook run pre-push` runs with `HERDR_ENV=1` and `HERDR_PANE_ID` tracked in `ByPaneID` with a non-empty recorded `run_id`, and either `terminal_id` is empty (including after `pdk role set` changes the pane's role), `terminal_id` disagrees with the live Herdr snapshot, the pane is absent from the snapshot, or live snapshot lookup fails
- **THEN** the command fails closed, prints a descriptive error on stderr, and exits `1` (aborting the push) regardless of `PADDOCK_RUN_ID`

#### Scenario: Fail-closed when verified pane run_id and PADDOCK_RUN_ID disagree
- **WHEN** `pdk hook run pre-push` resolves a verified pane `run_id` under `HERDR_ENV=1` and `PADDOCK_RUN_ID` is also non-empty with a different value
- **THEN** the command fails closed, prints a mismatch error on stderr, and exits `1` (aborting the push)

### Requirement: Active-run tip-SHA Join Gate enforcement with deletion skip and workflow fallback
When a `run_id` is active, `pdk hook run pre-push` SHALL inspect each non-deletion pushed ref's tip commit SHA from stdin (skipping 40-hex SHA-1 and 64-hex SHA-256 all-zero deletions), SHALL never permit `asserted` verdicts, SHALL apply `--workflow <wf> --gate push` only when the active workflow defines `gate_push` (falling back to default `reviewer:pass`), and SHALL abort the entire push (`exit 1`, `2`, or `3`) if any ref fails.

#### Scenario: Valid verified fleet pass verdict on pushed tip SHA exits 0
- **WHEN** a `run_id` is active (from verified pane context, or from `PADDOCK_RUN_ID` when no pane `run_id` is active, or both matching) and every non-deletion ref pushed on stdin (`<local ref> <local sha> <remote ref> <remote sha>`) has a latest `verified` `fleet` `pass` verdict on its tip commit SHA (even if intermediate ancestor commits have no verdict)
- **THEN** `pdk hook run pre-push` exits `0` and allows the push

#### Scenario: Branch deletions with 40-hex SHA-1 or 64-hex SHA-256 all-zero local SHA are skipped
- **WHEN** a `run_id` is active in a SHA-1 or SHA-256 git repository and stdin contains ref deletion lines whose `local sha` is 40 `'0'`s (SHA-1) or 64 `'0'`s (SHA-256)
- **THEN** `pdk hook run pre-push` skips those deletion lines without failing gate evaluation, exiting `0` when no non-deletion ref fails

#### Scenario: Asserted-only verdicts are never accepted by pre-push hook
- **WHEN** a `run_id` is active and the ledger contains only a `provenance: "asserted"` `fleet` `pass` verdict for the pushed tip commit SHA (and no `provenance: "verified"` `pass`)
- **THEN** `pdk hook run pre-push` evaluates the gate without `--allow-asserted`, prints the gate failure on stderr, and exits `3` (aborting the push)

#### Scenario: Workflow gate_push is applied only when declared; unknown workflow or missing gate_push falls back to reviewer:pass
- **WHEN** an active run has a verified workflow name `<wf>` that declares `gate_push` (e.g. `["reviewer:pass", "tech-lead:pass"]`) versus when `<wf>` declares no `gate_push`, `<wf>` is not found in workflow sources, or the run was activated via `PADDOCK_RUN_ID` alone (unknown workflow)
- **THEN** `pdk hook run pre-push` enforces `<wf>`'s `gate_push` requirements when `gate_push` is declared, and falls back to the default `reviewer:pass` requirement when the workflow is unknown or declares no `gate_push`

#### Scenario: Multi-ref push aborts entire push when any single non-deletion ref fails
- **WHEN** stdin supplies multiple pushed refs where at least one non-deletion ref tip SHA passes and another non-deletion ref tip SHA fails gate evaluation (missing/stale/failed verdict), fails input validation (e.g. invalid `PADDOCK_RUN_ID`), or hits a runtime/I/O error (e.g. malformed stdin line or corrupt ledger JSON)
- **THEN** `pdk hook run pre-push` aborts the entire push with exit `3` (gate failed), `2` (validation error), or `1` (runtime/I/O error) and prints diagnostic details on stderr
