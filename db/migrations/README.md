# Database migration bundle

Source migrations `20261129_*`, `20261205_*` and `20261206_*` were supplied in Library as `db.zip`.
The intervention feedback migration has a foreign key to `ai_interventions`, so filenames are normalized to enforce lexical dependency order:

1. `20261129_telemetry_integrity.sql`
2. `20261129_telemetry_integrity_diagnostics.sql`
3. `20261205_ai_context_memory.sql`
4. `20261205_ai_memory_russian_search.sql`
5. `20261206_01_ai_interventions.sql`
6. `20261206_02_ai_intervention_feedback.sql`
7. `20261206_03_ai_proactivity_state.sql`
8. `20261206_04_governance_graph_foundation.sql`
9. `20261206_05_governance_authority_process_pinning.sql`
10. `20261206_06_governance_assignments.sql`
11. `20261206_07_governance_dispatch_engine.sql`
12. `20261206_08_assignment_acknowledgement.sql`
13. `20261206_09_governance_assignment_learning_runtime.sql`
14. `20261206_10_governance_authority_versions_check.sql`
15. `20261206_11_governance_execution_cycles.sql`
16. `20261206_12_governance_assignment_schedule.sql`
17. `20261206_13_governance_user_initiated_execution.sql`

The SQL statements of the supplied migrations are preserved; CRLF line endings were normalized to LF. The three AI intervention-related filenames are prefixed to guarantee the FK dependency order. Check the target database's migration ledger before applying; do not blindly rerun non-idempotent migrations.

The Authority Process Pinning migration adds nullable Organization/Policy graph-version references to existing process rows. New processes started through the Authority Engine require all three graphs to be published and pin their exact versions. Existing legacy process rows remain unbound and cannot be advanced through the Authority Engine path.


`20261206_07_governance_dispatch_engine.sql` adds the durable dispatch outbox, lease/retry state and append-only dispatch audit. A trigger enqueues new assignments transactionally. Existing assignments are not backfilled. The worker only claims assignments whose assignee has an Executor registered by trusted server code. The Learning Runtime adapter is registered under `execution-layer` in the server.

`20261206_11_governance_execution_cycles.sql` extends the append-only dispatch event contract for explicit execution restarts. Returning an assignment or resolving a blocker/clarification allocates a fresh `execution_id` and resets dispatch attempts; older Runtime sessions are treated as superseded and cannot submit a result for the new cycle.

`20261206_13_governance_user_initiated_execution.sql` adds the explicit user-start gate. Newly created and not-yet-started assignments remain `awaiting_user`; the Dispatch worker claims only assignments with `started_at` set. A return or blocker/clarification resolution resets acknowledgement and start, requiring the participant to acknowledge and start the new execution cycle explicitly. Stop the old Dispatch worker before applying this migration. Legacy sessions already in `execution_started` are preserved and remain resumable.
18. `20261208_02_ai_trigger_rules.sql` — configurable Event → Trigger → Action → AI Role relation and the first repeated-exercise-failure rule.

19. `20261209_01_ai_conversation_history_fts.sql`

`20261209_01_ai_conversation_history_fts.sql` adds the Russian GIN full-text index used by shared conversation-history retrieval when embeddings are unavailable or lexical matches complement vector matches. It does not duplicate or modify conversation content. Apply after the existing AI conversation schema migrations.


20. `20261213_01_ai_dynamic_role_catalog.sql` — introduces the PostgreSQL data model for dynamic AI roles, provider/model catalogues, the single role → model → provider assignment chain, connector registry and role-to-connector assignments. It migrates the five built-in role prompts into `ai_roles`, registers the two currently implemented built-in connectors and replaces fixed role CHECK constraints with foreign keys to the role catalogue. API credentials are represented only by external `credential_ref` values; secret values are never stored in PostgreSQL.

This migration is the database/data-model stage only. It does not yet switch the Go Runtime, API or UI to read these tables. Existing Governance Policy Graph evaluation remains authoritative; the `ai_roles.permissions` array is stored for the subsequent Runtime/Governance integration and does not bypass Policy Graph checks. No provider/model records or role-model assignments are seeded because the actual deployed provider/model configuration must be imported from the active server configuration in the LLM integration stage, rather than guessed from a source snapshot.

21. `20261219_01_ai_user_dialogue_lifecycle.sql` — adds `lifecycle_status` with explicit `active`, `completed` and `interrupted` states, separate from the legacy storage/archive `status`. Legacy archived records keep an unknown lifecycle outcome. Lifecycle decisions and terminal events are retained as append-only system messages with metadata. No automatic timeout, response classification, sanction or penalty calculation is introduced. Apply after the AI conversation schema and Governance assignment-conversation migrations.

22. `20261219_02_conversation_policy_registry.sql` — adds server-maintained conversation policy context, versioned policy documents and auditable policy decisions; bootstraps the initial conversation-end policy.

23. `20261219_03_policy_registry_foundation.sql` — adds normalized decision types, rule sets, rules, rule relations and append-only publication history. The initial conversation-end JSON document is projected into the normalized registry; migration `20261219_04_policy_registry_runtime.sql` switches runtime evaluation to the normalized Rule Set.

24. `20261219_04_policy_registry_runtime.sql` — preserves source rule order in normalized rules and extends decision audit records with the exact Rule Set identity and decision type used by the normalized Policy Engine.

25. `20261219_05_policy_fact_registry.sql` — adds the typed, extensible Fact Registry used by trusted Context Providers. The four initial conversation-end facts are draft contracts only; no authoritative providers are seeded because their source services and required normative documents are not present in the repository.

## Knowledge Base v2

Apply the KB foundation in this order when the target database does not already contain it:

1. `20261119_01_kb_schema.sql` — existing atomic-note schema and note relations.
2. `20261119_02_kb_inbox.sql` — the existing single inbox/review queue.
3. `20261119_03_kb_seed_topics.sql` — idempotent domain/topic seed.
4. `20261222_01_kb_documents_and_access.sql` — complete note revision snapshots and relation audit, immutable Git-backed document versions, document relations/search projection, and sync-run diagnostics.

The first three files restore the original KB migration SQL from the preserved `kb-structure` bundle; they do not create a second KB. If the KB schema is already present, check the database's migration ledger and schema before applying. These source migrations use `IF NOT EXISTS`/upserts, but the new v2 migration must still be applied as a whole in a PostgreSQL transaction.

`internal/knowledge` is the centralized read interface. It enforces visibility/status/archive rules for note/document search and retrieval. The AI `DataAccess` delegates `knowledge_base` reads to this package; consumers should not query `kb_notes` or `kb_documents` directly. Git synchronization/write operations are a separate stage and are not implemented by this read-only package.


## 2026-12-26 — Governance Policy Registry v4

`20261226_01_governance_policy_registry_v4.sql` imports immutable Policy Graph v18 into Registry Rule Set v4, registers the server-resolved `resource.target.is_subject` fact, and adds permissions for assignment reads/scheduling, interaction reads, request closure, and the distinct trusted `local-user` superuser principal. Existing Policy Graph v17 → Rule Set v3 pins and all process pins remain unchanged.

## 2026-12-26 — Governance Policy Registry v5

`20261226_02_governance_policy_registry_v5.sql` imports immutable Policy Graph v19 into Registry Rule Set v5. It retains the v4 rules and adds only same-operation, conflicting-effect priority overrides. v4 and earlier rules, relations, process pins and audit records remain immutable; publication retires the v4 document status without rewriting its content. New processes must select Policy Graph v19 to receive the v5 pin.


## 2026-12-27 — Stage 7 individual access-control constraints

`20261227_03_access_control_constraints_foundation.sql` adds an additive register for individual user access constraints scoped to AI-role and conversation operations. It records draft/active/revoked/superseded lifecycle events and draft rule changes through append-only database-generated audit events. Rules become immutable at activation. Activating a replacement atomically supersedes its predecessor in the same transaction; row locking and a partial unique index prevent concurrent replacement races. Active constraints can otherwise only be explicitly revoked. The migration does not evaluate access, seed or publish Policy Registry rules, connect a Fact Provider, or replace existing chat enforcement. Those steps require the separately tested Stage 7 authorization integration. Exercise/course/module access is out of scope. Check the migration ledger and apply only to an isolated test database before any production rollout.


## 2026-12-27 — Stage 7 user-operation authorization policy

`20261227_04_user_operation_access_policy.sql` registers the dedicated `user.operation.access` decision type, the three approved server-owned `access_control.*` facts, and the published `sisflow-user-operation-access.default@v1` Rule Set. It is isolated from Governance Policy v21 and `resident-conversation-end`. Apply only after migration 03 and only to an isolated test database. Runtime integration pins Rule Set v1 explicitly; a future version requires an intentional code/configuration promotion.

`20261228_02_retire_conversation_operation_permissions.sql` retires the parallel conversation-operation allow/deny registry. Current `not_allowed` entries are imported as active `local-user` access constraints for the corresponding operation across AI-role and conversation resources; their original rows and audit history remain unchanged. Runtime chat operations and the resident-conversation-end decision use the same server-composed AuthorizationService, normalized AuthorizationEngine and append-only authorization audit; resident-conversation-end remains a specialized published Rule Set, not a separate evaluator. Apply only after `20261227_03_access_control_constraints_foundation.sql` and `20261227_04_user_operation_access_policy.sql`.


## 2026-12-31 — Stage 7.1 User Operation Subject Binding v2

`20261231_01_user_operation_access_sissy_v2.sql` adds the published `sisflow-user-operation-access@v2` document and `sisflow-user-operation-access.default@v2` Rule Set, binding user-operation authorization to the actual SisFlow user `user/sissy`. Runtime explicitly pins v2. The v1 document and its rule content remain unchanged; v1 is marked retired as part of the atomic promotion, and the publication history records that lifecycle event. The `local-user` value is retained only as a legacy data-scope compatibility key for existing rows; it is not used as principal, subject, or constraint owner in v2. The migration does not rewrite conversation, memory, constraint, or audit rows. Run `db/audits/20261231_01_user_operation_access_sissy_v2_readiness.sql` after applying the migration.

`20261231_02_user_operation_access_participant_sissy_v3.sql` corrects the v2 subject kind by requiring `participant/sissy` and publishing the new Rule Set v3. Runtime resolves `sissy` against the latest published `sisflow-organization` Organization Graph and requires an active human participant with an active `learner` role assignment. v1 and v2 remain stored and unchanged; v2 is retired atomically with v3 publication. No existing constraint, conversation, or audit rows are rewritten. Run `db/audits/20261231_02_user_operation_access_participant_sissy_v3_readiness.sql` after applying the migration.

### Stage 7.3 — learning resource authorization

`20261231_04_stage7_learning_resource_authorization.sql` expands the existing `access_control_constraint_rules.resource_type` CHECK to include `course`, `module`, `exercise`, and `material`. It changes no existing constraint or rule rows and does not publish a new Policy Registry version. The shared `sisflow-user-operation-access.default@3` Rule Set and AuthorizationService remain authoritative. Run `db/audits/20261231_04_stage7_learning_resource_authorization_readiness.sql` after applying the migration. The earlier Stage 7 foundation note that course/module/exercise access was out of scope described the original foundation migration only; Stage 7.3 now adds that coverage.

### Stage 7.4 — Governance restriction lifecycle

The Stage 7.4 implementation adds no schema migration. Governance `apply_restriction` and `revoke_restriction` use the existing IAC authorization contract and the existing `access_control_constraints` lifecycle triggers. The database remains responsible for append-only lifecycle/rule audit events; the service creates and activates in one transaction and revokes only active restrictions. Current runtime effect is intentionally limited to the active human learner participant `sissy`; other participants are rejected until they have an enforcement consumer.

### Stage 7.5 — assignment.create role-fact regression

No schema migration is required. The process-pinned Governance subject resolver already emits explicit false/true facts for every role in the selected Organization Graph. The Stage 7.5 PostgreSQL E2E assertion verifies the actual `assignment.create` AuthorizationService request snapshot and ensures the retired `owner-superuser` fact is not reintroduced.

## 2026-12-31 — Governance department-head authority

`20261231_06_governance_department_head_authority_v23.sql` publishes Registry Rule Set v9 from Governance Policy Graph v23 and Organization Graph v8. Run `governance-bootstrap` with config selecting organization v8 and policy v23 before applying this migration. Historical pins and records remain immutable.

