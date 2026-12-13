# Proposal

## Issue

- Issue: #37
- Design doc: `docs/design/2026-12-13-shared-ledger-and-join-gates.md` — Stage 2

## Why

See Issue #37 (`Goal` and `Why now`) and Stage 2 of `docs/design/2026-12-13-shared-ledger-and-join-gates.md`: ephemeral `reviewer` and phase-scoped `tech-lead` panes lose deferred non-blocking nits, mid-phase micro-decisions, and cross-phase handoff notes once closed unless they are persisted as `kind: "memory"` events in the shared ledger while staying strictly isolated from fact verdicts.

## What Changes

- Extend `paddock.Event` additively with `memory_type` (`decision` | `nit` | `handoff`), `body`, and `refs` (`[]string`) while keeping `schema_version: 1` unchanged, and add a read-only `LoadAllRunEvents` helper so `pdk memory list` can query across all runs for a `<repo-key>` when `--run` is omitted.
- Add `ResolveRepoKeyOrCWD` in `internal/paddock/repokey.go` so `pdk memory add` and `pdk memory list` resolve the canonical git `<repo-key>` inside git repositories and fall back to the canonical `cwd`-derived `<repo-key>` outside git repositories, while keeping `ResolveRepoKey` strictly git-only for `pdk verdict`.
- Add `AddMemory` and `ListMemory` domain services in `internal/paddock/memory.go` reusing `ErrInvalidInput`, enforcing fail-fast validation on `--type`, `--body`, `--run`, `--wi`, `--mode`, and `--ref`, populating defaults from verified `ResolvePaneContext` under `HERDR_ENV=1` with graceful fallback to explicit flags when untracked or stale, and filtering `kind: "memory"` events strictly apart from `kind: "verdict"` events.
- Add `pdk memory add` and `pdk memory list` CLI subcommands (`internal/cli/memory.go`, wired in `internal/cli/cli.go`) with repeatable `--ref`, text/JSON output, exit code `2` on usage/validation errors and extra positional arguments, and exit code `1` on runtime/I/O/corrupt-ledger errors.

## Capabilities

### New Capabilities
- `project-memory`: Run-scoped derived project memory persistence and querying (`pdk memory add` and `pdk memory list`) for `decision`, `nit`, and `handoff` notes with non-git canonical `cwd` `<repo-key>` fallback, best-effort `HERDR_ENV=1` pane context defaults, and strict isolation from `kind: "verdict"` facts.

### Modified Capabilities
<!-- None. openspec/specs/event-ledger/spec.md already requires pdk verdict list to exclude non-verdict events, and Event is extended additively at schema_version: 1. -->

## Impact

- Affected code:
  - `internal/paddock/repokey.go`, `repokey_test.go` — `ResolveRepoKeyOrCWD` canonical `cwd` fallback outside git repositories (reusing `FormatRepoKey`; `ResolveRepoKey` unchanged).
  - `internal/paddock/ledger.go`, `ledger_test.go` — additive `Event` fields (`MemoryType`, `Body`, `Refs` at `LedgerSchemaVersion = 1`) and read-only `LoadAllRunEvents` helper.
  - `internal/paddock/memory.go`, `memory_test.go` — `MemoryAddRequest`, `MemoryListRequest`, `AddMemory`, `ListMemory`, `HERDR_ENV=1` context default/fallback resolution, and verdict/memory cross-isolation unit tests.
  - `internal/cli/memory.go`, `memory_test.go`, `internal/cli/cli.go` — `pdk memory add|list` CLI flags (including repeatable `--ref`), text/JSON formatting, dispatch wiring, and offline CLI tests (including `pdk verdict list` excluding `kind: "memory"` events).
- Dependencies: Depends on Stage 1 (#36, already landed). Go standard library only; no external dependencies.
- Negative scope (intentionally unchanged):
  - `internal/paddock/verdict.go` and `internal/cli/verdict.go` — `ListVerdicts` already filters `ev.Kind == "verdict"`, and `ResolveRepoKey` remains git-only; only verified via tests that `pdk verdict list` excludes `kind: "memory"` events.
  - Memory resolution lifecycle (`pdk memory resolve`, `--open-only`, status state machines).
  - Join gate evaluation (`pdk gate check`) and workflow `gate_<name>` declarations (Stage 3).
  - Opt-in `git pre-push` hook (`pdk hook`, Stage 4).
  - Starter workflow updates, documentation/skill sync, and live `HERDR_ENV=1` E2E verification (Stage 5).
  - Ledger retention or garbage collection.
