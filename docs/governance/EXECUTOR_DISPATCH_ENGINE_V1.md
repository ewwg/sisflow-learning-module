# SisFlow Governance — Executor & Dispatch Engine v1

## Purpose and boundary

Governance Assignments are dispatched only to an Executor registered by trusted server code. The current server registers the Learning Runtime adapter for the Organization participant `sissy`. The adapter does not create a second runtime or persistence subsystem; it uses the existing Learning Runtime and its durable action journal.

SisFlow currently runs in a trusted single-user environment. Governance HTTP handlers use the server-configured `local-user` identity; this is the intended deployment model for this project, not a multi-user authentication boundary.

## Execution contract

A Learning Runtime assignment includes:

```json
{
  "execution": {
    "assignment_item_id": "ex-a-line",
    "course_id": "skirt-silhouette-mvp",
    "course_version": "1.1.0"
  }
}
```

`assignment_item_id` is the exercise ID declared by exactly one unit in the published course. The adapter uses `learningApp.LaunchTask` to resolve that exercise to its unit, journal the Runtime jump, and return the opened exercise. Unknown or ambiguous exercise IDs are rejected. The `execution_id` is the Runtime activity session ID and the task-instance idempotency key.

## Parent Workflow integration

1. A process is created at the Workflow Graph entry node `order`.
2. The owner advances it through `analysis` and to `directive`; a directive may be issued only at the `directive` node.
3. Creating an assignment resolves the parent transition `directive → assignment` with `assignment.create`, in the same transaction as the assignment insert. The assignment's own lifecycle separately resolves `assignment → assigned`.
4. Dispatch advances the parent process `assignment → execution` once before invoking the executor. Retries are idempotent while the process remains at `execution`.
5. Returning a result leaves the parent process at `execution` while a new assignment execution cycle starts.
6. Approval resolves the parent path `execution → report → evaluation → finished` in the same transaction as assignment completion.

The published Workflow Graph v2 is not modified. The existing graph already contains the required parent transitions.

## Execution cycles and stale events

The dispatch row holds the active `execution_id`. A return or blocker/clarification resolution generates a new UUID and resets dispatch attempts. The old Runtime session remains in history. For an item-scoped assignment, a `screen_completed` event is accepted only when its session ID equals the current dispatch `execution_id`, its Unit ID matches the Unit resolved from the immutable exercise ID, and its payload records a correct, non-skipped completion. Course-scoped assignments continue to use `course_completed`. Course, version and exercise metadata must also match the immutable Assignment execution specification. Late events from an older cycle are ignored.

Retries within one cycle reuse the same `execution_id`; the Runtime journal makes the exercise jump idempotent. A new review-return cycle always gets a different ID and therefore a fresh Runtime session.

## Verification scope

- Unit coverage verifies exact exercise-to-unit resolution and idempotent task launch through the existing Runtime journal.
- Governance Workflow tests verify the parent transition path and assignment lifecycle path.
- PostgreSQL-specific behavior requires running the project integration tests against a dedicated `SISFLOW_TEST_DATABASE_URL`; this patch does not execute migrations or mutate a live database.
