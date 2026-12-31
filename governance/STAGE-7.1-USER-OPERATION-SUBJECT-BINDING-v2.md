# SisFlow Stage 7.1 — User Operation Subject Binding v2

**Date:** 2026-12-31
**Status:** superseded by v3; retained as historical decision
**Supersedes:** the `External user-operation access` subject binding in the earlier Stage 7.1 decision. It does not supersede the separate organizational participant-restriction design.

## 1. Identity model

- The SisFlow system user / learner is `sissy`. In the Organization Graph, `sissy` is a human participant with the `learner` role.
- `owner` is an AI participant and the organization's autonomous management agent (Boss). It is not the user and must not replace the user in user-operation authorization.
- The human owner of the SisFlow installation is outside the organization and interacts with it through Owner. The external owner is not represented as a user-operation subject or Organization Graph participant.
- `local-user` is not the SisFlow user, not an Organization Graph participant, and not an authorization principal/subject in the new contract.

## 2. User Operation Authorization contract

The HTTP-facing user-operation adapter resolves a fixed, server-owned principal and subject:

- principal: `user/sissy`;
- subject: `user/sissy`;
- decision type: `user.operation.access`;
- scope: `user.operation.access`;
- resources: enabled `ai_role` and server-resolved `conversation`;
- policy: `sisflow-user-operation-access@2`;
- Rule Set: `sisflow-user-operation-access.default@2`.

The principal and subject are not accepted from request JSON, query parameters, model output, or client headers. They are resolved by trusted server code. The policy is evaluated through the existing shared AuthorizationService / Policy Engine and its append-only audit. No second evaluator is introduced.

## 3. Data-scope compatibility is separate

Existing conversation and memory rows may retain `user_id='local-user'`. This is a legacy storage partition key, not proof that `local-user` is a person or authorization subject. The current migration does not rewrite these rows. The user-operation resource resolver may resolve a conversation in either the canonical `sissy` storage partition or the explicitly recognized legacy single-user partition, but the authorization principal, subject, constraint lookup and policy facts are always `user/sissy`.

The current HTTP data-store wiring may continue using the legacy storage key until a separately tested storage migration introduces `sissy` as the canonical write scope and dual-reads legacy records. Such a migration must preserve the existing 107 conversation records and other user data without rewriting their historical ownership fields.

## 4. Policy versioning

- Policy/Rule Set v1 content and audit history remain unchanged; its document lifecycle status becomes `retired` as part of atomic v2 publication, consistent with the Registry one-published-version invariant.
- Migration `20261231_01_user_operation_access_sissy_v2.sql` adds policy v2 and Rule Set v2.
- Runtime pins v2 explicitly.
- Active constraints for the new subject are stored as `subject_kind='user'`, `subject_id='sissy'`. No legacy constraints are automatically reassigned.
- Existing deny precedence, allow-list intersection, server-owned facts and fail-closed behavior are retained.

## 5. Separate Governance restriction contract

Manager authorization for `regime_control.restriction.apply` remains a Governance/IAC decision about an AI manager actor and a target Organization Graph participant. It is not interchangeable with user-operation access authorization. Any participant-restriction effect must have its own explicit resource/effect contract and be evaluated through the same shared AuthorizationService with its own Rule Set and server-resolved facts.

## 6. Safeguards

- No identity alias among `user/sissy`, AI `owner`, external installation owner, and legacy storage key `local-user`.
- No mutation of published v1, historical constraints, conversations, decisions, or audit rows.
- Missing/indeterminate facts do not become an allow.
- No request-supplied actor, subject, target role, graph version, or trusted fact.
- No migration of old rows is part of this stage.


## 7. Corrected binding — v3

The v2 `user/sissy` subject kind was insufficient: it represented the SisFlow learner as a generic user and did not verify that `sissy` was an active human participant with an active `learner` role in the published Organization Graph.

The corrected v3 contract is:

- principal: `participant/sissy`;
- subject: `participant/sissy`;
- subject resolution: server-side lookup in the latest published `sisflow-organization` graph;
- required participant facts: participant `sissy` exists, has `kind=human`, `status=active`, and has an active assignment to the defined `learner` role;
- policy: `sisflow-user-operation-access@3`;
- Rule Set: `sisflow-user-operation-access.default@3`.

The v2 policy and Rule Set remain historical and are not rewritten. Migration v3 retires v2 and publishes v3 atomically. No existing constraint, conversation, or audit row is migrated. The legacy `local-user` storage partition remains separate from the authorization identity.
