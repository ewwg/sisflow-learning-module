# Stage 6 — Governance deadline worker Registry enforcement

## Scope

The interdepartmental request deadline worker may only notify the Owner about an overdue request. It cannot decide the request, issue an assignment, impose a sanction, or act as a department head.

## Trusted principal and operation

- Principal ID: `governance-deadline-worker`.
- Principal kind: `governance_system` (server-created only).
- Operation: `governance.request.deadline_escalate`.
- Resource: `interaction.*`.
- Target: the active `owner` assignment resolved from the request's pinned Organization Graph.
- Rule: explicit allow only when the trusted system-role fact, interaction resource namespace, operation, and Owner target all match.

The system identity is not an Organization participant. Its only positive role fact is `subject.role.governance-deadline-worker=true`; all Organization roles and `owner-superuser` are explicitly false.

## Immutable versioning

- Policy Graph v19 and Registry Rule Set v5 remain unchanged.
- Policy Graph v20 adds one command rule (240 total rules).
- Registry Rule Set v6 is derived from v5 plus the single narrowly scoped rule.
- The new immutable pin is Policy Graph v20 -> `sisflow-governance-access.default@6`.
- Existing request interaction pins are never rewritten. Requests pinned to versions without this operation fail closed and remain pending for an explicitly authorized follow-up; they do not get silently re-pinned.

## Runtime ordering

1. Load the request and its exact Organization/Policy pins.
2. Load the Owner from that pinned Organization Graph.
3. Call `GovernanceRegistryAuthorizer` using the dedicated server-side principal and operation.
4. Require `allowed` and a durable AuthorizationService audit ID.
5. In one transaction, conditionally transition the still-overdue request, append lifecycle events, and enqueue outbox notifications.
6. A no-op conditional update means another worker already processed the request; it produces no duplicate lifecycle or outbox event.

Authorization occurs before acquiring the request row lock/transaction. This avoids holding a database row lock while AuthorizationService resolves facts and persists its audit. A concurrent worker may therefore create an additional authorization audit decision, but only one conditional status transition and one set of uniquely keyed lifecycle/outbox events can commit.

## Activation

1. Set the Governance Policy Graph selection in `config.json` to `sisflow-ai-governance-policy@20` (leave Organization and Workflow selections unchanged).
2. Run the explicit `governance-bootstrap` command so the new Policy Graph is published. Already-published Organization/Workflow versions are not rewritten.
3. Apply `db/migrations/20261227_01_governance_deadline_worker_authorization.sql`.
4. Run `go test ./internal/governance ./internal/ai -run 'GovernanceDeadlineWorker|DefaultCommandsIncludesDedicatedDeadlineEscalation' -count=1`.
5. With `SISFLOW_TEST_DATABASE_URL` set, run `go test ./internal/ai -run '^TestGovernanceDeadlineWorkerRegistryAuthorizationPostgresE2E$' -count=1 -v`.
6. Run the full `go test ./... -count=1`.

The PostgreSQL E2E appends only fresh authorization audit rows. It does not update or delete existing requests, processes, graph versions, pins, or audit evidence.
