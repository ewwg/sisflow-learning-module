# Telemetry Integrity Layer

Implemented in v22911-2.

## Changes

- Per-event batch validation: one invalid event no longer rejects the whole batch.
- Critical event semantic validation for `photo_choice_response_submitted`, `exercise_response_submitted`, and `learning_answer_evaluated`.
- Per-event response statuses: `accepted`, `duplicate`, `conflict`, `invalid`, `failed`.
- Each event is processed inside its own SQL savepoint; recoverable statement failures roll back only that event while successful events in the same batch can commit.
- Frontend retains `failed` events in its durable queue for retry; invalid/conflicting events continue to be quarantined.
- Conflicting reuse of an existing `event_id` / `runtime_event_id` is distinguished from a normal retry.
- Invalid/conflicting events are persisted in `public.telemetry_integrity_events` by the migration below.
- Frontend quarantines invalid/conflicting events in localStorage instead of retrying them forever.
- Added `GET /api/v1/telemetry/integrity` for basic server-side integrity counts.
- Existing DB uniqueness guarantees remain the authoritative deduplication mechanism.

## Required migration

Apply:

`db/migrations/20261129_telemetry_integrity.sql`

before deploying the new telemetry handler.

## Verification limitation

The project declares Go 1.26.0. The current execution environment only has Go 1.23.2 and cannot download the required toolchain, so the full Go test suite could not be executed here. `gofmt` was run on modified Go files. Frontend dependencies are not installed in the archive environment, so the frontend build could not be run.
