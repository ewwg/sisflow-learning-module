# SisFlow IAC Core v1

## Purpose

`internal/iac` is the Identity & Access Control enforcement layer for the Governance workflow lifecycle and inter-role interaction writes. The server constructs it from PostgreSQL at startup and injects it into Governance Runtime, Dispatch, the Governance HTTP handler and the interaction worker. Existing Governance Policy Engine checks remain in place as the first authorization gate; IAC adds a second fail-closed check and an append-only access-decision audit. Conversation-end Policy Engine and Learning Runtime authorization are not migrated by this integration.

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

An object reference is not proof of object existence. `ObjectResolver` must resolve the actual object from its authoritative domain store. For create operations, the resolved object may be an existing process while `AccessContext.Resource` carries the distinct policy resource being created (for example `directive.*` or `assignment.*`). The PostgreSQL domain resolver resolves Governance process, workflow definition, assignment and directive objects, conversations and messages, memories, interventions, inter-role interactions, notifications and Policy Engine documents/decisions. The server adapter currently uses it for persisted Governance objects and a database-verified `governance_interaction:runtime` service object when authorizing creation of a new inter-role interaction. The snapshot resolver remains available for identity objects. Other domain services can register additional object types and operations with `CatalogRegistry` and provide an authoritative `DomainObjectResolver`. Registration alone never grants access.

The current IAC operation catalogue is projected from the existing `governance.CommandRegistry`; IAC does not maintain a second hard-coded list of Governance operations. The source is abstracted behind `OperationSource`, so the evaluator and catalog projection do not depend on the storage mechanism. `JSONOperationSource` and `governance/examples/v1/iac-operations-registry-v1.example.json` define and test the future declarative JSON format, but that example is not loaded by the current runtime. When the operation catalogue is migrated out of Go code, the active source can be switched to JSON or a PostgreSQL-backed implementation without changing authorization logic. Until that migration is explicitly performed, `GovernanceCommandRegistrySource` remains authoritative.

IAC-specific role assignment and revocation must not be smuggled into the Governance command catalogue as if they were existing Governance commands. Such operations require their own explicit registration and policy grants before the corresponding management methods can be enabled.

## Identity and trusted context

The acting subject ID is obtained only through `IdentitySource.ResolveSubjectID`. In the Governance adapter, the ID is copied into the private trusted IAC context from the actor already resolved by Governance Runtime from its server-bound AI role; it is never read from tool arguments or request JSON. Recipient identity is resolved against the same pinned Organization Graph snapshot; target kind and roles are derived server-side, never accepted from the request.

Active role assignments are filtered by their scope against the actual object resource. A subject without an applicable active assignment is denied.

## Versioning

`PostgresSnapshotStore` loads the latest published Organization and Policy Graph versions for new unpinned checks. It also supports explicit pinned graph IDs and versions through `AccessContext`. Both graph IDs and versions must be supplied together. Missing or unpublished pinned versions do not silently fall back to current versions.

Role assignment and revocation create a new immutable Organization Graph version through `PostgresRoleAssignmentStore`; existing process-pinned graph versions are not edited.

## AI-role permissions

The existing `ai_roles.permissions` field is retained as an additional allowlist for AI subjects. It can restrict an explicit Policy Graph grant but cannot create a grant. For human subjects such as `sissy`, this AI-only allowlist is not consulted.

## Audit

Every IAC authorization attempt is written through `AuditWriter`. `PostgresAuditWriter` persists decisions to `public.iac_access_decisions`; the migration creates an append-only table and indexes by subject, object and operation. Server startup verifies both the table and append-only trigger and fails if the migration has not been applied.

## Verification and current limits

The IAC package tests cover catalog projection from the repository's Organization v4 and Policy v11 examples, policy rule import, explicit deny precedence, trusted subject resolution, target resolution, role scope, unknown objects, pinned versions, default deny, role-management denial without explicit policy, and domain catalog registration without implicit grants.

The IAC package, including its Governance adapter tests, was compiled and race-tested against the actual Governance production sources with only the notification outbox type stubbed in an isolated harness; `go vet` passed there. The Governance production package also compiled in that harness. The uploaded source archive does not contain `go.mod`, the available environment Go toolchain is older than the repository's declared Go 1.26, and a full server build, full repository tests, and live PostgreSQL migration/E2E run have not been performed.

The current server integration adds IAC checks to workflow start/advance, Owner analysis decisions, process policy reauthorization, directive and assignment lifecycle commands, and inter-role interaction creation/replies. The existing Governance Policy Engine remains an independent first gate. Read-only Governance operations, Conversation Policy Engine decisions and Learning Runtime domain operations are not yet routed through IAC; they remain explicit follow-up integration scope. Other domains must register their real object types and operations and provide authoritative object resolvers before they can be switched to IAC.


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
