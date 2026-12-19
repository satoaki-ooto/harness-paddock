# Approval History (Phase 2b)

**Status** — Proposed. The commands and storage layout below are design proposals. No approval command ships today.

## Background

During development an agent paused to run several Git queries. The dialog offered a single execution, a session rule matching a command prefix, a persistent rule, or cancellation. Reviewing the immediate operation answered only part of the question. Which future operations would the choice authorize?

Another agent working outside a run paused to read a skill outside the workspace. When the pane resumed, the observer could see progress but could not tell which option the human had selected. Both cases matter when improving the harness setup.

The [Phase 2a design](2026-12-13-shared-ledger-and-join-gates.md) anticipated a capability table and an external evaluator. This proposal changes that direction for [Pillar 4](../ROADMAP.md#architecture-direction-heterogeneous-fleet--swarm-foundation). First collect evidence about approval decisions. Leave judgment to the agents and permission handling to their harnesses.

## Goal and impact

Give people and agents a way to compare recommendations with known human choices and identify recurring permission requests worth investigating across projects. For example, a retrospective can find cases where a single-use recommendation preceded a session choice, then check how often the actual matching rule was observable. Compare only pairs with a known recommendation and a known choice and report missing observations separately. External consumers perform that analysis.

## Scope

Paddock records and retrieves structured observations. Workflows explain when to record them. The existing [human approval rule](../workflow/team-development.md) stays in force.

Phase 2b does not send keys, approve requests, install hooks, parse shell input, mask credentials, rank similar cases, aggregate results, change harness settings or enforce policy. There is no `eval` or `max_scope`. Human-directed mediation and eventually conditional automation would each need a separate design. A past choice grants no authority.

## Map of changes

The diagrams use a Commander as the observer. Any agent that sees the interaction can fill this role, including one outside a run.

### Before

```mermaid
flowchart LR
    H[Human] -->|Chooses| A[Harness]
    A -->|Prompt in Herdr| C[Commander]
    C -->|Recommendation| H
    C -->|Optional context| M[Run memory]
    V[Run verdicts] --> G[Join gate]
```

### Proposed

```mermaid
flowchart LR
    H[Human] -->|Chooses| A[Harness]
    A -->|Prompt in Herdr| C[Commander]
    C -->|Recommendation| H
    C -->|Optional context| M[Run memory]
    C -->|Record once| P[Approval history]
    P -->|List observations| R[External retrospective]
    V[Run verdicts] --> G[Join gate]
```

### Observation lifecycle

```mermaid
sequenceDiagram
    participant A as Harness
    participant C as Commander
    participant H as Human
    participant P as Paddock
    A-->>C: Approval prompt visible in Herdr
    C->>H: Present options and any recommendation
    H->>A: Respond directly
    alt Choice visible or explicitly reported
        C->>C: Capture known choice and source
    else Only progress visible
        C->>C: Leave choice unknown
    end
    C->>P: Submit one structured observation
    alt Valid and saved
        P-->>C: Event ID
    else Validation or write fails
        P-->>C: Report recording failure
    end
```

The observer records once after the interaction, even when the choice is unknown. Never ask the human for missing data just to complete a record. The observer may miss an interaction entirely. A failed write does not repeat or undo the human action. Surface the gap and avoid blind retries. One submission per interaction is a workflow convention, with no exactly-once delivery guarantee.

## Proposed interface and data

Use `pdk approval record` and `pdk approval list --json` as working names. A single explicit submission appends one event. Listing reads all approval events under the selected local ledger root in timestamp and event ID order, independent of the caller's current directory. It returns an empty array for an empty history. No Git checkout, run, pane or live Herdr connection is required.

The following illustrative payload describes a Git request where the agent recommended a single execution and only observed that work resumed. Paddock adds schema version, event ID and UTC recording time.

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
  "choice": "unknown",
  "choice_source": "unknown",
  "effective_scope": {
    "duration": "unknown",
    "match": "unknown",
    "target": "unknown"
  }
}
```

- Separate the requested operation from the breadth of the permission. In this example both reusable options describe prefix matching. If their matching rules differ, preserve the association per option. A displayed prefix option describes an offer. Even a confirmed session choice alone does not establish which rule took effect.
- Distinguish a known absence of a recommendation (`none`) from an unobserved recommendation (`unknown`).
- Record an observed choice or an explicit human report with its source. Leave each unconfirmed fact unknown. For workspace trust, a known target class such as a worktree can coexist with an unknown duration. A refusal is a choice, never a duration.
- Use code-defined enumerations for harness, operation, request type, options, recommendation, choice, source and scope dimensions. Include explicit unknown values. Reject unsupported fields and invalid values before writing. The recorder maps unfamiliar UI concepts to unknown. Never store raw commands, arguments, paths, dialog text, rule strings, arbitrary labels or explanations. Omit unrepresentable details. Validation diagnostics identify the expected field and allowed values without echoing rejected input.
- Repository, run and role context are optional. Use only opaque, bounded correlation keys for repository and run context. Omit unsupported identifiers. Subject context is explicit. Never substitute the observing pane’s identity for the requesting agent. Exact field names, permitted identifiers, option representation and validation errors belong in the implementation specification.

### Offered options

The Stage 1 implementation specification must require an explicit `offered` value and preserve these three states through recording, storage and JSON output.

| Observation | JSON value of `offered` |
|---|---|
| The observer missed the prompt or saw only part of the option list. | `null` |
| The observer saw the entire prompt and confirmed it displayed no options, as with a free-form reply prompt. | `[]` |
| The observer saw the complete list of one or more options. | A nonempty array of option objects, as in the Git example above. |

Reject a missing key, the scalar `"unknown"` and placeholder entries such as `["unknown"]`. An unknown attribute of an observed option may still use the scalar `"unknown"`. Preserve each option's matching rule. The implementation specification must define canonical ordering and duplicate handling.

When the array is nonempty, a known choice must match an offered option. A human may report a choice even when the observer recorded `null` or `[]`.

### Optional repository correlation

Only include repository context on explicit request. Within one ledger root, derive a stable opaque identifier from the canonical Git common directory so linked worktrees group together. Keep repository names, paths and the existing name-bearing repo key out of both the event and its JSON export. This limits direct disclosure in exported observations. It does not promise anonymity or conceal neighboring run directories from local readers. The approval reader needs no reverse lookup into the run ledger. A Memory note can reference the approval event ID. The implementation specification will define the identifier format.

## Persistence and isolation

Propose a dedicated append-only stream at `<ledger-root>/approvals/events/` using the existing local ledger root selection and atomic file publication pattern. Keep files private to the local user. Scope is one ledger root across repositories, with no network synchronization. A consumer with access to that root can read cross-project metadata.

Phase 2a stores events under `<ledger-root>/<repo-key>/runs/<run_id>/events/`. Its write path requires both coordinates. Keep that contract intact. Reserve the approvals directory and use a separate record type, schema version, reader and writer, without synthetic runs or changes to the run schema. A malformed approval file should fail the approval query visibly and leave memory, verdict and gate reads unaffected. Different ledger roots have separate histories. After an interrupted write, retrying can duplicate an event. A recorded choice describes history. The harness remains authoritative for permissions currently in force.

## Key design decisions and trade-offs

| Decision | Scenario and trade-off | Revisit trigger |
|---|---|---|
| Provide observations for external analysis | Counting decisions in Paddock would duplicate agent workflows. Missing records limit completeness. | A retrospective needs an observation that the export cannot represent. |
| Record once after the interaction | A crash before recording loses the case. Two events would require correlation and recovery. | A retrospective finds missing interactions in Herdr history that change its recommendation. |
| Preserve unknowns without follow-up | Resuming a pane cannot distinguish temporary from lasting permission. Fewer cases can be compared. | A harness exposes reliable structured outcomes. |
| Separate the approval stream from run events | Runless records require their own reader. This keeps damaged history out of gate reads. | Consumers need a combined timeline or cannot fit the full history in memory. |
| Use a user-wide history with optional context | Run-only storage misses ad hoc trust prompts. Shared history needs care across project boundaries. | Projects require stricter separation or distinct retention policies. |
| Store only structured fields | A raw prompt can contain credentials. Coarse labels cannot reconstruct the exact command or rule. | A concrete improvement requires distinctions the vocabulary cannot express. |
| Keep approval handling with humans and harnesses | Historical decisions cannot safely authorize a new request. Recording alone leaves approval pauses in place. | Evidence supports a separately reviewed mediation experiment. |

## Stages of change

Each stage is a candidate for one Issue and one OpenSpec change.

### Stage 1 — Record and retrieve approval observations

**Outcome** — An observer can save one structured case and retrieve it across repositories without a run.

**How to verify**

- With an isolated ledger root, list an empty history, record the Git example outside Git without Herdr, then list it from two unrelated repositories. Both return the same single event with unknown choice and scope. Check owner-only access to newly created directories and files (0700 and 0600 on Unix).
- Inside a managed Herdr pane with a known run, omit subject context. Confirm that the observer's run, role and pane ID do not appear as subject facts.
- With repository context explicitly enabled, compare records from two linked worktrees. Their correlation keys match and neither record exposes the repository name or path.
- Record a known decision. Verify that recommendation, choice and observed scope round-trip independently. Distinguish absent and unknown recommendations.
- Record and list all three `offered` states. Verify that `null`, `[]` and a nonempty array with distinct per-option match types survive the round trip. Reject omissions, placeholder entries and known choices absent from a nonempty list.
- Reject a raw command field and a token-like operation value without appending or echoing either input, including in argument parsing errors.
- Concurrent successful submissions remain individually readable. A malformed approval event causes a visible list failure while the same run's memory, verdict and gate results remain unchanged.

### Stage 2 — Use the record in a team workflow

**Outcome** — An observer can follow a documented procedure and supply evidence for a retrospective without controlling the child pane.

The procedure must keep raw input out of CLI arguments and out of Memory. Where a run exists, an observer may put a non-sensitive explanation in existing Memory and reference the approval event ID. Memory remains optional and retains its existing validation rules.

**How to verify** — Walk through a simulated Git prefix prompt and an out-of-run workspace trust prompt. In one case the human reports a different choice from the recommendation. In the other only resumed work is visible. Confirm one record per interaction, no follow-up for missing data and no raw prompt content. An external reader can identify the disagreement and the unknown outcome separately. Check that the workflow still requires human approval and validates offline.
