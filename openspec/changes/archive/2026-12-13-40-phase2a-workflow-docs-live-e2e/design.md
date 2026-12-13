# Design

## Inherited decisions

- `docs/design/2026-12-13-shared-ledger-and-join-gates.md` — Key Design Decisions:
  - Ledger storage location, `<repo-key>` & atomic writes
  - Fact (`verdict`) vs Derived Memory (`memory`) separation
  - Provenance (`verified` vs `asserted`), `SetRole` anchor clearing & `origin_mode` default
  - Total order for "latest" verdict & WI scoping
  - Join Gate enforcement point & `pre-push` hook failure modes
  - Workflow `gate_<name>` frontmatter format
  - Derived Memory resolution lifecycle
  - Threat model
- `docs/design/2026-12-13-shared-ledger-and-join-gates.md` — Stage 5: Starter Workflow, Docs & Skill Sync, and Live `HERDR_ENV=1` E2E Verification.

## Decisions

1. **Starter workflow gate declarations and slot guidance (`.paddock/workflows/issue-to-pr.md`)**:
   - Declare `gate_integrate = ["reviewer:pass"]` and `gate_push = ["reviewer:pass"]` in the `+++` frontmatter alongside existing `slot_*` bindings. Using role name `"reviewer"` matches the `roleNameSet` validation rule (`gate_<name>` binds Role TOML names, not slot aliases).
   - Add concise, actionable Phase 2a guidance without bloating prompts:
     - Shared Commander overview / Stages / Guardrails: reference `pdk gate check --run <run_id> --sha <sha> --workflow issue-to-pr --gate integrate` at B2-Integrate, `pdk gate check --run <run_id> --sha HEAD --workflow issue-to-pr --gate push` (and opt-in `pdk hook install pre-push`) at B3, `pdk memory list --run <run_id>` for cross-phase context handoff, and the explicit **Commander handoff precondition** (Issue #40 follow-up comment).
     - `## for: reviewer`: instruct recording commit-bound verdicts via `pdk verdict record --sha <sha> --result pass|fail --target wi|spec|final --summary "..."` (noting `target: "spec"` binds to base-branch HEAD before committing `openspec/changes/`) and persisting deferred non-blocking nits via `pdk memory add --type nit --body "..." [--ref <file:line>]`.
     - `## for: tech_lead`: instruct persisting mid-phase micro-decisions via `pdk memory add --type decision --body "..." [--ref ...]`.
     - `## for: coder`: note optional `pdk memory add --type handoff --body "..."` for non-obvious implementation handoff notes.
     - `## for: coordinator`: instruct verifying `pdk gate check --run <run_id> --sha HEAD --workflow issue-to-pr --gate push` (exit `0`) before `git push`, checking `pdk memory list --run <run_id>` for deferred nits/decisions to include in PR/downstream Issue follow-ups, and noting opt-in `pdk hook install pre-push`.

2. **Commander handoff precondition placement (Issue #40 follow-up from Track B1 of #36)**:
   - Record the exact precondition in both `.paddock/workflows/issue-to-pr.md` (shared `## Guardrails (all slots)` / Commander overview) and `docs/workflow/team-development.md` (`## Non-Negotiable Guardrails` and Track B key rules):
     - Before sending a re-review to `reviewer` or handing off to `coder` or `coordinator`, Commander MUST confirm: (1) the upstream agent has settled (`idle`/`done`) and its output was read (`herdr agent read`), and (2) the actual on-disk files / `git diff` / commit SHA match what is claimed in the downstream prompt.

3. **Documentation & embedded skill synchronization**:
   - Updating `skills/paddock/SKILL.md` automatically updates `pdk skill print` via `//go:embed` (`skills/embed.go`). Verify via `go run ./cmd/pdk skill print` and `mise run ci`.
   - Update `docs/ROADMAP.md` to move Phase 2a from `## Active Design & Phased Foundation` into `## Completed` with exact links to Design Doc (PR #35), Stage 1 Issue #36 (PR #41), Stage 2 Issue #37 (PR #43), Stage 3 Issue #38 (PR #46), Stage 4 Issue #39 (PR #50), and Stage 5 Issue #40.

4. **Isolated Live `HERDR_ENV=1` E2E verification**:
   - Execute against a freshly built `bin/pdk` inside a temporary directory under `~/Workspace/temp/` (`mkdir -p ~/Workspace/temp && E2E_TMP="$(mktemp -d ~/Workspace/temp/paddock-e2e-XXXXXX)"`) using isolated `PADDOCK_STATE_FILE`, `PADDOCK_LEDGER_DIR`, a disposable scratch git repo + linked worktree, and a temporary bare remote (`remote.git`). This avoids mutating the real repository's `.git/hooks/`, the user's `~/.local/state/paddock/state.json`, or the real XDG ledger, while still exercising real live `HERDR_ENV=1` pane spawning, `terminal_id`-anchored `pdk context`, and `pdk close`.

## Target Files & Synchronization Checklist

| File | Required Updates |
| :--- | :--- |
| `.paddock/workflows/issue-to-pr.md` | Add `gate_integrate = ["reviewer:pass"]` and `gate_push = ["reviewer:pass"]` in `+++` frontmatter; add `pdk verdict`, `pdk memory`, `pdk gate check`, and opt-in `pdk hook` guidance in shared overview and `reviewer`/`tech_lead`/`coder`/`coordinator` slots; add Commander handoff precondition; verify `pdk workflow validate issue-to-pr` exits `0`. |
| `docs/workflow/team-development.md` | Integrate Phase 2a ledger/memory/gate/hook steps (`pdk verdict`, `pdk memory`, `pdk gate check`, `pdk hook`, workflow `gate_<name>` declarations, and role-change `terminal_id` anchor clearing via `pdk role set` / `SetRole`) into Track B (Stages B1–B3, PR Triage, Guardrails); add explicit Commander handoff precondition (verify upstream `idle`/`done` + `herdr agent read` + on-disk files/`git diff`/commit SHA before re-review or downstream `coder`/`coordinator` dispatch). |
| `README.md` | Document `pdk verdict record|list`, `pdk memory add|list`, `pdk gate check` (including exit codes `0`/`3`/`1`/`2`, `--workflow`/`--gate`/`--require`/`--allow-asserted`), `pdk hook install|uninstall|status|run pre-push` (and failure-mode semantics), ledger XDG path / `PADDOCK_LEDGER_DIR` / `--ledger-dir`, role-change `terminal_id` anchor clearing (`pdk role set`), and workflow `gate_<name>` frontmatter declarations. |
| `AGENTS.md` | Update `Layout` with Phase 2a files (`repokey.go`, `gitsha.go`, `ledger.go`, `verdict.go`, `memory.go`, `gate.go`, `gate_check.go`, `hook_manage.go`, `hook_run.go`); update `Guidelines` & CLI surface with `pdk verdict`, `pdk memory`, `pdk gate check`, `pdk hook`, `SetRole` anchor clearing on role change, and `gate_<name>` workflow frontmatter. |
| `docs/ROADMAP.md` | Move Phase 2a (Shared Event Ledger, Join Gates & Project Memory) into `## Completed` with Design Doc PR #35 and Issues #36 (PR #41), #37 (PR #43), #38 (PR #46), #39 (PR #50), #40; also update Phase 1 Stage 5 Issue #26 to note PR #34 if helpful. |
| `skills/paddock/SKILL.md` | Sync embedded skill (`pdk skill print`) with `pdk verdict record|list`, `pdk memory add|list`, `pdk gate check`, `pdk hook install|uninstall|status|run pre-push`, `pdk role set` role-change `terminal_id` anchor clearing, and workflow `gate_<name>` declarations. |

## Live `HERDR_ENV=1` E2E Verification Procedure

Run by Commander (or operator) under live `HERDR_ENV=1` after `mise run ci` passes and `bin/pdk` is built. Record verbatim command outputs in the PR `Verification` table.

### 1. Setup isolated temporary fixtures and `trap` cleanup

```bash
set -euo pipefail
REPO_ROOT="$(pwd)"
mkdir -p ~/Workspace/temp
E2E_TMP="$(mktemp -d ~/Workspace/temp/paddock-e2e-XXXXXX)"
export PADDOCK_STATE_FILE="$E2E_TMP/state.json"
export PADDOCK_LEDGER_DIR="$E2E_TMP/ledger"
export PATH="$REPO_ROOT/bin:$PATH"
AGENT_NAME=""

cleanup() {
  if [ -n "$AGENT_NAME" ]; then
    "$REPO_ROOT/bin/pdk" close "$AGENT_NAME" --state-file "$PADDOCK_STATE_FILE" || true
  fi
  if [ -d "$E2E_TMP/repo-main" ]; then
    # Guard: only uninstall when the resolved hooks dir is inside $E2E_TMP;
    # otherwise rely on `rm -rf "$E2E_TMP"` and never touch a global hooksPath.
    hook_dir="$(git -C "$E2E_TMP/repo-main" rev-parse --path-format=absolute --git-path hooks 2>/dev/null || true)"
    case "$hook_dir" in
      "$E2E_TMP"|"$E2E_TMP"/*)
        (cd "$E2E_TMP/repo-main" && "$REPO_ROOT/bin/pdk" hook uninstall pre-push) || true
        ;;
    esac
    git -C "$E2E_TMP/repo-main" worktree remove --force "$E2E_TMP/repo-wt" || true
  fi
  rm -rf "$E2E_TMP"
}
trap cleanup EXIT

# Temporary bare remote + scratch repo + linked worktree
# Note: `git worktree add` is used ONLY inside this disposable scratch fixture repo
# to test cross-worktree `<repo-key>` resolution; for the real repository, always use `wt`.
git init --bare "$E2E_TMP/remote.git"
git init "$E2E_TMP/repo-main"
git -C "$E2E_TMP/repo-main" config user.email "e2e@example.com"
git -C "$E2E_TMP/repo-main" config user.name "Paddock E2E"
# Isolate hooks inside $E2E_TMP so a global core.hooksPath is never touched
git -C "$E2E_TMP/repo-main" config --local core.hooksPath "$E2E_TMP/hooks"
git -C "$E2E_TMP/repo-main" remote add origin "$E2E_TMP/remote.git"
echo "hello" > "$E2E_TMP/repo-main/README.md"
git -C "$E2E_TMP/repo-main" add README.md
git -C "$E2E_TMP/repo-main" commit -m "chore: initial e2e commit"
git -C "$E2E_TMP/repo-main" worktree add -b wt-branch "$E2E_TMP/repo-wt" HEAD
HEAD_SHA="$(git -C "$E2E_TMP/repo-main" rev-parse HEAD)"
```

### 2. Verify `pre-push` hook blocks before a verified verdict

```bash
# Install opt-in pre-push hook in the isolated scratch repo
(cd "$E2E_TMP/repo-main" && pdk hook install pre-push && pdk hook status pre-push --json)

# Spawn a reviewer pane anchored to a fresh run_id with --workflow issue-to-pr --slot reviewer
SPAWN_JSON="$(cd "$E2E_TMP/repo-main" && pdk spawn \
  --workflow issue-to-pr --slot reviewer \
  --workflows-dir "$REPO_ROOT/.paddock/workflows" \
  --wi wi-1 --target tab --tab-label "p2a-e2e-rev" \
  --task "Reply with READY only; do not edit files." --wait --json)"
echo "$SPAWN_JSON"
RUN_ID="$(printf '%s' "$SPAWN_JSON" | python3 -c 'import json,sys; print(json.load(sys.stdin)["run_id"])')"
AGENT_NAME="$(printf '%s' "$SPAWN_JSON" | python3 -c 'import json,sys; print(json.load(sys.stdin)["agent_name"])')"
PANE_ID="$(printf '%s' "$SPAWN_JSON" | python3 -c 'import json,sys; print(json.load(sys.stdin)["pane_id"])')"

# Confirm gate check fails with exit 3 before verdict
rc=0
(cd "$E2E_TMP/repo-main" && pdk gate check --run "$RUN_ID" --sha "$HEAD_SHA" \
  --workflow issue-to-pr --gate push --workflows-dir "$REPO_ROOT/.paddock/workflows" --json) || rc=$?
echo "gate_before_verdict_exit=$rc"
test "$rc" -eq 3

# Confirm git push with active PADDOCK_RUN_ID is blocked (non-zero) by the pre-push hook
rc=0
(cd "$E2E_TMP/repo-main" && PADDOCK_RUN_ID="$RUN_ID" git push origin HEAD:refs/heads/e2e-test) || rc=$?
echo "push_before_verdict_exit=$rc"
test "$rc" -ne 0
```

### 3. Record `verified` verdict and derived memory from inside the spawned `reviewer` pane

Do **not** rely on child-pane environment variable inheritance (`PATH`, `PADDOCK_STATE_FILE`, or `PADDOCK_LEDGER_DIR`). Substitute the expanded absolute paths (`$REPO_ROOT` and `$E2E_TMP`) explicitly into the prompt sent to `$AGENT_NAME` via `herdr agent prompt --wait`:

```bash
herdr agent prompt "$AGENT_NAME" "$(cat <<EOF
Run these exact commands in bash (do not edit any files) and return their verbatim JSON outputs:
cd "$E2E_TMP/repo-main"
"$REPO_ROOT/bin/pdk" context --state-file "$E2E_TMP/state.json" --json
"$REPO_ROOT/bin/pdk" verdict record --sha HEAD --result pass --target wi --summary "phase2a live e2e pass" --state-file "$E2E_TMP/state.json" --ledger-dir "$E2E_TMP/ledger" --json
"$REPO_ROOT/bin/pdk" memory add --type nit --body "non-blocking e2e nit" --ref "README.md:1" --state-file "$E2E_TMP/state.json" --ledger-dir "$E2E_TMP/ledger" --json
EOF
)" --wait
```

Verify from `herdr agent read "$AGENT_NAME"` that:
- `pdk context --state-file <abs> --json` resolves the spawned pane's `run_id`, `wi_id`, `role: "reviewer"`, `workflow: "issue-to-pr"`, `slot: "reviewer"`, and live `terminal_id`.
- `pdk verdict record --json` emits `"provenance": "verified"`, `"actor_role": "reviewer"`, `"origin_mode": "fleet"`, `"commit_sha": "<HEAD_SHA>"`, `"run_id": "<RUN_ID>"`.
- `pdk memory add --json` emits `"kind": "memory"`, `"memory_type": "nit"`.

### 4. Verify cross-worktree `<repo-key>`, memory isolation, gate PASS, and `pre-push` hook PASS

```bash
# From the linked worktree ($E2E_TMP/repo-wt): identical <repo-key> resolves the same ledger
(cd "$E2E_TMP/repo-wt" && pdk verdict list --run "$RUN_ID" --json)
(cd "$E2E_TMP/repo-wt" && pdk memory list --run "$RUN_ID" --type nit --json)
(cd "$E2E_TMP/repo-wt" && pdk gate check --run "$RUN_ID" --sha "$HEAD_SHA" \
  --workflow issue-to-pr --gate push --workflows-dir "$REPO_ROOT/.paddock/workflows" --json)

# From repo-main: git push now passes through the pre-push hook (exit 0)
(cd "$E2E_TMP/repo-main" && PADDOCK_RUN_ID="$RUN_ID" git push origin HEAD:refs/heads/e2e-test)
```

### 5. Clean up (automatic via `trap cleanup EXIT`, and verifiable explicitly)

`cleanup` runs automatically on script exit (including on error) to execute `pdk close "$AGENT_NAME" --state-file "$PADDOCK_STATE_FILE"`, a guarded `pdk hook uninstall pre-push` (only when the resolved hooks dir is inside `$E2E_TMP`), `git worktree remove --force "$E2E_TMP/repo-wt"`, and `rm -rf "$E2E_TMP"`. After exit, confirm `test ! -e "$E2E_TMP"` and `pdk list --agents-only` shows no leftover `p2a-e2e-rev` pane.

## Risks / Trade-offs

- **Global role dependency for `pdk workflow validate` on `.paddock/workflows/issue-to-pr.md`** → The starter workflow binds standard team roles (`planner`, `tech-lead`, `researcher`, `coder`, `reviewer`, `coordinator`) and `gate_integrate`/`gate_push` reference role `reviewer`. Verify both with installed global roles and (if needed in CI/clean environments) with a temporary `--roles-dir` fixture.
- **Live E2E pane side effects or leftover hooks/state** → Isolate `PADDOCK_STATE_FILE`, `PADDOCK_LEDGER_DIR`, scratch git worktrees, bare remote, and `core.hooksPath` (`--local core.hooksPath "$E2E_TMP/hooks"`) inside `~/Workspace/temp/paddock-e2e-XXXXXX` (never `/tmp` and never installing hooks in the real `harness-paddock` checkout or a global hooks dir), and register `trap cleanup EXIT` so `pdk close` and `rm -rf "$E2E_TMP"` always execute even on failure.
- **Docs drift against actual CLI flags** → Cross-check every documented flag and exit code against `internal/cli/{verdict,memory,gate,hook}.go` before finalizing edits.

## Escalation

<!-- Empty. Record here and stop if live E2E uncovers a defect or hits a Design Doc Revisit Trigger (e.g., terminal_id anchor mismatch inside spawned reviewer pane or repo-key divergence across linked worktrees). -->
