# SisFlow Governance — Contract v1 and Graph Foundation

**Base:** `sisflow-learning-module-v206-2.zip`
**Database source:** `db.zip` added to Library on 2026-12-06
**Status:** implementation foundation; no organization/workflow/policy graph is pre-published.

## 1. Boundary with CourseGraph

`learning/coursegraph` is unchanged. It remains the specialized graph for course navigation. Governance has its own package, contracts, registry, validator and runtime under `internal/governance`.

Shared engineering principles are versioned declarative definitions, explicit nodes/edges, validation before use, deterministic transition resolution and no implicit fallback. Course-specific types and runtime behavior are not imported or reused as governance semantics.

## 2. Contract envelope

Every stored graph is wrapped in:

```json
{
  "contract_version": 1,
  "graph_type": "workflow",
  "graph_id": "management-assignment-lifecycle",
  "version": 1,
  "definition": {}
}
```

`graph_type` is one of `organization`, `workflow`, `policy`. `graph_id` is stable identity; `version` is immutable revision. A new definition is a new version, not an update to an existing one.

## 3. Organization Graph

File: `governance/contracts/v1/organization.schema.json`.

- `participants`: human, agent, service;
- `roles`: named roles with descriptive `authority_level` (0..100);
- `role_assignments`: explicit participant-to-role links with optional scope and status;
- `relationships`: `reports_to`, `coordinates_with`, `delegates_to`, `owns_domain`, `assigned_to`.
- `roles[].authority`: optional explicit exceptional authority; v1 currently permits only `superuser`. It is independent of the descriptive `authority_level`.

The contract captures topology and role assignment references. It does not infer a permission matrix from hierarchy. In particular, `reports_to`, `delegates_to` and `owns_domain` do not automatically grant access or command rights. Role-specific data visibility and permissions remain a separate explicit design decision.

## 4. Workflow Graph

File: `governance/contracts/v1/workflow.schema.json`.

- exactly one `start` node, one or more `stage` nodes and at least one `terminal` node;
- explicit transitions with a registered command;
- conditions: `always`, `context_equals`, `context_exists`;
- every node must be reachable from entry and every non-terminal must have a path to terminal;
- cycles are permitted when they still preserve a path to terminal.

Runtime `WorkflowRuntime.Resolve` only resolves a transition. It does not execute its command. Missing and ambiguous transitions are errors; there is no fallback.

## 5. Policy Graph

File: `governance/contracts/v1/policy.schema.json`.

Rules target `subject_role`, registered `command`, resource exact ID or namespace wildcard, effect `allow`/`deny`, priority and optional attribute predicates.

Evaluation is deterministic: highest priority wins; deny wins a tie; no matching rule means deny. `superuser` is accepted only as a trusted server-side principal attribute. It must never be accepted from request JSON. Owner's Superuser authority remains the established top authority, but the caller must resolve it from trusted role/session state.

## 6. Command registry

The initial registry contains contract-level command identifiers for assignments, directives, interventions and process control. Business commands are marked `contract_only`: they may be referenced and validated, but no executor is wired. Internal process-state controls (`workflow.start`, `workflow.advance`, `process.complete`) are marked `runtime_control` and only update the version-pinned workflow state after policy authorization. This prevents a graph definition from becoming an arbitrary code execution mechanism.

Adding a command requires explicit registration. A future executor must be separately registered and must call Authority/Policy evaluation before any side effect.

### Authority Engine v1

`internal/governance/authority.go` resolves a participant's active role assignments from an Organization Graph and then evaluates the explicit Policy Graph. Multiple active roles are supported. A role assignment with a non-empty scope is included only when the target resource matches that scope; an empty scope is unscoped and still requires a matching Policy rule. The resolver rejects unknown/inactive participants and participants without an active applicable role. Relationships are descriptive topology only and are not traversed to infer permissions.

`PolicyEngine` now fails closed for a `Principal` that was not marked as server-resolved by `AuthorityEngine`. A caller cannot obtain Superuser merely by sending `authority: superuser` or setting a role field in JSON; the trust marker is unexported and only the server-side resolver sets it. The Owner Superuser role is represented declaratively by `roles[].authority = "superuser"` and must be a system role assigned to a human participant. This stage does not yet expose an HTTP endpoint that accepts identity or mutates graphs; the application must first connect its trusted identity source to the resolver.

Curator, Trainer and Psychologist remain AI operating roles/modes, not automatically governance authority tiers. The Organization Graph does not grant them permissions or data visibility by name.

## 7. Persistence

Migration `db/migrations/20261206_04_governance_graph_foundation.sql` adds:

- `governance_graph_definitions`: immutable graph definitions by type/id/version, checksum and draft/published/retired lifecycle;
- `governance_graph_events`: graph publication audit;
- `governance_process_instances`: pinned graph version and current workflow state;
- `governance_process_events`: append-only process history.

A running process pins its Workflow Graph version. Publishing a later workflow version does not rewrite existing process instances; an already-running process can continue against its pinned version even if that definition is later retired. Definitions cannot be edited in place. Graph and process events cannot be updated or deleted. Process graph identity/version cannot be changed in place; completed/cancelled processes cannot be reopened. Organization Graph and Policy Graph version references are not yet snapshotted onto process instances; that belongs in the Authority Engine integration stage.

`GraphStore` implements draft save, publish, retrieval, process start and transition resolution with database transactions. Process start/advance requires a trusted server-resolved `Principal` and a Policy Graph decision; the runtime-control commands are the only commands allowed to mutate workflow state. Business commands such as `assignment.create` and `assignment.submit_result` remain contract-only and are rejected by the process mutator until their services/executors exist. The HTTP surface in this stage deliberately exposes only contract discovery, validation and dry-run workflow resolution. It does not expose graph publication or process mutation until authenticated authority enforcement is integrated.

## 8. HTTP endpoints

- `GET /api/v1/governance/contracts` — supported graph types and registered commands;
- `POST /api/v1/governance/graphs/validate` — validate an envelope;
- `POST /api/v1/governance/workflows/resolve` — dry-run a workflow transition; response always states `execution_performed: false`.

Requests reject unknown JSON fields and are limited to 256 KiB.

## 9. Database migrations from db.zip

The supplied `db.zip` migrations are included under `db/migrations/`. The feedback migration references `ai_interventions`, so filenames are normalized to preserve dependency order:

1. `20261129_telemetry_integrity.sql`
2. `20261129_telemetry_integrity_diagnostics.sql`
3. `20261205_ai_context_memory.sql`
4. `20261205_ai_memory_russian_search.sql`
5. `20261206_01_ai_interventions.sql`
6. `20261206_02_ai_intervention_feedback.sql`
7. `20261206_03_ai_proactivity_state.sql`
8. `20261206_04_governance_graph_foundation.sql`

SQL contents from `db.zip` are preserved; only the two AI intervention filenames are prefixed to guarantee lexical application order. Apply these migrations only after backing up the target database and checking which have already been applied. They use `IF NOT EXISTS` where appropriate, but are not a substitute for a migration ledger.

## 10. Explicitly not implemented in this stage

- no published Organization, Workflow or Policy graph is seeded;
- no role-specific access matrix is invented;
- no Assignment Service or executor is implemented;
- no notification or Learning Runtime behavior is changed;
- no autonomous AI command execution is enabled;
- no changes to `learning/coursegraph` or existing course JSON;
- no multi-user/tenant architecture is introduced; current deployment identity remains `local-user` where needed.

## 11. Next implementation stage

After this foundation is applied and migration state is confirmed:
1. define and approve the concrete Organization Graph participant IDs and relationships;
2. decide role-specific visibility/authority rules from the data inventory;
3. connect the server's trusted identity source and version-pinned Organization/Policy graphs to application requests;
4. implement Assignment aggregate and its lifecycle;
5. connect Workflow transitions to registered executors through the Authority Engine;
6. integrate AI Orchestrator as a proposer/initiator, not as an unrestricted executor.
