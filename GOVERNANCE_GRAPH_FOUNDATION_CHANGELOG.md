# SisFlow Governance Graph Foundation — Contract v1

## Base and inputs
- Source code base: `sisflow-learning-module-v206-2.zip` from Library.
- Database migrations: `db.zip` from Library.
- Existing `learning/coursegraph`, course definitions and Learning Runtime routing were not modified.

## Added
- `internal/governance`: versioned graph envelope and typed Organization, Workflow and Policy contracts.
- Graph registry and strict validators for identity, references, reachability, terminal paths, registered commands and policy rule shape.
- Closed command catalogue. Business commands are `contract_only`; only internal workflow state controls (`workflow.start`, `workflow.advance`, `process.complete`) are `runtime_control`. No business-command executor is exposed or invoked.
- Workflow resolver with explicit no-match/ambiguity errors and no sequential fallback.
- Policy evaluator: highest-priority match, deny wins ties, default deny; trusted `superuser` bypass is accepted only from a server-resolved principal.
- PostgreSQL `GraphStore`: immutable draft definitions, publish lifecycle, version-pinned workflow process instances and append-only graph/process event history; terminal process states and graph identity/version are protected by database triggers. Process start/advance require trusted principal data and a Policy Graph allow decision; business commands remain non-executable.
- HTTP endpoints for contract discovery, graph validation and dry-run workflow transition resolution.
- JSON Schemas and illustrative examples for all three graph types.
- Migration bundle from `db.zip`, with AI intervention migration filenames normalized to preserve foreign-key order, plus Governance Graph Foundation migration.

## Deliberate limits
- No Organization/Workflow/Policy graph is pre-published.
- No role-specific access matrix is invented.
- No assignment executor, AI tool execution, notification changes or Learning Runtime changes.
- Graph persistence methods exist in the internal store, but graph publication and process mutation are not exposed over HTTP before server-side authority enforcement is integrated.
- The current single-user deployment convention is preserved; no multi-user/tenant design is introduced.

## Verification
- `gofmt`: completed.
- Governance contract/runtime and HTTP handler tests: pass in an isolated Go 1.23 test module.
- SQLMock tests for GraphStore draft-save/publish transactions are included, but were not executed in this environment (the full project toolchain is unavailable and sqlmock is not locally cached).
- JSON Schema files: valid JSON and pass JSON Schema Draft 2020-12 meta-schema checks.
- Example graph documents: validated by the Go contract validator.
- Full project Go tests: not run; project `go.mod` requires Go 1.26.0, local toolchain is Go 1.23.2.
- PostgreSQL migration execution/integration: not run; no live database connection was available.


## Authority Engine v1 (follow-up stage)

- Added `AuthorityEngine` to resolve active participant role assignments from an Organization Graph, including optional resource scopes and multiple roles.
- Added explicit `roles[].authority = "superuser"`; Superuser is declarative, independent of `authority_level`, and constrained to a system role assigned to a human participant.
- Policy evaluation now fails closed unless the `Principal` carries the server-side, unexported trust marker set by the Organization Graph resolver. Client-supplied role/authority JSON cannot create a trusted principal.
- Organizational relationships remain descriptive; no implicit permission inheritance from reporting/delegation/ownership edges.
- No default graph is seeded or published. No role-specific data visibility matrix is invented. Curator/Trainer/Psychologist remain AI operating roles, not assumed governance permission tiers.
- No HTTP identity bridge, graph publication endpoint, Assignment executor, or autonomous command execution is enabled in this stage.

## Authority Process Binding v1

- Added `StartProcessWithAuthority` and `AdvanceProcessWithAuthority`.
- Process creation requires published Workflow, Organization and Policy graph versions and records all three exact versions.
- Process advancement re-resolves the server actor against the process-pinned Organization Graph and re-evaluates the command against the process-pinned Policy Graph.
- Added HTTP process start/advance endpoints. Actor identity is fixed by server configuration (`local-user`) and client actor/role/authority fields are rejected by strict decoding.
- Added migration `20261206_05_governance_authority_process_pinning.sql`; legacy processes remain unbound and cannot use the Authority Engine advance path.
- No graph admin/publish API, Assignment executor, Learning Runtime changes, or CourseGraph changes.


## Assignment Lifecycle v1

- Added durable Directive and Assignment records, with append-only Assignment events.
- Added explicit Assignment lifecycle transitions: accept, block, clarification request, manager resolution, result submission, review approval, and return for rework. Executors cannot decline, cancel, reassign, or arbitrarily edit an assignment.
- Every mutation resolves the actor against the Organization Graph and Policy Graph versions pinned to the parent Governance Process. Assignment creation verifies the assignee is an active Organization participant.
- Added HTTP endpoints for Directive creation, Assignment creation, and lifecycle actions. Request bodies reject unknown fields and cannot supply actor identity.
- Added migration `20261206_06_governance_assignments.sql`.
- No executor dispatch, notifications, AI tool execution, role data-access matrix, CourseGraph, Learning Runtime, or course JSON changes. The HTTP identity remains server-configured `local-user`; agent execution identity integration is deferred.
- Full Go 1.26 and PostgreSQL integration tests were not run in this environment.

## Executor & Dispatch Engine v1

- Added a server-side `ExecutorRegistry` mapping Organization participant IDs to explicitly registered adapters; clients cannot register or impersonate executors.
- Added `DispatchEngine` with a durable outbox, lease-based `SKIP LOCKED` claims, stable execution IDs, idempotent retry contract, bounded outcomes, exponential backoff and crash recovery.
- New assignments are enqueued transactionally by a PostgreSQL trigger. Existing assignments are intentionally not backfilled.
- Executor outcomes flow through Assignment Lifecycle: results require separate review; blocked and clarification outcomes enter the existing manager-resolution path.
- Added read-only dispatch status endpoint `GET /api/v1/governance/assignments/{id}/dispatch`.
- Server starts the worker with an empty registry. Until a trusted adapter is explicitly registered, queued assignments remain pending; no claim of automatic AI or Learning Runtime execution is made.
- The existing `/api/v1/assignments/execute` endpoint is not auto-wired because Governance Assignment fields do not yet define a safe mapping to its course/task/session contract.
- Added migration `20261206_07_governance_dispatch_engine.sql`.
- No CourseGraph, Learning Runtime, Practice, Reflection, or course JSON changes.


## Assignment Lifecycle correction — acknowledgement semantics

- Removed `assignment.accept` from the command registry and the new lifecycle transition path.
- Added `POST /api/v1/governance/assignments/{id}/acknowledge`; it records acknowledgement time, actor, and an append-only event without changing assignment status.
- Dispatch now waits for acknowledgement and executes an assignment in `assigned` status; result submission is valid from `assigned`.
- Block resolution and result return resume the assignment in `assigned`, not `accepted`.
- Added migration `20261206_08_assignment_acknowledgement.sql`; legacy `accepted` data remains readable.
- This patch does not add a Sissy executor registration or notification delivery adapter. The current server still starts DispatchEngine with an empty registry, so automatic execution remains dormant until a trusted executor is registered.

- Organization example advanced to v2: `sissy` is the actual agent assignee with the Executor role and reports to Intervention Manager; the Learning Runtime adapter is a server-side implementation, not a separate governance participant.
