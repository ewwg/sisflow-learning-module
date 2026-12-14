# Phase 6-3 — TaskInstance → LearningRuntime

`POST /api/v1/learning-state/concepts/{concept_id}/next-task` now completes the
selection and TaskInstance path by entering the selected exercise in the
existing course `LearningRuntime`.

## Variant binding

A published Variant must include these fields in `payload`:

- `course_id`: active course ID from the course catalog;
- `exercise_id`: exercise ID authored in that course.

The launcher resolves `exercise_id` to the containing course unit. It does not
assume that an exercise ID is also a unit ID (for example, `ex-a-line` is in
unit `u-q-a-line`). Unknown or ambiguous exercise-to-unit mappings are rejected.

## Execution and persistence

1. Rotation selects Evidence and Trainer resolves a published Variant.
2. Go creates the reproducible TaskInstance and appends
   `task_instance_created` to the existing History.
3. The existing `learningApp` restores or reuses the session's ordinary
   `LearningRuntime`, jumps to the unit containing the selected exercise, and
   writes that jump to the existing session journal.
4. The endpoint returns the TaskInstance metadata and the ordinary Learning
   response under `runtime`.
5. The learner submits an answer through the existing
   `POST /api/v1/learning/{course_id}` endpoint. Existing Runtime evaluation,
   telemetry projection, and EvidenceObservation persistence remain in charge.

The TaskInstance ID is the Runtime journal's `clientRequestId`, so retrying the
same task does not append another jump. The task History payload also records
course/exercise binding. Older Phase 6-2 History payloads without those two
fields remain readable.

No additional backend, worker, database, table, or Runtime is introduced.
