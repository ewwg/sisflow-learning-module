# Phase 6-2 — Go Trainer TaskInstance

The backend creates a reproducible `TaskInstance` from an immutable published
`rotation.Variant`. The former TypeScript `SeededRandom` algorithm (Mulberry32)
is ported byte-for-byte at the uint32 arithmetic level so a seed produces the
same random sequence during the migration.

## HTTP endpoint

`POST /api/v1/learning-state/concepts/{concept_id}/next-task`

Requires `X-Session-Id` for an existing activity session.

Request:

```json
{
  "event_id": "evidence-selection-event-id",
  "task_event_id": "task-created-event-id",
  "task_instance_id": "task-instance-id",
  "seed": 12345,
  "progression_mode": "REINFORCE",
  "now": "2026-11-20T10:00:00Z",
  "created_at": "2026-11-20T10:00:00Z",
  "variant_id": "optional-explicit-variant-id"
}
```

`created_at` is required so retries reproduce the same TaskInstance; `now`
may be omitted, in which case `created_at` is also used as the selection time.

The endpoint loads ConceptState, SRS and History from the existing PostgreSQL
repository, delegates Evidence selection to Rotation, resolves the eligible
Variant through the Trainer plan, creates the TaskInstance, returns both the
selected immutable Variant and TaskInstance, and appends `task_instance_created`
to the existing append-only History. No new database,
worker, service, or table is introduced.

If Rotation cannot choose one Evidence, its selection status is returned. If
Trainer has multiple eligible Variants, the response is
`variant_selection_required` with the eligible IDs; the caller retries with the
same `event_id` and an explicit `variant_id`. The selection History event is
idempotent, and the task event is independently idempotent by `task_event_id`.
A reused event ID with different content is rejected.

## TaskInstance contract

The stored object contains `id`, `variant_id`, `variant_version`, `seed`,
`parameters`, and `created_at`. Only published Variants can create instances.
Mechanic-specific parameter builders receive the Variant and the seeded PRNG;
they must not read the clock or use non-seeded randomness. Without a builder,
`parameters` is an empty object, which is appropriate for authored static
presentations such as the current skirt-silhouette Variants.
