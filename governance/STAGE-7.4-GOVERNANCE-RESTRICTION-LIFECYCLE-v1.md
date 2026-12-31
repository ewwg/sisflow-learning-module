# Stage 7.4 — Governance Restriction Lifecycle v1

Status: implementation patch prepared; PostgreSQL/IAC execution tests remain pending in the user's project environment.

## Contract

The new Governance tool operations are `apply_restriction` and `revoke_restriction`. The acting participant is resolved from the server-side AI role and active Organization Graph. No actor, participant, issuer, or role identifier is accepted as a tool argument.

Both lifecycle operations use the existing published IAC operation `regime_control.restriction.apply` because that is the currently published authority contract for the Regime and Control Head and Owner. The service does not bypass IAC when the adapter is missing: it fails closed. No Policy Graph version is rewritten or silently changed. A dedicated revoke authority can be introduced later as a new Policy Graph version if the organization decides to distinguish the two powers.

The target is checked against the selected published Organization Graph and then evaluated through the configured IAC authorizer with object `subject:{target}` and `TargetSubjectID`. The current runtime effect is intentionally limited to the active human learner participant `sissy`, because that is the only participant whose user-operation constraints are consumed by the Stage 7 shared AuthorizationService. The tool rejects other targets rather than creating restrictions that have no enforcement consumer.

## Apply

`payload` must contain:

- `target_subject_id`: exactly `sissy`;
- `reason`: non-empty, at most 2000 characters;
- `valid_until`: future RFC3339 timestamp (restrictions are temporary);
- `rules`: 1–100 entries with `operation_id`, `resource_type`, `selector_type`, `selector_value`, and `effect`.

Allowed resource types are `ai_role`, `conversation`, `course`, `module`, `exercise`, and `material`. Selectors are `exact` with a concrete value or `all` with `*`. Effects are `deny` and `allow_only`.

After IAC allows the operation, one SQL transaction creates a draft, inserts all immutable rules, and activates the constraint. Existing database triggers write append-only creation, rule-addition, and activation events. Any failure rolls the transaction back.

## Revoke

`payload` must contain `constraint_id` and a non-empty `reason`. Only an active participant/sissy constraint can be revoked. The server repeats IAC authorization, performs an atomic active-to-revoked transition, and relies on the existing database trigger to append the revocation event. Concurrent or already-closed revocations fail without rewriting history.

## Audit and boundaries

IAC decisions are written by the existing IAC append-only audit writer. Constraint creation, rule additions, activation, and revocation are separately written by the database's append-only `access_control_constraint_events` triggers. Historical constraints, rules, graph versions, policy versions, and prior decisions are untouched.

The current `revoke_restriction` tool action maps to the existing `regime_control.restriction.apply` IAC permission. This is deliberate compatibility with the published Policy Graph, not a claim that a separate revoke permission exists.
