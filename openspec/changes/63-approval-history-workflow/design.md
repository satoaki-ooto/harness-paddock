# Design

## Inherited decisions

- `docs/design/2026-12-19-approval-history.md` — Key design decisions (all locked; none reopened):
  - *Provide observations for external analysis* — workflows record structured evidence for external consumers; no built-in aggregation, ranking, `eval`, or `max_scope`.
  - *Record once after the interaction* — one submission per interaction is a workflow convention with no exactly-once delivery guarantee; a failed write surfaces the gap without blind retries or repeating/undoing the human action.
  - *Preserve unknowns without follow-up* — resumed work alone leaves `choice`, `choice_source`, and unconfirmed `effective_scope` dimensions as `"unknown"`; observers never ask follow-up questions just to complete a record.
  - *Separate the approval stream from run events* — approvals live under `<ledger-root>/approvals/events/`; Memory remains optional in the run ledger (`pdk memory add`) with its existing validation rules and never feeds gates.
  - *Use a user-wide history with optional context* — out-of-run prompts (such as workspace trust) omit `subject` and `--repo-context`; in-run prompts may include explicit `subject` (`run_id`, `role`) and opt-in `--repo-context`.
  - *Store only structured fields* — raw commands, arguments, paths, dialog text, and rule strings stay out of approval CLI arguments, records, and Memory.
  - *Keep approval handling with humans and harnesses* — the human answers the prompt directly; the observer never sends approval keys or treats past choices as authorization.
- `docs/design/2026-12-19-approval-history.md` — Stage 2: Use the record in a team workflow.
- Archived change `2026-12-19-62-approval-history` — locked CLI flags (`pdk approval record [--repo-context] [--ledger-dir DIR] [--json]`, `pdk approval list [--ledger-dir DIR] [--json]`), closed enum sets (`internal/paddock/approval.go`), and Memory `--ref` validation (`internal/paddock/identity.go:87`, non-empty, <= 256 bytes, no ASCII control chars — accepts `apv-<unixnano>-<16hex>` directly).

## Decisions

### 1. File boundaries and parallel Work Item split

| WI | Owned files (exclusive) | Depends on | Scope |
|---|---|---|---|
| **WI-1** (parallel A) | `.paddock/workflows/issue-to-pr.md`, `docs/workflow/team-development.md`, `skills/paddock/SKILL.md`, `docs/ROADMAP.md` | Committed B1 spec SHA | Repo-local workflow guidance, English team-development docs (procedure + both walkthroughs + guardrails), embedded `paddock` skill sync, and Roadmap update |
| **WI-2** (parallel B) | `internal/cli/approval_walkthrough_test.go` | Committed B1 spec SHA | Hermetic offline Go test suite verifying both simulated walkthroughs, sensitive-content exclusion, optional Memory `--ref <event_id>`, failure surfacing without append/echo, and `pdk workflow validate issue-to-pr` |

- WI-1 and WI-2 own completely disjoint file sets and can run **in parallel** in separate worktrees branched from the committed B1 spec SHA.
- Both WI-1 and WI-2 pass `mise run ci` independently: WI-1 updates docs/workflow/embedded skill and passes existing tests + `pdk workflow validate issue-to-pr`; WI-2 adds offline CLI walkthrough tests exercising the already-shipped Stage 1 CLI and validates `.paddock/workflows/issue-to-pr.md` with a hermetic temporary `--roles-dir` fixture.
- During B2-Integrate, merging WI-1 and WI-2 runs WI-2's `pdk workflow validate issue-to-pr` test directly against WI-1's updated `.paddock/workflows/issue-to-pr.md`.
- No WI may modify production Go code (`cmd/`, `internal/paddock/*.go`, non-test `internal/cli/*.go`) or global `~/.config/paddock/workflows/`.

### 2. Observer procedure placement and content (WI-1)

- **`.paddock/workflows/issue-to-pr.md`** (repo-local only):
  - Keep existing `+++` frontmatter (`slot_*`, `gate_integrate`, `gate_push`) intact so `pdk workflow validate issue-to-pr` passes offline with zero schema/role changes.
  - Add concise observer approval-observation rules in the shared Commander overview / `## Guardrails (all slots)` covering:
    1. Human answers blocked prompts directly; observer never sends approval keys or treats past choices as authorization.
    2. Record once after the interaction via `pdk approval record [--repo-context] --json < payload.json` using closed enumerations only.
    3. Record `choice` + `choice_source` (`observed` or `human_report`) when known; when only resumed work is visible, leave `choice`, `choice_source`, and unconfirmed `effective_scope` fields as `"unknown"` and never ask follow-up questions just to fill gaps. Never assume effective permission from an offered option or a confirmed choice alone.
    4. Keep raw commands, arguments, paths, dialog text, and rule strings out of approval CLI arguments, records, and Memory. When a run exists, optionally link a non-sensitive note via `pdk memory add --type decision|nit|handoff --body "..." --ref <event_id>`.
    5. Surface recording failures (exit `2` validation or exit `1` write/runtime failure) visibly without blind retries or repeating/undoing the human action.
- **`docs/workflow/team-development.md`** (English only):
  - Add a dedicated `## Approval Observation Procedure (Phase 2b)` section (and update the existing `Never auto-approve blocked prompts` guardrail) with:
    - Step-by-step observer lifecycle aligned with `docs/design/2026-12-19-approval-history.md`.
    - Explicit sensitive-content prohibition and optional Memory `--ref <event_id>` usage when a run exists (noting Memory remains optional with existing validation rules and never feeds gates).
    - Failure-handling rules (exit `2` / `1`, no blind retries, never repeat or undo the human action).
    - Both reference walkthroughs with exact valid JSON payloads and `pdk` commands (Decision 3).
- **`skills/paddock/SKILL.md`**:
  - Update Section 4 (`blocked` handling) and add a concise Phase 2b approval-observation subsection so `pdk skill print` stays synchronized with the repo-local workflow and `docs/workflow/team-development.md`.
- **`docs/ROADMAP.md`**:
  - Move Phase 2b (Approval History) from `## Active Design & Phased Foundation` into `## Completed`, citing `docs/design/2026-12-19-approval-history.md`, Stage 1 Issue #62 (PR #65), and Stage 2 Issue #63.

### 3. Reference walkthrough payloads and verification contract (WI-1 & WI-2)

Both walkthroughs use the exact Stage 1 schema (`internal/paddock/approval.go`) and share one isolated ledger root in the verification test so an external reader (`pdk approval list --json`) can inspect both observations together:

1. **Walkthrough 1 — Simulated Git prefix prompt (in-run, known disagreement)**:
   - Context: inside a scratch Git checkout with an active run (`run-walkthrough-1`, subject role `coder`), opt-in `--repo-context`.
   - Scenario: harness (`agy`) displays a Git command approval dialog offering single use, session prefix, persistent prefix, and deny. Observer recommends `once`; human answers directly and explicitly reports choosing `session` (`human_report`). Effective permission rule is not confirmed (`effective_scope` dimensions all `"unknown"`).
   - Payload:
     ```json
     {
       "kind": "approval",
       "harness": "agy",
       "request_kind": "command",
       "operation": "git",
       "offered": [
         {"choice": "once"},
         {"choice": "session", "match": "prefix"},
         {"choice": "persistent", "match": "prefix"},
         {"choice": "deny"}
       ],
       "recommendation": "once",
       "choice": "session",
       "choice_source": "human_report",
       "effective_scope": {
         "duration": "unknown",
         "match": "unknown",
         "target": "unknown"
       },
       "subject": {
         "run_id": "run-walkthrough-1",
         "role": "coder"
       }
     }
     ```
   - Optional Memory note: `pdk memory add --run run-walkthrough-1 --type decision --body "Human chose broader session approval than once recommendation; review git prefix rules in retrospective." --ref <event_id> --ledger-dir <dir> --json`.
   - External-reader assertion: `recommendation == "once"`, `choice == "session"`, `choice_source == "human_report"` (comparable known disagreement) while `effective_scope` remains `{"duration":"unknown","match":"unknown","target":"unknown"}` (no assumed effective permission). Memory lists the note with `refs` containing `<event_id>`.

2. **Walkthrough 2 — Simulated workspace trust prompt (outside a run, unknown outcome)**:
   - Context: non-Git directory, `HERDR_ENV` unset, no `--repo-context`, no `subject`, no Memory note.
   - Scenario: harness (`agy`) paused on a workspace trust prompt; observer sees only resumed work and does not ask follow-up questions to fill gaps. Target class (`worktree`) is known while duration and match remain `"unknown"`; `offered` is `null` (prompt options not fully observed) and `recommendation` is `"none"`.
   - Payload:
     ```json
     {
       "kind": "approval",
       "harness": "agy",
       "request_kind": "workspace_trust",
       "operation": "unknown",
       "offered": null,
       "recommendation": "none",
       "choice": "unknown",
       "choice_source": "unknown",
       "effective_scope": {
         "duration": "unknown",
         "match": "unknown",
         "target": "worktree"
       }
     }
     ```
   - External-reader assertion: listing the shared ledger root returns 2 records (1 per interaction); partitioning comparable known pairs (`recommendation` not in `{"none","unknown"}` and `choice != "unknown"`) vs unknown choices (`choice == "unknown"`) cleanly separates Walkthrough 1 (1 known disagreement) from Walkthrough 2 (1 unknown outcome with `choice_source: "unknown"`, `effective_scope.duration: "unknown"`, `effective_scope.target: "worktree"`).

3. **Sensitive-content exclusion assertion (WI-2)**:
   - Define simulated raw prompt canary strings (raw command/arguments, filesystem path, dialog text, and rule string) that exist only in the simulated interaction context.
   - Assert none of those canary strings appear in the CLI argument slices passed to `pdk approval record` or `pdk memory add`, in any persisted JSON file under `<ledger-root>/approvals/events/` or `<ledger-root>/<repo-key>/runs/`, or in the `pdk approval list --json` / `pdk memory list --json` outputs.

4. **Failure surfacing & offline workflow validation (WI-2)**:
   - Submit an invalid payload containing a raw `"command"` field -> exits `2`, appends no event, leaves the 2 valid walkthrough records untouched, and never echoes the rejected input.
   - Run `pdk workflow validate issue-to-pr --workflows-dir <repo>/.paddock/workflows --roles-dir <temp-roles-dir>` using a hermetic temp roles directory declaring the standard team roles (`planner`, `tech-lead`, `researcher`, `coder`, `reviewer`, `coordinator`) -> exits `0`.

## Risks / Trade-offs

- **Offline `pdk workflow validate` role dependency in clean CI environments** → `.paddock/workflows/issue-to-pr.md` binds global standard roles (`planner`, `tech-lead`, `researcher`, `coder`, `reviewer`, `coordinator`). WI-2's test supplies a hermetic temporary `--roles-dir` fixture so `mise run ci` passes offline even without `~/.config/paddock/roles/`, while WI-1's verification also checks `go run ./cmd/pdk workflow validate issue-to-pr` directly.
- **Prompt budget in `.paddock/workflows/issue-to-pr.md`** → Keep the approval observation instructions concise and structured in the shared overview/Guardrails so spawned agents receive clear rules without bloating prompt tokens.
- **Documentation drift against Stage 1 CLI** → All documented payloads, flags, enum values, and exit codes in WI-1 are cross-checked against `internal/paddock/approval.go`, `internal/cli/approval.go`, `internal/paddock/memory.go`, and WI-2's executable walkthrough test.

## Escalation

None. No Design Doc `Revisit trigger` (`docs/design/2026-12-19-approval-history.md`, Key design decisions table) is hit by this change.
