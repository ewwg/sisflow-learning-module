# SisFlow — Process Binding PostgreSQL Acceptance and Next Governance Mutation Boundary

**Date:** 2026-12-27
**Status:** Process Subject–Resource binding acceptance — PASS for the exercised PostgreSQL E2E paths.
**Source snapshot reviewed:** `sisflow-learning-module-v2-20261226-131815.zip`
**SHA-256:** `aded82f64bf7c1ba49006a50e248a5415bf99f51ace761ce965f3feaf08e3e5b`
**Runtime test evidence:** user-provided console output after applying `sisflow-process-binding-spoof-resistance-v1.patch`.

## 1. Acceptance evidence

The user applied the Stage 6.8 audit-result addendum and the process-binding spoof-resistance test patch. `gofmt` completed successfully.

The following PostgreSQL-backed test passed without cache:

```text
go test ./internal/ai -run TestGovernanceProcessReadAuthorizationPostgresE2E -count=1 -v
PASS
ok github.com/sisflow/learning-module/internal/ai 13.131s
```

All four test subcases passed:

- assigned agent reads process;
- unassigned agent cannot read process;
- assigned agent reads process events;
- unassigned agent cannot read process events.

The test also exercised two security assertions inside the unassigned-agent scenario:

1. A `ResourceRef` naming a different, existing process from the process bound to `SubjectRef` is rejected at `resource.resolve`. The test verifies that this rejected mismatch writes no Registry audit decision.
2. A caller attempts to supply `resource.process.access=true`, `resource.created_by=trainer`, `subject.role.owner=true`, and `resource.target.role.owner=true` inside the structured resource selector. The PostgreSQL-backed Fact Provider remains authoritative: the unassigned Trainer receives `resource.process.access=false`, and the persisted fact provenance identifies `governance-process-access-fact-provider` and the decoy process source reference.

The broader package verification also passed without cache:

```text
go test ./internal/ai ./internal/iac -count=1
ok github.com/sisflow/learning-module/internal/ai 168.014s
ok github.com/sisflow/learning-module/internal/iac 1.535s
```

## 2. Scope of the PASS

This closes the tested Process Subject–Resource binding and server-fact spoofing cases for the PostgreSQL-backed process-read and process-event-read path.

It does not prove that every Governance command, HTTP route, AI tool, worker, or mutation has migrated to the universal AuthorizationService. It does not authorize removal of legacy evaluators or a global enforcement cutover.

No historical process, policy pin, decision, parity observation, binding, or audit row was modified by this acceptance step. The test uses isolated fixtures and cleans up its own test records.

## 3. Source review: current mutation boundaries

The supplied source snapshot shows several mutation paths already calling the Registry adapter as an authoritative decision, while retaining legacy results as parity evidence:

| Mutation family | Source path | Registry behavior in reviewed snapshot |
|---|---|---|
| `workflow.start` | `internal/governance/authority_store.go` — `StartProcessWithAuthority` | Evaluates Registry before process insert; persists correlated observation with process creation |
| `workflow.advance` | `internal/governance/authority_store.go` → `internal/governance/store.go` — `advanceProcessWithAuthority` / `advanceProcess` | Calls Registry enforcement before transition mutation |
| `analysis.decide` | `internal/governance/analysis_decision.go` — `DecideAnalysis` | Calls `enforceRegistryRequest` before recording decision and transition |
| `process.policy.reauthorize` | `internal/governance/authority_store.go` — `ReauthorizeProcessPolicy` | Calls Registry before changing the process policy pin, then re-locks and revalidates the source state |
| Directive/assignment lifecycle writes | `internal/governance/assignments.go` — `loadAuthorizedProcessTx` and callers | Calls Registry enforcement on the shared authorized-process path |
| Interaction create/close/decline paths | `internal/ai/governance_interactions.go`, `internal/ai/governance_interaction_requests.go` | Calls the generic AuthorizationService using actor, recipient, process and pinned graph context |

These observations are limited to the named methods in the reviewed source snapshot. They are not a declaration that all related HTTP or worker entry points have equivalent coverage.

## 4. Next concrete mutation gap: AI interaction worker replies

The source snapshot shows `GovernanceInteractionWorker.persistReply` in `internal/ai/governance_interaction_worker.go` still performing its own legacy authorization sequence:

1. `requireRoleGovernancePermission`;
2. `AuthorityEngine.AuthorizeForRecipient` against the pinned Organization and Policy Graphs;
3. `Store.AuthorizeIAC`;
4. insertion of the reply interaction and completion of the related request.

Unlike the interaction creation and request close/decline paths, this worker reply path does not call `authorizePinnedGovernanceInteraction` / the generic AuthorizationService in the reviewed snapshot.

### Planned bounded change

Migrate only the worker's reply authorization decision to the existing Registry-backed pinned-interaction helper, preserving:

- the actual AI participant (`original.To`) as the acting subject;
- the original sender as the target recipient;
- the original interaction's exact Organization and Policy pins;
- the existing command mapping (`governance.message.send` for message replies; `governance.report.submit` for request/consultation reports);
- reply idempotency, unique constraints, lifecycle checks, and notification behavior.

Do not replace the AI participant with `local-user`, Owner, or a generic system actor. Do not remove role capability metadata until it has been classified separately from normative authorization.

The implementation must add PostgreSQL E2E coverage proving an allowed reply is audited by Registry and a denied reply creates no reply interaction or request-state mutation. Audit persistence failure must also block the reply.

## 5. Separate later gap: deadline escalation worker

`GovernanceInteractionDeadlineWorker.escalateOne` currently changes request state and writes `overdue` / `escalated` events with actor `system`, then queues notifications. The reviewed implementation does not evaluate the universal AuthorizationService before this mutation.

This requires a separately specified service principal and narrowly scoped Registry operation. Do not reuse `process.escalate` automatically: that registered command is described as escalation of a workflow process, whereas this worker escalates an interdepartmental request. Do not impersonate the sender, recipient, or Owner.

Deadline escalation is therefore recorded as a separate follow-up, not bundled into the worker-reply migration.

## 6. Explicitly out of scope

- HTTP assignment-list and dispatch-status read authorization;
- interaction list/read authorization;
- ConversationEnd / chat permission integration;
- global Governance enforcement cutover or removal of PolicyEngine, IAC, or role metadata;
- the deferred `local-user / assignment.create` missing-role-facts defect;
- all historical processes, graph pins, decisions, parity observations, and audit records.

## 7. Next acceptance gate

The next implementation is the bounded migration of `GovernanceInteractionWorker.persistReply` to the Registry-backed pinned-interaction authorization path, with isolated PostgreSQL E2E coverage for allow, deny, and audit failure. Deadline escalation remains a distinct design and implementation task.
