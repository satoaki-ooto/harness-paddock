# Design Doc: Introducing `extra_args` to Role Definitions

# Background

`harness-paddock` (`pdk` / `pdkctl`) orchestrates role-assigned child coding agents in isolated git worktrees using `worktrunk` (`wt`) and Herdr.

Today, agent CLIs (`claude`, `agy`, `devin`, etc.) frequently pause for workspace trust confirmation or permission approvals whenever a new worktree directory is opened, requiring manual human intervention. Because each CLI uses different flags and value conventions for trust and permission modes (for example, `agy --mode`, `claude --permission-mode`, and `devin --respect-workspace-trust` / `--permission-mode`), it is safer and more maintainable to let users declare CLI-specific startup arguments (`extra_args`) explicitly in Role TOML definitions rather than having `pdk` implicitly bypass workspace trust.

However, the current Role TOML parser (`internal/paddock/roles.go`) only supports flat string values. Introducing `extra_args` requires carefully designing the schema, tokenizer/parser, `default_kind` consistency rules, `--kind` override boundaries, and argument conflict validation against CLI trailing arguments and reserved flags.

# Goal

Enable Role definitions (TOML) to pass CLI-specific startup arguments (`extra_args`) safely and predictably, while establishing a clean parser and argument-resolution boundary that can accommodate future Role schema growth.

# Goal Impact

- Reduces manual interruptions caused by workspace trust and permission prompts when spawning child agents in new worktrees, improving autonomous and parallel execution reliability.
- Preserves arguments containing spaces or quotes (such as tool allowlist patterns or paths with spaces) without fragile shell-splitting bugs.
- Structurally prevents mismatches between a Role's target CLI and its `extra_args`, collisions with reserved flags (`--model`, `--effort`, etc.), and cross-boundary duplicate flag conflicts between Role definitions and CLI trailing arguments.

# In-Scope

- Add a string-array field `extra_args` (`[]string`) to the Role TOML schema.
- Extend the Go standard-library-only TOML parser to return typed values (`string` / `[]string`) and safely parse string arrays (single-line, multi-line, `#` comments inside arrays, `"..."` escape sequences, trailing commas, empty arrays, and line-numbered syntax errors).
- Reject Roles at load time when `extra_args` is non-empty and `default_kind` is empty.
- Disallow overriding a Role's `default_kind` via `--kind` when `default_kind` is set, explicitly limiting runtime overrides to `model` and `effort` (documenting this breaking change in `README.md` and the next release notes).
- Introduce an argument validation and ordering boundary that rejects the following conflicts as errors, then emits arguments in the order `model/effort -> Role extra_args -> CLI trailing args`:
  - Cross-boundary duplicate flag names (tokens starting with `-`, normalized to the substring before `=`) appearing in both Role `extra_args` and CLI trailing `-- <args...>` (repeated flags within a single side remain allowed).
  - Reserved flags owned by `AgentProfile` (`ModelFlag` / `EffortFlag`: `--model`, `--effort`, `--thinking`, `--reasoning`) appearing in either Role `extra_args` or CLI trailing arguments.
- Surface resolved `extra_args` for pre-flight inspection in `pdk role get` (adding `model`, `effort`, and `extra_args` to text output, plus `--json`) and `pdk spawn --dry-run` (via existing `planned_commands`).

# Non-Goals (Out-of-Scope)

- Implicit auto-trust in `pdk` itself (unconditionally marking unknown repositories as trusted).
- Scope-based restrictions blocking `extra_args` in project-local `.paddock/roles/*.toml`. Isolating untrusted repositories is deferred to process-level sandboxing (e.g., `nono`) rather than Role-scope filtering.
- Adding third-party TOML parser dependencies or supporting unneeded TOML types (nested tables, numbers, booleans, dates, or single-quoted literal strings `'...'`).
- Building a per-CLI flag semantics table (whether each flag takes a value or is repeatable) or attempting automatic flag deduplication.
- Adding new fields to the `SpawnResult` JSON schema (existing `planned_commands` already exposes resolved arguments).

# Overview

At the Role loading boundary (`TOML Typed Value Parser` & `Role Schema Validator`), `extra_args` is strictly tokenized and type-checked as a string array, and any Role with non-empty `extra_args` and an empty `default_kind` is rejected fail-fast. At the spawn resolution boundary (`Spawn Resolver`), `Kind Override Guard` enforces `default_kind` immutability, and `Arg Conflict Validator` rejects reserved flags and cross-boundary duplicate flags before `Agent Argument Builder` concatenates arguments in the order `model/effort -> Role extra_args -> CLI trailing args` for both Herdr-native (`herdr agent start`) and pane-wrapped (`herdr pane run`) launchers.

## Map of Changes

### Boundaries and Delta (Static)

#### Before

```mermaid
flowchart TD
    RoleTOML["Role TOML (string keys only)"] --> Parser["Flat String Parser"]
    Parser --> RoleSpec["RoleSpec (name, default_kind, model, effort, instructions)"]
    CLI["pdk spawn (--kind, --model, --effort, -- args)"] --> Resolver["Spawn Resolver (--kind overwrites default_kind)"]
    RoleSpec --> Resolver
    Resolver --> ArgBuilder["Agent Argument Builder (model, effort, CLI args)"]
    ArgBuilder --> Launcher["Herdr Launcher (agent start / pane run)"]
```

#### After

```mermaid
flowchart TD
    RoleTOML["Role TOML (string + string array extra_args)"] --> Tokenizer["TOML Typed Value Parser (stdlib: string / string[])"]
    Tokenizer --> SchemaCheck["Role Schema Validator (type check + require default_kind when extra_args set)"]
    SchemaCheck --> RoleSpec["RoleSpec (+ extra_args []string)"]
    CLI["pdk spawn (--kind, --model, --effort, -- args)"] --> KindGuard["Kind Override Guard (reject --kind mismatch when default_kind is set)"]
    RoleSpec --> KindGuard
    KindGuard --> ArgValidator["Arg Conflict Validator (reject reserved flags & cross-boundary duplicate flags)"]
    CLI --> ArgValidator
    ArgValidator --> ArgBuilder["Agent Argument Builder (model/effort -> Role extra_args -> CLI args)"]
    ArgBuilder --> Launcher["Herdr Launcher (agent start / pane run)"]
```

### Data Flow (Dynamic)

```mermaid
sequenceDiagram
    participant Caller as Caller (User / Parent Agent)
    participant Loader as Role Loader & Parser
    participant Resolver as Spawn Resolver
    participant Validator as Arg Conflict Validator
    participant Herdr as Herdr Launcher

    Caller->>Loader: Load Role TOML (project hides global by file)
    Loader->>Loader: Parse typed values (string / string[]) & validate schema
    alt Malformed TOML, wrong type, or extra_args without default_kind
        Loader-->>Caller: Error (with file path & line number where applicable)
    else Valid RoleSpec
        Loader-->>Resolver: RoleSpec (default_kind, model, effort, extra_args)
    end

    Resolver->>Resolver: Check --kind vs default_kind
    alt default_kind is set AND --kind differs
        Resolver-->>Caller: Error (kind override disallowed)
    else Allowed
        Resolver->>Validator: Validate profile reserved flags & cross-boundary duplicates (Role extra_args vs CLI -- args)
        alt Reserved flag or cross-boundary duplicate flag found
            Validator-->>Caller: Error (reserved flag / duplicate flag conflict)
        else Valid
            Validator-->>Herdr: Ordered args (model/effort -> Role extra_args -> CLI args)
            Herdr-->>Caller: SpawnResult (or dry-run planned_commands)
        end
    end
```

# Detailed Design

## Key Design Decisions and Trade-offs

| Decision Topic | Decision | Scenario Considered (Avoided / Accepted) | Revisit Trigger |
| :--- | :--- | :--- | :--- |
| `extra_args` syntax and parser boundary in Role TOML | Use standard TOML string arrays (`extra_args = ["...", "..."]`) with a stdlib typed-value parser (`string` / `[]string`). Support double-quoted `"..."` strings only; reject `'...'`, non-string elements, and trailing tokens after `]` with line-numbered errors. Preserve backward compatibility for existing string keys and update the `deliberate` parser comment. | Splitting a single string on whitespace breaks arguments containing spaces or quotes (e.g., `--allowed-tools "Bash(git *)"`) and would force a breaking migration across all existing Role TOMLs later. Disallowing `'...'` keeps consistency with the existing parser. | When nested tables or complex TOML types are needed and maintaining the custom stdlib parser outweighs keeping zero external dependencies. |
| Requiring `default_kind` when `extra_args` is non-empty | Reject Roles with `len(extra_args) > 0 && default_kind == ""` at load time. | Without `default_kind`, the `--kind` override guard cannot protect against passing CLI-specific `extra_args` to an arbitrary CLI. Failing fast at load time catches misconfiguration immediately. | When a concrete need arises for CLI-agnostic `extra_args` shared across different agent kinds. |
| Runtime `--kind` override policy | When a Role defines `default_kind`, reject any differing `--kind` flag as an error and restrict runtime overrides to `model` and `effort` (same `--kind`, omitted `--kind`, or empty `default_kind` remain allowed). Document this breaking change in `README.md` and release notes. | Allowing ad-hoc `--kind` overrides lets CLI-specific `extra_args` (such as `devin --respect-workspace-trust`) reach an incompatible CLI and fail—or be silently dropped, causing unintended permission behavior. Changing `kind` belongs in the Role definition. | When a strong operational need emerges to switch CLIs dynamically under a single Role name (at which point per-CLI profiles should be considered). |
| `extra_args` in project-local `.paddock/roles/*.toml` | Allow `extra_args` in both project and global scopes. Preserve existing precedence where a project Role file completely shadows a global Role file of the same name (no field-level merging). | Untrusted third-party repositories could inject dangerous flags via `.paddock/roles/`, but process-level sandboxing (e.g., `nono`) provides a stronger security boundary than Role-scope filtering. | If `pdk` is routinely used on untrusted external repositories without process-level sandboxing. |
| Combining Role `extra_args` with CLI trailing `-- <args...>` and duplicate flags | Concatenate in order `model/effort -> Role extra_args -> CLI trailing args`, and **reject cross-boundary duplicate flag names** (tokens starting with `-`, compared up to `=`) as an error. Allow repeated flags within the same side and do not guess whether a flag takes a following value. | Without a per-CLI flag semantics table, automatic deduplication either leaves orphaned value tokens (e.g., `--mode plan` leaving `plan`) or strips legitimate repeatable flags like `--add-dir`. Plain concatenation lets last-flag-wins CLIs silently override Role settings. Failing explicitly on cross-boundary duplicates is predictable and safe (document that passing `--add-dir` on both sides is an error). | When users frequently need to override or combine the same flag across Role `extra_args` and CLI trailing arguments (consider an explicit override mode or flag-semantics metadata). |
| Collisions with `BuildAgentArgs` reserved flags | Treat `AgentProfile.ModelFlag` and `EffortFlag` (`--model`, `--effort`, `--thinking`, `--reasoning`) as reserved flags; reject them in either Role `extra_args` or CLI trailing arguments and direct callers to use `--model` / `--effort`. | Duplicate model/effort flags cause silent overrides or CLI startup failures. Reusing the same conflict validator keeps validation uniform. | If a CLI requires passing model/effort flags directly through `extra_args` outside `AgentProfile`. |
| Inspection output (`pdk role get` / `--dry-run`) | Add `model`, `effort`, and `extra_args` (formatted on one line via `ShellJoin`, or `-` when empty) to `pdk role get` text output while preserving `--instructions-only`. Keep `SpawnResult` JSON unchanged and rely on existing `planned_commands` (documenting that `<wt_path>` and `<pane_id>` are placeholders). | `dry-run` `planned_commands` already includes assembled `agentArgs`, so no `SpawnResult` schema change is needed. Displaying `model`, `effort`, and `extra_args` together in `role get` improves pre-flight visibility. | When downstream automation requires structured `extra_args` as a dedicated field in `SpawnResult` JSON. |

## Stages of Change

Each stage is an independently verifiable outcome unit (corresponding to one GitHub Issue).

- **Phase 1: Role TOML string-array parser and `extra_args` schema contract**
  - Add `ExtraArgs []string` (`json:"extra_args,omitempty"`) to `RoleSpec` and replace `parseFlatTOML` with a typed-value (`string` / `[]string`) stdlib parser with per-key type validation.
  - Parse single-line and multi-line string arrays (with `#` comments, `"..."` escapes, trailing commas, and empty arrays) while returning line-numbered errors for `'...'`, non-string elements, and trailing tokens after `]`, preserving backward compatibility for existing string keys and updating the `deliberate` comment.
  - Reject Roles with `len(extra_args) > 0 && default_kind == ""` at load time, and verify array parsing, validation, and whole-file project-over-global shadowing with unit tests.
- **Phase 2: `default_kind` override guard and argument conflict validation / concatenation**
  - Reject differing `--kind` overrides when `default_kind` is set (allowing matching `--kind`, omitted `--kind`, empty `default_kind`, and `model` / `effort` overrides).
  - Validate in one shared check that (1) no flag name duplicates across the Role `extra_args` and CLI trailing `-- <args...>` boundary (same-side repetition remains allowed) and (2) no `AgentProfile` reserved flag (`ModelFlag` / `EffortFlag`) appears in Role or CLI extra args.
  - Verify final ordering (`model/effort -> Role extra_args -> CLI trailing args`) and safe quoting across both Herdr-native and `pane run` (`ShellJoin`) paths via unit tests and `DryRun: true`.
- **Phase 3: CLI display, documentation (including breaking change notice), and live verification**
  - Add `model`, `effort`, and `extra_args` (`ShellJoin` single line, `-` when empty) to `pdk role get` text output, preserve `--instructions-only`, and add CLI tests for `role get` and `spawn --dry-run` (no `SpawnResult` schema change).
  - Update `--kind` flag help text, `README.md`, `AGENTS.md`, and embedded `skills/paddock/SKILL.md` for the new contract, and document the `--kind` override breaking change in `README.md` and `v0.2.0` release notes.
  - Configure `extra_args` in live `~/.config/paddock/roles/*.toml` (`agy`, `claude`, `devin`) and verify under `HERDR_ENV=1` that `pdk spawn --branch ... --create` launches cleanly in new worktrees without workspace trust or permission stalls.
