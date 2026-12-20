# SisFlow IAC Core v1

## Purpose

`internal/iac` is a standalone Identity & Access Control layer. This package is not wired into Governance, AI Runtime, Conversations, Policy Engine or Learning Runtime by this change. Existing authorization paths remain active and unchanged; this patch establishes the independent IAC model first.

## Canonical sources

| IAC catalog | Source |
|---|---|
| Subjects | `OrganizationGraph.participants` |
| Roles | `OrganizationGraph.roles` |
| Role assignments and status/scope | `OrganizationGraph.role_assignments` |
| Operations | Current runtime source: `governance.CommandRegistry` through `GovernanceCommandRegistrySource` adapter |
| Privileges | Rules in the selected published `PolicyGraph` |
| Role-to-privilege mapping | `PolicyRule.subject_role` → rule ID, command, resource, effect, priority and target constraints |
| Governance object types | Resource namespaces in Policy Graph (`workflow.*`, `assignment.*`, `directive.*`) |
| IAC identity object types | `subject`, `role`, `role_assignment` |
| Existing domain object types | `conversation`, `conversation_message`, `memory`, `intervention`, `governance_interaction`, `notification`, `policy_document`, `policy_decision` from their existing PostgreSQL tables |
| AI-role additional allowlist | `public.ai_roles.permissions`; restrictive only, never a source of grants |

No role names or privilege grants are hardcoded in the IAC evaluator. The current Policy Graph rules are imported as privilege records. Explicit deny rules and priority are preserved. `authority_level` and the legacy `superuser` marker are not used to bypass IAC checks.

## Object and operation model

An access request is evaluated as:

`trusted subject + active scoped role assignment + registered operation + resolved object + matching privilege`

An object reference is not proof of object existence. `ObjectResolver` must resolve the actual object from its authoritative domain store. The included PostgreSQL resolver resolves Governance process, assignment and directive objects, conversations and messages, memories, interventions, inter-role interactions, notifications and Policy Engine documents/decisions; identity objects are resolved from the Organization Graph snapshot. Other domain services can register additional object types and operations with `CatalogRegistry` and provide an authoritative `DomainObjectResolver`. Registration alone never grants access.

The current IAC operation catalogue is projected from the existing `governance.CommandRegistry`; IAC does not maintain a second hard-coded list of Governance operations. The source is abstracted behind `OperationSource`, so the evaluator and catalog projection do not depend on the storage mechanism. `JSONOperationSource` and `governance/examples/v1/iac-operations-registry-v1.example.json` define and test the future declarative JSON format, but that example is not loaded by the current runtime. When the operation catalogue is migrated out of Go code, the active source can be switched to JSON or a PostgreSQL-backed implementation without changing authorization logic. Until that migration is explicitly performed, `GovernanceCommandRegistrySource` remains authoritative.

IAC-specific role assignment and revocation must not be smuggled into the Governance command catalogue as if they were existing Governance commands. Such operations require their own explicit registration and policy grants before the corresponding management methods can be enabled.

## Identity and trusted context

The acting subject ID is obtained only through `IdentitySource.ResolveSubjectID`, which must use server-authenticated context. It is not accepted as an `AccessRequest` field. Recipient identity is resolved against the same Organization Graph snapshot; target kind and roles are derived server-side, never accepted from the request.

Active role assignments are filtered by their scope against the actual object resource. A subject without an applicable active assignment is denied.

## Versioning

`PostgresSnapshotStore` loads the latest published Organization and Policy Graph versions for new unpinned checks. It also supports explicit pinned graph IDs and versions through `AccessContext`. Both graph IDs and versions must be supplied together. Missing or unpublished pinned versions do not silently fall back to current versions.

Role assignment and revocation create a new immutable Organization Graph version through `PostgresRoleAssignmentStore`; existing process-pinned graph versions are not edited.

## AI-role permissions

The existing `ai_roles.permissions` field is retained as an additional allowlist for AI subjects. It can restrict an explicit Policy Graph grant but cannot create a grant. For human subjects such as `sissy`, this AI-only allowlist is not consulted.

## Audit

Every authorization attempt is written through `AuditWriter`. `PostgresAuditWriter` persists decisions to `public.iac_access_decisions`; the migration creates an append-only table and indexes by subject, object and operation.

## Verification and current limits

The IAC package tests cover catalog projection from the repository's Organization v4 and Policy v11 examples, policy rule import, explicit deny precedence, trusted subject resolution, target resolution, role scope, unknown objects, pinned versions, default deny, role-management denial without explicit policy, and domain catalog registration without implicit grants.

The uploaded source archive does not contain `go.mod`, and the environment does not have the repository's external notification-provider dependencies. The package was compiled and race-tested against the actual Governance production sources with only the notification outbox type stubbed in an isolated harness; `go vet` passed there. Full repository tests and a live PostgreSQL migration/E2E run have not been performed.

The remaining integration work is intentionally separate: each non-Governance domain must register its real object types and operations and provide its object resolver. No existing subsystem is switched to IAC by this patch.


## Operation registry lifecycle

The current source is `governance.CommandRegistry`, exposed to IAC only through the `OperationSource` interface. This is a compatibility stage, not the target storage model. The JSON contract is illustrated in `governance/examples/v1/iac-operations-registry-v1.example.json` and loaded by `JSONOperationSource` for validation/testing. The example is deliberately not authoritative at runtime while the Governance registry remains the source of truth.

Migration to a declarative registry must be a separate controlled change:
1. export every registered `CommandDescriptor` with its stable ID, description and execution state;
2. validate that every command referenced by every published Policy Graph exists in the candidate registry;
3. compare candidate and current registries for missing, duplicate or changed operation IDs;
4. publish the JSON or PostgreSQL registry as a versioned artifact;
5. switch the configured `OperationSource`;
6. retain the old source as rollback until all consumers have been migrated.

No operation ID or privilege may be silently added during this migration. An operation's presence in the registry only declares that it exists; it does not grant permission or imply that an executable handler is installed.
