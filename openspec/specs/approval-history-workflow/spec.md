# approval-history-workflow Specification

## Purpose

Defines the Stage 2 team-workflow adoption of approval history: observer procedure and human-control guardrails in `.paddock/workflows/issue-to-pr.md`, `docs/workflow/team-development.md`, and `skills/paddock/SKILL.md`; reference walkthroughs for a known recommendation-vs-choice disagreement and an out-of-run unknown outcome; sensitive-content exclusion with optional run Memory event-ID linkage; failure surfacing without blind retries; and offline workflow validation.

## Requirements

### Requirement: Observer approval procedure and human-control guardrails
The repo-local starter workflow (`.paddock/workflows/issue-to-pr.md`), team workflow documentation (`docs/workflow/team-development.md`), and embedded `paddock` skill (`skills/paddock/SKILL.md`) SHALL instruct observers to record one structured approval observation after an approval interaction while keeping approval control strictly with the human and harness.

#### Scenario: Workflow and guidance instruct recording once while preserving direct human approval
- **WHEN** an operator or agent inspects `.paddock/workflows/issue-to-pr.md`, `docs/workflow/team-development.md`, and `pdk skill print` (`skills/paddock/SKILL.md`)
- **THEN** each document instructs the observer to let the human answer the approval prompt directly and to record once after the interaction via `pdk approval record`
- **AND** each document prohibits sending approval keys on the human's behalf and prohibits treating previous approval decisions as authorization for future requests

### Requirement: Simulated Git prefix prompt walkthrough (known disagreement)
The documented procedure and its verification walkthrough SHALL cover a simulated Git prefix prompt in which the observer recommends a single use (`once`) and the human explicitly reports a different choice (`session` with `choice_source: "human_report"`), producing one structured record from which an external reader can identify the disagreement without assuming the effective permission.

#### Scenario: External reader identifies recommendation-choice disagreement without assuming effective scope
- **WHEN** an observer executes the simulated Git prefix prompt walkthrough (in-run with `recommendation: "once"`, `choice: "session"`, `choice_source: "human_report"`, `offered` containing the prefix options, and `effective_scope` dimensions set to `"unknown"`) and an external reader runs `pdk approval list --json`
- **THEN** the history contains exactly one record for that interaction
- **AND** the external reader identifies a comparable disagreement (`recommendation: "once"` differs from `choice: "session"` with `choice_source: "human_report"`) while `effective_scope` preserves `"unknown"` for `duration`, `match`, and `target` without assuming which permission rule took effect

### Requirement: Simulated out-of-run workspace trust walkthrough (unknown outcome)
The documented procedure and its verification walkthrough SHALL cover a simulated workspace trust prompt outside a run where the observer sees only resumed work, producing one structured record that preserves the unknown choice separately from known disagreements without requiring follow-up questions in either walkthrough.

#### Scenario: External reader separates unknown outcome from known disagreement without follow-up
- **WHEN** an observer executes the simulated out-of-run workspace trust walkthrough (outside Git and outside a run, omitting `subject` and `--repo-context`, with `request_kind: "workspace_trust"`, `choice: "unknown"`, `choice_source: "unknown"`, and `effective_scope.duration: "unknown"`) alongside the Git prefix walkthrough in the same isolated ledger root, and an external reader runs `pdk approval list --json`
- **THEN** the history contains one record per interaction (two records total)
- **AND** the external reader separates the unknown outcome (`choice: "unknown"`, `choice_source: "unknown"`) from the known disagreement (`recommendation: "once"`, `choice: "session"`)
- **AND** neither walkthrough requires asking the human follow-up questions to fill missing observation fields

### Requirement: Sensitive-content exclusion and optional Memory event-ID linkage
The documented procedure and both walkthroughs SHALL keep raw commands, arguments, filesystem paths, dialog text, and rule strings out of approval CLI arguments, stored approval records, and Memory, while allowing an optional non-sensitive run Memory note to reference the approval event ID when a run exists.

#### Scenario: Walkthroughs exclude raw prompt content and optionally link Memory by event ID
- **WHEN** both walkthroughs execute (with the in-run Git prefix walkthrough optionally adding a non-sensitive `pdk memory add` note referencing the returned approval `event_id` via `--ref`)
- **THEN** no raw command, argument, filesystem path, dialog text, or rule string appears in the approval CLI arguments, stored approval files, `pdk approval list --json` output, or stored Memory notes
- **AND** `pdk memory list --run <run_id> --json` returns the non-sensitive Memory note with `refs` containing the exact approval `event_id` (`apv-...`) while Memory validation and gate semantics remain unchanged

### Requirement: Recording failure handling and offline workflow validation
The documented procedure SHALL instruct observers to surface recording failures visibly without blind retries or repeating/undoing the human action, and the updated repo-local workflow `.paddock/workflows/issue-to-pr.md` SHALL pass `pdk workflow validate` offline.

#### Scenario: Procedure surfaces recording failures without blind retries or repeating human actions
- **WHEN** an operator inspects `.paddock/workflows/issue-to-pr.md`, `docs/workflow/team-development.md`, and `skills/paddock/SKILL.md`, and when a recording submission fails validation (exit `2`) or write/runtime I/O (exit `1`)
- **THEN** the procedure instructs surfacing the recording failure visibly without blind retries and without repeating or undoing the human's approval action
- **AND** a rejected submission exits `2`, writes no approval event, leaves existing records intact, and does not echo rejected input

#### Scenario: Updated starter workflow passes pdk workflow validate offline
- **WHEN** an operator or CI runs `pdk workflow validate issue-to-pr` offline against `.paddock/workflows/issue-to-pr.md` (with the declared team roles available)
- **THEN** the command exits `0` with no validation errors
