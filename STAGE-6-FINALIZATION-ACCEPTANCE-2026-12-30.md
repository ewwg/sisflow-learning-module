# SisFlow — Stage 6 finalization boundary and acceptance

**Reviewed source baseline:** `7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b`  
**Date:** 2026-12-30

## Scope

Stage 6 closes Registry-backed authorization for existing Governance runtime operations and the enforcement boundaries around their protected mutations. It does not create business handlers for policy-addressable department commands that have no independent runtime implementation. It does not include Stage 7 AI-role/conversation endpoint authorization or Learning Resource Authorization.

## Required implementation correction

The Dispatch status endpoint must not read `governance_assignment_dispatch` by arbitrary assignment ID. The supplied implementation patch reuses the existing `assignment.read` Registry boundary by first resolving the server-owned `sissy` assignment list through `GraphStore.ListAssignmentsForParticipant`, then checking exact assignment ID and assignee before calling `Dispatch.GetStatus`. The actor is never accepted from query, body, or headers. Registry failure and indeterminate outcomes fail closed; an assignment outside the participant's visible list returns 404 without querying Dispatch status.

This uses the existing Policy Graph rule `participant-can-read-own-assignments`; it does not introduce a new command, principal, policy rule, or schema migration. Route-level tests are included for the allowed, invisible-assignment and authorization-error cases. They have not been executed in this environment.

## Worker lifecycle classification

`GovernanceInteractionWorker.markRequestInProgress` is an automatic worker transition performed after the dispatch row has been claimed and before the recipient AI processes the request. It is not a recipient-authored acceptance/approval decision. The actual recipient response or decline is separately authorized through `governance.report.submit` before reply persistence. The transition therefore belongs to internal execution progress, not to an independently invocable participant command. It must remain idempotent and scoped to the exact interaction ID claimed by the worker. It must not be reported as proof that the recipient approved the request. The `reviewed` event currently uses the recipient ID as its actor; that attribution should be treated as the logical recipient whose request is being processed, not as evidence of a separate human approval.

`GovernanceInteractionDeadlineWorker.escalateOne` is different: it is a business escalation and already has its own Registry operation and service principal.

## Command inventory disposition

- Independently invocable runtime operations are protected by Registry at their mutation/read boundary.
- The four interaction commands (`governance.message.send`, `governance.request.send`, `governance.recommendation.send`, `governance.consultation.open`) have real Registry-backed runtime paths. Their command descriptor default `contract_only` is not used as a coverage oracle.
- `process.complete` is an internal Workflow transition within the authorized `assignment.review_result` transaction, not an independent authorization request.
- The remaining 28 policy-addressable commands without independent runtime bindings remain explicitly non-live contracts. Stage 6 does not fabricate handlers or synthetic audit rows for them. They require separate business contracts and implementation before they can be called runtime features.
- The known deferred `local-user / assignment.create` missing-role-facts issue remains deferred; no historical decisions are rewritten.

## Historical and parity evidence

Do not rewrite historical parity observations. `not_comparable` is not a parity success and remains recorded as such. Stage 6 runtime acceptance is based on actual Registry enforcement and positive/negative/indeterminate/fail-closed tests for implemented operations, not on changing historical parity labels to `match`.

No historical process, graph version, policy pin, assignment, interaction, decision, parity observation, or authorization audit row is modified by this patch.

## Verification required for final close

Run from the repository root with the isolated test database configured:

```powershell
go test ./internal/governance ./internal/ai ./internal/httpapi -count=1
go test ./... -count=1
```

Then run the Stage 6 read-only PostgreSQL audit package. The final acceptance record must show:
- all persisted process pins resolve to exact immutable Registry Rule Sets;
- no invalid pin or missing normalized Rule Set;
- all correlated parity audit references resolve to the exact `request_id`;
- no duplicate request IDs;
- append-only protection is enabled;
- the actual interaction, deadline, Dispatch and Owner-review E2E paths pass;
- Dispatch status cannot be read for an assignment outside the server-resolved participant scope.

A green Go suite without the PostgreSQL E2E database configured is not sufficient evidence for database-backed Stage 6 closure. The read-only audit script is a single consolidated report; it does not manufacture missing E2E observations or repair historical parity rows.
