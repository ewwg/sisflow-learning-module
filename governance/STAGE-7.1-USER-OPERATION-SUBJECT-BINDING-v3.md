# SisFlow Stage 7.1 — User Operation Subject Binding v3

**Date:** 2026-12-31  
**Status:** implementation decision  
**Supersedes:** the v2 user-operation subject kind (`user/sissy`) and the external-user subject binding in the earlier Stage 7.1 decision.

## 1. Identity model

- `sissy` is the SisFlow system user and learner, represented in the Organization Graph as an active human participant with an active `learner` role assignment.
- `owner` is an AI participant and the organization's autonomous management agent. It is not the SisFlow user and must not replace `sissy` in user-operation authorization.
- The human owner of the SisFlow installation is outside the organization and interacts through Owner. The external owner is not a user-operation subject or Organization Graph participant.
- `local-user` is a legacy storage partition key only. It is not a person, Organization Graph participant, authorization principal, or authorization subject.

## 2. User Operation Authorization contract

The trusted HTTP-facing adapter resolves:

- principal: `participant/sissy`;
- subject: `participant/sissy`;
- decision type: `user.operation.access`;
- scope: `user.operation.access`;
- resources: enabled `ai_role` and server-resolved `conversation`;
- policy: `sisflow-user-operation-access@3`;
- Rule Set: `sisflow-user-operation-access.default@3`.

The principal ID and subject selector are fixed by trusted server code. They are not accepted from request JSON, query parameters, model output, or client headers.

Before returning the subject, the resolver loads the latest published `sisflow-organization` graph and validates its envelope and graph definition. It requires the `sissy` participant to exist as `kind=human`, `status=active`, and to have an active assignment to a defined `learner` role. Missing, invalid, unavailable, or nonconforming graph data fails closed. The resolved graph ID/version and learner facts are included in the audited resolved-subject snapshot.

The request is evaluated by the existing shared AuthorizationService, normalized Policy Engine, and append-only authorization audit. No second evaluator is introduced.

## 3. Data-scope compatibility

Existing conversation and memory rows may retain `user_id='local-user'`. This remains a legacy storage partition key, not an authorization identity. User-operation authorization always uses `participant/sissy`; conversation resolution can access the canonical `sissy` partition and the explicitly recognized legacy partition.

This stage does not rewrite existing conversation, memory, constraint, or audit rows. A future storage migration may introduce `sissy` as the canonical write scope and dual-read legacy records, but it must preserve all existing records and must not infer ownership solely from the legacy key.

## 4. Policy versioning

- v1 and v2 remain stored and unchanged as historical Registry documents and Rule Sets.
- v3 is the active policy and Rule Set. It binds the subject kind to `participant` and the ID to `sissy`.
- The v3 migration retires v2 and publishes v3 atomically, preserving publication history.
- Active constraints for this contract use `subject_kind='participant'`, `subject_id='sissy'`.
- No old constraints are automatically reassigned. The migration refuses promotion if active `user/sissy` constraints exist, requiring explicit review rather than silently dropping their effect.
- Deny precedence, allow-list intersection, server-owned facts, exact Rule Set pinning, and fail-closed behavior are retained.

## 5. Separate Governance restriction contract

Manager authorization for `regime_control.restriction.apply` remains a Governance/IAC decision about an AI manager actor and a target Organization Graph participant. It is not interchangeable with user-operation access authorization. Any participant-restriction effect must have its own explicit resource/effect contract and be evaluated through the same shared AuthorizationService with its own Rule Set and server-resolved facts.

## 6. Safeguards

- No identity alias among `participant/sissy`, AI `owner`, external installation owner, and legacy storage key `local-user`.
- No request-supplied actor, subject, target role, graph version, or trusted fact.
- No mutation of published v1/v2 content, historical constraints, conversations, decisions, or audit rows.
- Missing/indeterminate facts do not become an allow.
- No new punishment semantics without an applicable Code of Violations article.
