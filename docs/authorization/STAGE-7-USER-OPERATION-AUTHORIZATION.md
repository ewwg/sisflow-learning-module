# Stage 7 — Individual user-operation authorization

## Scope

Stage 7 covers individual access constraints for the trusted SisFlow user and user-facing operations involving AI roles and conversations. Exercise, course, module, and learning-operation authorization is explicitly outside this stage and belongs to the later learning-resource stage.

Migration 03 is additive: it creates the domain register and lifecycle audit without switching existing enforcement paths or changing historical decisions and Governance pins. Migration 04 adds a separate published Stage 7 policy and Rule Set; it does not modify existing published policy documents or Governance pins.

## Terminology boundary

This register stores individual access constraints in ccess_control_constraints, with child rules in ccess_control_constraint_rules and append-only events in ccess_control_constraint_events. It is neither governance_directives (management directives) nor governance_assignments (executable assignments). Directives and assignments retain their existing entities, relationships, workflows, and audit history. This Stage 7 model neither creates nor modifies either of them.
## Authority boundaries

- **Access-control constraint register** stores individual constraints and their scope, validity, issuer, reason, lifecycle, and draft rules. It does not evaluate access.
- **Policy Registry** remains the only normative source. It owns versioned Rule Sets and approved fact definitions.
- **AuthorizationEngine / AuthorizationService** remain the only decision path. The constraint register is read by a server-owned Fact Provider and supplied as trusted facts.
- **`policy_authorization_decisions`** remains an append-only decision audit, not a grant/restriction store.
- The legacy `conversation_operation_permissions` registry is not deleted or silently bypassed in this foundation step. Migration of each existing check requires parity tests and a separate integration change.

## Constraint semantics

A constraint record is created as `draft`. Rules may be added or removed only while it is a draft. Activation requires at least one rule. Once active, the constraint's subject, issuer, reason, validity, and rules are immutable. An active constraint may only be explicitly revoked or superseded. Constraints and events cannot be physically deleted.

When a replacement constraint is activated, its predecessor is changed to `superseded` automatically in the same database transaction. The application must not perform a separate follow-up update. A predecessor can have only one active replacement. Concurrent replacement attempts are serialized by a row lock and protected by a partial unique index; losing attempts fail without changing either constraint.

`valid_from` and `valid_until` determine whether an active constraint is effective at evaluation time. Expiry is derived at read/evaluation time; no historical row or decision is rewritten.

Rule effects:

- `deny`: explicitly denies the matching operation/resource target.
- `allow_only`: contributes a target to the allow-list for that subject + operation + resource type. If one or more effective `allow_only` rules exist for that tuple, targets outside the union of those exact targets are denied. A wildcard `all` selector makes the allow-list unrestricted for that tuple.

For conflicting effective constraints, explicit deny takes precedence. Selectors within one constraint are unioned; multiple active allow-only constraints applicable to the same subject + operation + resource type combine by intersection. A constraint with no matching rule does not create an allow.

## Database audit guarantees

`access_control_constraint_events` is append-only. Database triggers create events for constraint creation, activation, revocation, supersession, and draft-rule additions/removals. The optional transaction-local setting `sisflow.actor_id` supplies the acting principal; if absent, the issuer is recorded as the fallback actor. Application code must set this setting inside the same transaction when it begins writing constraints.

The schema deliberately does not include exceptions, bulk imports, delegated issuers, or resource types beyond `ai_role` and `conversation`. Those semantics require explicit requirements before adding schema.

## Server-owned authorization facts

The server-owned provider derives facts for the resolved subject, operation, and resource, and does not accept them from request JSON or an LLM:
 
 - `access_control.explicit_deny` — whether an effective deny matches;
 - `access_control.allowlist_applies` — whether at least one effective allow-only constraint applies to the subject/operation/resource type;
 - `access_control.in_allowlist` — whether the target is admitted by all applicable allow-only constraints.
Migration 04 registers these facts in the Fact Registry with the provider as owner and normative status `approved`. The runtime provider is enabled only with those definitions present. Missing definitions, missing provider data, or conflicting data must remain `indeterminate` and fail closed. Do not map missing facts to `false`.

The dedicated versioned Rule Set `sisflow-user-operation-access.default@v1` maps those facts to the outcomes `allowed`, `not_allowed`, and `indeterminate`. Migration 04 publishes this exact Rule Set version. Runtime resolves version 1 explicitly; it does not silently select a newer published version. Do not mutate a published Rule Set in place.

## Integration constraint

1. The preflight endpoint checks the selected AI role before a new conversation is opened. Its result is informative; it is never trusted as the enforcement decision.
2. The chat POST handler repeats the authoritative checks before creating a conversation row and before appending a message. A denied or indeterminate result does not create a new conversation.
3. Conversation list, read, and permission-preview endpoints check both the conversation and its AI role before returning data.
4. The legacy `conversation_operation_permissions` check remains active alongside the new Policy Engine decision. It is not bypassed or deleted in this stage.
5. Runtime pins `sisflow-user-operation-access.default@v1` exactly. A later policy version requires an explicit reviewed promotion.
6. Endpoint, PostgreSQL, parity, and full Go tests are required before migrating any additional legacy enforcement path.

## Historical integrity

Do not rewrite historical policies, Rule Sets, authorization decisions, Governance graphs, processes, dispatch records, audit events, or conversation history. Do not downgrade the active Governance pins. This stage is additive and must not modify the existing `conversation_operation_permissions` records or the old ConversationEnd implementation. It also does not create or alter `governance_directives` or `governance_assignments`.
