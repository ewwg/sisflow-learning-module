# SisFlow Policy Registry — first implementation

## Scope

The first application is `resident-conversation-end`, limited to Chat Interaction Policy §§6.1–6.5. It does not evaluate conduct, penalties, sanctions, or unrelated access scenarios.

## Registry and lifecycle

`policy_registry_documents` stores policy documents by `(policy_id, version)`. Drafts may be edited; published and retired versions are immutable. `Engine.SaveDraft` creates or updates a draft. `Engine.Publish` retires the previous published version and publishes the selected draft in one transaction. One published version per policy is enforced by a partial unique index.

## Rule document

A rule has a unique `id`, `priority`, `effect` (`allowed` or `not_allowed`), an AND-list of conditions, and a human-readable rationale. Conditions support `equals`, `not_equals`, and `exists`. Higher priority wins. If no rule matches, the result is `indeterminate`; missing facts are listed. There is no implicit allow.

## Context Provider contract

`resident_policy_context` is keyed by resident (`user_id`) and active representative role. Trusted domain services update it through `Engine.UpsertResidentContext`; this is deliberately not exposed as an AI tool and must never be populated from chat text.

For this scenario the published v1 policy expects four explicit server facts:

- `resident.exit_allowed` — current resident mode permits exit;
- `representative.can_end_contact` — the active representative has authority to end this contact;
- `access.exit_allowed` — the applicable access/interactions rule permits exit;
- `procedures.blocking_contact` — whether an unfinished procedure blocks ending the contact.

A false fact matching a deny rule returns `not_allowed`. All four facts must be present and positive/negative as specified by the allow rule to return `allowed`. Missing facts return `indeterminate`.

The repository currently has no authoritative producers for resident mode, contact-specific representative authority, access-order result, or blocking-procedure state. Until those domain services populate `resident_policy_context`, the safe result is `indeterminate`; the system must not invent a value.

## Decision and audit

`check_user_dialogue_end` loads the active published policy and fresh server context, evaluates it, and writes `policy_decisions` with the exact policy version, context snapshot, matched rules, missing facts, rationale, resident, representative role, conversation, and source message. `end_user_dialogue(outcome=completed)` repeats the check immediately before recording completion, so changed context or policy version is observed. `not_allowed` and `indeterminate` do not close the conversation.

## Remaining integration

The trusted domain services that know the resident's current mode, representative authority, access order, and blocking procedures must call `UpsertResidentContext` whenever those facts change. The context is intentionally keyed by current representative role, so changing role loads a different authority row.

## Verification matrix

1. All four facts satisfy the allow rule → `allowed`.
2. Any explicit blocking fact matches a deny rule → `not_allowed`.
3. One or more required facts absent → `indeterminate` with missing paths.
4. Update resident facts between check and end command → the end command re-reads current facts; stale approval is not accepted.
5. Publish a newer policy version between check and end command → the end command evaluates the new active version; each decision retains its own version in the audit.
6. Every decision writes its exact server context snapshot and matched rule IDs to `policy_decisions`.

The repository currently has no authoritative producers for the four facts. Therefore the live path remains fail-closed (`indeterminate`) until those existing domain services are wired to `UpsertResidentContext`. The policy engine, registry, version lifecycle, context store, decision audit, and conversation-end enforcement are implemented here; the domain-data adapters are the remaining integration dependency.

## Trusted Context Builder

`ContextBuilder` is the server-side composition point for authoritative providers.
Each provider:

- has a stable technical name;
- declares the exact policy fact keys it owns;
- resolves facts using the server-supplied conversation, resident and active representative identity;
- returns current boolean values and a source reference for audit provenance.

Providers cannot claim undeclared facts. Two providers cannot own the same fact.
Non-boolean values, unknown facts and provider errors abort the refresh; they are
never converted to an allow/deny value. Missing provider output remains missing
in the policy context and therefore produces `indeterminate` unless an explicit
published rule matches another confirmed fact.

When at least one provider is registered, the builder replaces the complete
fact snapshot atomically through `UpsertResidentContext`. Facts omitted by the
current provider set are removed rather than carried forward as stale values.
The source reference stores per-fact provider provenance. A provider failure
aborts the policy check; the decision engine does not fall back to an older
snapshot after a failed refresh.

No domain providers are registered by default in this change because the
repository has no authoritative resident-mode, contact-authority, access-order
or blocking-procedure services. The builder is initialized by the Governance
runtime and is available for trusted server-side registration only. It is not
an AI tool and must never be populated from resident-authored messages.

Provider ownership contract:

| Fact key | Intended authoritative provider |
|---|---|
| `resident.exit_allowed` | Resident mode / regime service |
| `representative.can_end_contact` | Organization representative authority service |
| `access.exit_allowed` | Published resident-to-representative access-order service |
| `procedures.blocking_contact` | Resident procedure lifecycle service |

These are integration boundaries, not claims that those services already
exist. Until they are implemented and registered, absent facts remain absent.
## Generic Registry foundation

The initial conversation-end implementation remains supported.
The generic Registry foundation adds normalized entities alongside
the original JSON policy document storage.

### Logical entities

| Entity | Table | Purpose |
|---|---|---|
| Documents | `policy_registry_documents` | Normative source and immutable versions |
| Decision Types | `policy_registry_decision_types` | Decision contract and allowed outcomes |
| Rule Sets | `policy_registry_rule_sets` | Versioned executable rule collections |
| Rules | `policy_registry_rules` | Individual rules with conditions and priority |
| Rule Relations | `policy_registry_rule_relations` | Explicit dependencies and relations between rules |
| Publication History | `policy_registry_publication_history` | Append-only publication lifecycle events |

### Compatibility

Migration `20261219_03_policy_registry_foundation.sql` creates the
normalized Registry structures and projects the existing
`resident-conversation-end` policy into them.

`Engine.CheckConversationEnd` now loads the active published default Rule Set
and its rules from the normalized Registry. The JSON document remains the
versioned authoring/publication record and is projected into normalized tables
within the publication transaction; it is no longer the runtime evaluation
source. Each decision records the policy version, Rule Set ID/version and
decision type used for evaluation.

### Publication history

Publication history is append-only. Existing document states are
backfilled as historical events. New publication operations must
write their corresponding history events in the same transaction
as the document state transition.

### Rule relations

The Registry supports explicit relations:

- `overrides`
- `requires`
- `excludes`
- `refines`

These relations are stored as metadata. Their runtime semantics
are not yet defined by the first conversation-end policy. The evaluator
therefore fails closed and refuses to evaluate a Rule Set containing any
relation; no relation is silently ignored or assigned invented semantics.

+### Rule evaluation order

Rules are evaluated by descending priority and then by their original order
inside the policy document. Migration `20261219_04_policy_registry_runtime.sql`
stores that order explicitly so equal-priority rules preserve the behavior of
the previous stable JSON evaluator.
