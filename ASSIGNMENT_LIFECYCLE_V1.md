# SisFlow Governance — Assignment Lifecycle MVP

## Assignment path

`Directive issued → Assignment assigned → dispatch → Learning Runtime started → course_completed → result_submitted → manager review → completed`

Acknowledgement is a separate audit event. It records who saw the assignment and when; it does not change the assignment status and does not gate execution.

## Workflow Graph owns transitions

Assignment status transitions are resolved against the Workflow Graph version pinned to the parent Governance Process. The assignment status is the assignment's current workflow node. The service maps an incoming action to a registered command, checks authority through the pinned Policy Graph, then asks Workflow Runtime to resolve the next node. The destination is not hardcoded in the Assignment Service. The legacy SQL transition-matrix trigger is removed by migration `20261206_09_governance_assignment_learning_runtime.sql`.

The example Workflow Graph is version 2 and includes the assignment states `assigned`, `blocked`, `clarification_requested`, `result_submitted`, and `completed`. Existing processes remain pinned to their old graph versions; new processes must pin Organization v2, Workflow v2 and Policy v2 to use this path.

## Learning Runtime executor

The server registers a trusted Learning Runtime adapter under the Organization participant ID `sissy`. Sissy remains the assignee; the adapter is only the backend mechanism that opens the existing runtime. Assignments addressed to `sissy` must include:

```json
{
  "execution": {
    "assignment_item_id": "course-task-001",
    "course_id": "skirt-silhouette-mvp",
    "course_version": "1.0.0"
  }
}
```

The dispatcher uses its stable `execution_id` as the Learning Runtime activity `session_id` and the existing `/api/v1/assignments/execute` hand-off to open the specified published course release. The activity session continues to use the existing single-user `local-user` storage identity; Governance assignment ownership remains `sissy`.

Starting the course does **not** complete the assignment. The dispatch record becomes `execution_started`; the assignment remains `assigned`. When the linked Learning Runtime session emits `course_completed`, the server records the result as `result_submitted` under the trusted `sissy` participant and moves dispatch to `awaiting_review`. An authorized manager then approves or returns the result. A repeated runtime completion event is handled idempotently.

## Minimal exception path

- Executor reports a blockage: `assigned → blocked`.
- Manager resolves the blockage: `blocked → assigned`; dispatch is queued again.

Clarification endpoints remain available in the service, but they are not required for the first working learning path. Replacement, timeout closure, disciplinary measures, notification delivery, and UI work remain deferred.

## API

- `POST /api/v1/governance/directives`
- `POST /api/v1/governance/assignments` — accepts optional `execution` object; required when `assigned_to` is `sissy`
- `POST /api/v1/governance/assignments/{id}/acknowledge` — audit-only acknowledgement
- `POST /api/v1/governance/assignments/{id}/block`
- `POST /api/v1/governance/assignments/{id}/resolve_blocker`
- `POST /api/v1/governance/assignments/{id}/submit`
- `POST /api/v1/governance/assignments/{id}/approve`
- `POST /api/v1/governance/assignments/{id}/return`
- `GET /api/v1/governance/assignments/{id}/dispatch`

All actor identities are server-resolved; request JSON cannot supply an actor or role.

## Migrations

Apply in order:

1. `20261206_06_governance_assignments.sql`
2. `20261206_07_governance_dispatch_engine.sql`
3. `20261206_08_assignment_acknowledgement.sql`
4. `20261206_09_governance_assignment_learning_runtime.sql`

The earlier graph foundation and authority/process-pinning migrations must already be applied.

## Deliberate limits

- No live PostgreSQL integration was run in this environment.
- No UI or notification delivery is added in this increment.
- New processes must pin the updated Workflow v2 and Policy v2 examples; immutable old graph versions are not silently changed.
- Timeout/replacement/disciplines and additional exception paths are deferred.
