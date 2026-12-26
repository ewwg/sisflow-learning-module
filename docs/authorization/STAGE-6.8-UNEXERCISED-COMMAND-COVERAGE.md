# Stage 6.8 — Registry command coverage inventory

Status: source-tracing pass 2 (targeted source review)
Repository baseline reviewed: `main` at `9822f644a863b8d87e07233c47a489279a72313f`
Scope: the 33 Governance commands absent from the Stage 6.8 PostgreSQL audit export.

## 1. Interpretation of the audit

The Stage 6.8 read-only audit found:

- 56 registered Governance commands;
- a `local-user-superuser-can-*` allow rule for every registered command;
- Authorization Audit evidence for 23 commands;
- no Authorization Audit evidence for the 33 commands listed below.

`NOT_EXERCISED` means that no matching Registry audit observation was present in
the exported audit window. It does **not** prove that an HTTP handler, service
method, legacy authorization check, or unit test is absent.

Do not add synthetic audit rows or mutate historical processes, policy pins,
decisions, parity observations, or audit records to make coverage appear
complete.

## 2. Unexercised command inventory

All commands below are `NOT_EXERCISED` in the Stage 6.8 Registry audit.
Source tracing below distinguishes confirmed runtime paths from command names
that are only present in the published Policy Graph or have no confirmed
runtime binding in the reviewed entry points.

| Area | Command | Source-tracing result |
|---|---|---|
| Administrative apparatus | `administrative_apparatus.appointments.manage` | No runtime binding confirmed in reviewed Governance entry points |
| Administrative apparatus | `administrative_apparatus.records.manage` | No runtime binding confirmed in reviewed Governance entry points |
| Administrative apparatus | `administrative_apparatus.reports.prepare` | No runtime binding confirmed in reviewed Governance entry points |
| Cross-department governance | `department.decision.override` | No runtime binding confirmed in reviewed Governance entry points |
| Interdepartmental cooperation | `governance.consultation.open` | Runtime path and Registry enforcement confirmed; see §3 |
| Interdepartmental cooperation | `governance.message.send` | Runtime path and Registry enforcement confirmed; see §3 |
| Interdepartmental cooperation | `governance.recommendation.send` | Runtime path and Registry enforcement confirmed; see §3 |
| Interdepartmental cooperation | `governance.request.send` | Runtime path and Registry enforcement confirmed; see §3 |
| Interdepartmental cooperation | `governance.role.command` | No runtime binding confirmed; not exposed by the reviewed `governance_execute` tool schema |
| Intervention | `intervention.propose` | No Governance command binding confirmed; a separate AI-intervention proposal service exists but does not authorize or emit this Registry operation; see §3.6 |
| Methodology | `methodology.change.propose` | No runtime binding confirmed in reviewed Governance entry points |
| Methodology | `methodology.department.organize` | No runtime binding confirmed in reviewed Governance entry points |
| Methodology | `methodology.department.override` | No runtime binding confirmed in reviewed Governance entry points |
| Methodology | `methodology.executor.assign` | No runtime binding confirmed in reviewed Governance entry points |
| Methodology | `methodology.material.review` | No runtime binding confirmed in reviewed Governance entry points |
| Methodology | `methodology.program.review` | No runtime binding confirmed in reviewed Governance entry points |
| Methodology | `methodology.standard.set` | No runtime binding confirmed in reviewed Governance entry points |
| Process lifecycle | `process.complete` | Internal Workflow transition in assignment approval; no separate Registry request is issued for this command; see §3 |
| Process lifecycle | `process.escalate` | No process-escalation Registry binding confirmed; deadline escalation for interdepartmental requests uses `governance.report.submit`, not this command; see §3.7 |
| Profile block | `profile_block.domain.coordinate` | No runtime binding confirmed in reviewed Governance entry points |
| Regime control | `regime_control.code.approve` | No runtime binding confirmed in reviewed Governance entry points |
| Regime control | `regime_control.code.propose` | No runtime binding confirmed in reviewed Governance entry points |
| Regime control | `regime_control.decision.override` | No runtime binding confirmed in reviewed Governance entry points |
| Regime control | `regime_control.explanation.request` | No runtime binding confirmed in reviewed Governance entry points |
| Regime control | `regime_control.information.request` | No runtime binding confirmed in reviewed Governance entry points |
| Regime control | `regime_control.inspection.conduct` | No runtime binding confirmed in reviewed Governance entry points |
| Regime control | `regime_control.report.submit` | No runtime binding confirmed; the separate `governance.report.submit` interaction operation is not this command |
| Regime control | `regime_control.restriction.apply` | No runtime binding confirmed in reviewed Governance entry points |
| Regime control | `regime_control.sanction.issue` | No runtime binding confirmed in reviewed Governance entry points |
| Regime control | `regime_control.sanction.modify` | No runtime binding confirmed in reviewed Governance entry points |
| Regime control | `regime_control.violation.escalate` | No runtime binding confirmed in reviewed Governance entry points |
| Regime control | `regime_control.violation.record` | No runtime binding confirmed in reviewed Governance entry points |
| Regime control | `regime_control.violation.review` | No runtime binding confirmed in reviewed Governance entry points |

"Not confirmed" is deliberately not equivalent to "does not exist". Pass 2
also inspected the repository tree for feature-specific modules and reviewed
`internal/ai/intervention_manager.go`,
`internal/ai/governance_interaction_requests.go`,
`internal/governance/registry.go`, and the relevant Governance tool and service
paths. The 27 commands other than the four interactions and internal
`process.complete` still have no matching Registry-enforced Governance runtime
binding confirmed in this review. This is a bounded source-review result, not
a claim that every possible call site in the repository has been exhaustively
proved absent.

## 3. Source-confirmed runtime paths and enforcement

### 3.1 Four interdepartmental interaction commands

The current `governance_execute` tool schema exposes `send_message`,
`send_request`, `send_recommendation`, and `open_consultation`.

`governanceCommandForArgs` maps these operations to, respectively:

- `governance.message.send`;
- `governance.request.send`;
- `governance.recommendation.send`;
- `governance.consultation.open`.

Each operation reaches `GovernanceRuntime.createInteraction`. Before inserting
the interaction or enqueueing its dispatch record, `createInteraction` calls
`interactionAuthority`, which resolves the process-pinned Organization/Policy
graphs (or the configured active graph selection for a processless interaction)
and calls `authorizeGovernanceInteraction`.

`authorizeGovernanceInteraction` submits the exact operation, trusted actor,
recipient target, graph pins, and request correlation ID to
`GovernanceProcessReadAuthorization.AuthorizeGovernanceOperation`. It persists
the Registry decision through `GraphStore.ObserveRegistryDecision` and returns
an enforcement error for any non-allowed decision. The interaction INSERT and
dispatch enqueue occur only after that authorization succeeds.

Result: these four commands have a concrete Registry-enforced runtime path.
Their absence from the Stage 6.8 audit is a test/exercise coverage gap, not
evidence that the runtime adapter is missing.

### 3.2 `process.complete`

`process.complete` is present in the assignment approval lifecycle in
`internal/governance/assignments.go`. On `AssignmentAction(action="approve")`,
the transaction resolves the parent Workflow transitions using
`advancePinnedProcessTx`, with `process.complete` included for the applicable
Workflow version.

This is an internal Workflow transition inside the assignment approval
transaction. The reviewed code does not issue a separate
`GovernanceRegistryAuthorizationRequest` for `process.complete` at that point.
The user-facing approval action is `assignment.review_result`; it is that
operation which must be evaluated at the authorization boundary.

Therefore `process.complete` should not be counted as an independently
exercised Registry operation unless a separate authorized entry point is
introduced intentionally. Do not add a synthetic audit event to improve the
command coverage count.

### 3.3 Process HTTP authority path

The current Governance HTTP handler uses:

- `StartProcessWithAuthority` for `POST /api/v1/governance/processes`;
- `AdvanceProcessWithAuthority` for `POST /api/v1/governance/processes/{id}/advance`.

The AI `governance_execute` path for `start_process` and `advance_process` also
uses these authority-aware methods. The reviewed production entry points do
not use the compatibility `AdvanceProcess` Shadow Mode method.

### 3.4 Other source-confirmed Registry integration points

- `internal/governance/assignments.go`
  - `CreateDirective` calls `loadAuthorizedProcessTx` with `directive.issue`.
  - `CreateAssignmentWithExecution` calls `loadAuthorizedProcessTx` with
    `assignment.create`.
  - Assignment lifecycle methods use authorized-process loading for their
    corresponding `assignment.*` operations.
- `internal/governance/analysis_decision.go`
  - analysis decision handling constructs a Registry request for
    `analysis.decide`.
- `internal/governance/authority_store.go`
  - `StartProcessWithAuthority` constructs a Registry request for
    `workflow.start`.
  - `AdvanceProcessWithAuthority` delegates to the authority-aware transition
    path; authorization is evaluated before process advancement.
  - policy reauthorization constructs a Registry request for
    `process.policy.reauthorize`.
- `internal/ai/governance_process_authorization.go`
  - existing-process operations use `AuthorizationService`;
  - processless Governance operations and `assignment.read` use a separate
    interaction authorization path;
  - non-allowed outcomes and service errors fail closed.


### 3.5 Command descriptor metadata is not proof of runtime binding

`internal/governance/registry.go` sets `ExecutionState` to `contract_only` when
`DefaultCommands()` does not explicitly provide a value. In the reviewed
registry, `workflow.start`, `workflow.advance`, and `process.complete` are
explicitly marked `runtime_control`; most other commands, including the four
working interdepartmental interaction commands, retain the default
`contract_only` descriptor value.

Therefore `ExecutionState` alone is not a reliable runtime-coverage oracle:
the four interaction commands have real Registry-enforced handlers despite
that descriptor default. Runtime coverage must be determined from the call
path and the authorization/persistence boundary, not from the descriptor field
alone. The Methodology entries are explicitly documented in the source as
policy-addressable contracts that remain `contract_only` until dedicated
runtime handlers are registered.

### 3.6 `intervention.propose` is not the Governance command adapter

`internal/ai/intervention_manager.go` contains
`InterventionManager.Propose`, which persists records in
`public.ai_interventions` and appends `ai_intervention_events`. This is a
separate AI-intervention subsystem. The reviewed implementation does not
construct a Governance Registry request for `intervention.propose`, and the
`governance_execute` schema does not expose a matching operation.

Do not treat the existence of `InterventionManager.Propose` as proof that the
Governance command is implemented or Registry-enforced. A future integration
must explicitly bind the command to a trusted actor, target/resource, graph
pins, Registry authorization, and an atomic persistence boundary.

### 3.7 Similar names do not establish command equivalence

`GovernanceInteractionDeadlineWorker` escalates overdue interdepartmental
requests to Owner, but the reviewed request workflow authorizes the resulting
report through `governance.report.submit`. It does not issue
`process.escalate` or `regime_control.violation.escalate`.
Likewise, `governance.report.submit` is distinct from
`regime_control.report.submit`. These command identifiers must not be merged
or counted as exercised aliases.

## 4. E2E acceptance contract

For each independently invocable Registry-enforced command, add PostgreSQL
tests for the following cases where applicable:

1. **Allowed** — valid actor, current published graph pins, valid resource
   binding; operation succeeds and one correlated Registry decision is saved.
2. **Denied** — actor/resource relation is explicitly false; operation is
   rejected and no protected state mutation is committed.
3. **Indeterminate** — remove one required trusted fact; operation is rejected
   (fail closed), with the missing fact visible in the decision.
4. **Audit failure** — force Registry decision/audit persistence to fail;
   protected operation does not commit.
5. **Binding mismatch** — actor, recipient, process, Organization pin, or
   Policy pin differs from the server-resolved resource; request is rejected.
6. **Idempotency/replay** — retry the same request where supported; no
   duplicate protected mutation is produced.

For the four interaction commands, exercise all four operation mappings through
`governance_execute`, and verify the Registry decision is correlated with the
interaction's actor, recipient, process, and pinned graph versions.

Tests must create new isolated processes and fixtures. They must not update or
repair historical records.

## 5. Execution order

1. Build PostgreSQL E2E coverage for the four independently invocable
   interdepartmental interaction commands, including actor/recipient/process
   binding, allow/deny/indeterminate outcomes, audit failure, and replay.
2. Continue targeted tracing of the 27 commands for which no Registry-enforced
   Governance runtime binding was confirmed in pass 2.
3. For every confirmed runtime path, verify the exact Registry operation and
   whether authorization is performed before the protected mutation.
4. Classify each command as:
   - independently invocable and Registry-enforced;
   - implemented only as an internal Workflow transition;
   - implemented but not Registry-enforced;
   - registered but no runtime entry point found in the reviewed source scope.
5. Add PostgreSQL E2E tests only for real, independently invocable operations.
6. Re-run the Stage 6.8 read-only audit and compare only newly created evidence.

## 6. Known deferred defect

`local-user / assignment.create` may omit the six explicit subject role facts
(`content_provider`, `curator`, `learner`, `owner`, `psychologist`, `trainer`)
from the actual authorization request even when
`subject.role.owner-superuser=true`. Registry then returns `indeterminate`.

This defect is deliberately deferred. Fix it in current source/new requests


## 7. Pass 2 source references

Reviewed against repository `main` at the baseline commit recorded above:

- `internal/governance/registry.go` — `CommandRegistry.Register` and
  `DefaultCommands`; blob `1200ff3655448bc723812ab56dc475dc56235d88`.
- `internal/ai/governance_tools.go` — `governance_execute` schema and
  operation dispatch; blob `c7b470da3f3072c24b21ea4f6f0721fcf48744c8`.
- `internal/ai/governance_interactions.go` — interaction authority and
  creation path; blob `ad3cc65f3686d72e88f9e1dde8b2726f028d91c1`.
- `internal/ai/governance_interaction_requests.go` — request/report and
  deadline escalation paths; blob `9c65a6611ee3aab9ee4dfd588e1bf6545d506057`.
- `internal/ai/intervention_manager.go` — separate AI intervention subsystem;
  blob `69be3310defb1f1895e99275e6d05b637f6ff9a8`.
- `internal/governance/assignments.go` — assignment approval and internal
  `process.complete` transition; blob `f3080c105c54bea0b10b06decbccb96b27034eb5`.
- `internal/httpapi/governance_handler.go` — HTTP process authority routes;
  blob `64c9ecb7175e0a3e8a9450d627e1c872873156c8`.
