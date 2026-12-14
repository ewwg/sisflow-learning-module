# SisFlow Governance — Assignment Lifecycle MVP

## Assignment path

`Directive issued → Assignment assigned → dispatch → Learning Runtime started → assigned exercise completed → result_submitted → manager review → completed`

Acknowledgement is a separate audit event. It records who saw the assignment and when; it does not change the assignment status and does not gate execution.

## Workflow Graph owns transitions

The parent Governance Process must be advanced from `order` through `analysis` to `directive` before a Directive can be issued. Assignment creation advances the parent process `directive → assignment` in the same transaction. Dispatch advances it `assignment → execution` once; approval advances it to `finished`.

Assignment status transitions are resolved against the Workflow Graph version pinned to the parent Governance Process. The assignment status is the assignment's current workflow node. The service maps an incoming action to a registered command, checks authority through the pinned Policy Graph, then asks Workflow Runtime to resolve the next node. The destination is not hardcoded in the Assignment Service. The legacy SQL transition-matrix trigger is removed by migration `20261206_09_governance_assignment_learning_runtime.sql`.

The example Workflow Graph is version 2 and includes the assignment states `assigned`, `blocked`, `clarification_requested`, `result_submitted`, and `completed`. Existing processes remain pinned to their old graph versions; new processes must pin Organization v2, Workflow v2 and Policy v2 to use this path.

## Learning Runtime executor

The server registers a trusted Learning Runtime adapter under the Organization participant ID `sissy`. Sissy remains the assignee; the adapter is only the backend mechanism that opens the existing runtime. Assignments addressed to `sissy` must include:

```json
{
  "execution": {
    "assignment_item_id": "ex-a-line",
    "course_id": "skirt-silhouette-mvp",
    "course_version": "1.1.0"
  }
}
```

The dispatcher uses its stable `execution_id` as the Learning Runtime activity `session_id`. `execution.assignment_item_id` is the published course unit exercise ID (for example `ex-a-line`), not an arbitrary label. The adapter resolves it against exactly one unit in the loaded course and uses the existing `LaunchTask` path to jump the Learning Runtime to that exercise. The activity session continues to use the existing single-user `local-user` storage identity; Governance assignment ownership remains `sissy`.

Starting the assigned exercise does **not** complete the assignment. The dispatch record becomes `execution_started`; the assignment remains `assigned`. For an item-scoped assignment, the server records `result_submitted` only after the exact Unit resolved from `execution.assignment_item_id` emits `screen_completed` with a successful answer outcome; skipping or completing another Unit does not qualify. Assignments without an item target retain the `course_completed` criterion. The result is submitted under the trusted `sissy` participant and dispatch moves to `awaiting_review`. An authorized manager then approves or returns the result. Approval advances the parent Governance Process through `execution → report → evaluation → finished`. Return clears the prior result and creates a new dispatch `execution_id`; the parent process remains at `execution` while the new attempt runs. Completion events from superseded sessions are ignored by comparing the session ID with the current dispatch execution ID.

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
5. `20261206_10_governance_authority_versions_check.sql`
6. `20261206_11_governance_execution_cycles.sql`

The earlier graph foundation and authority/process-pinning migrations must already be applied.

## Deliberate limits

- No live PostgreSQL integration was run in this environment.
- No UI or notification delivery is added in this increment.
- New processes must pin the updated Workflow v2 and Policy v2 examples; immutable old graph versions are not silently changed.
- Timeout/replacement/disciplines and additional exception paths are deferred.
