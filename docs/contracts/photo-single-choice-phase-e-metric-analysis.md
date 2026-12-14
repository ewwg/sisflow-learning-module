# PhotoSingleChoice — Phase E: descriptive metric analysis

## Purpose

Phase E adds a pure analysis layer over existing telemetry. It does not change correctness, course progression, adaptive difficulty, or user skill profiles.

## Metrics derived per client attempt

- `first_response_time_ms`: renderer mount to first selection, when the event exists.
- `decision_time_ms`: first interaction to submission, using the existing `submission_delay_after_first_interaction_ms` field.
- `attempt_duration_ms`: attempt start to submission.
- `answer_changes`: explicit change count from submit payload, with change-event count as fallback.
- `selection_count` and `selection_sequence`: observed number and order of selected option IDs.
- `focus_change_count`: observed focus/blur transitions.
- `hint_usage_count`: count of `hint_used` runtime events correlated by `clientAttemptId`.

Missing timings remain null. The analyzer does not estimate values from unrelated timestamps.

## Identity and event sources

The analyzer groups events by client attempt ID. It accepts the frontend snake_case field (`client_attempt_id`) and the server runtime camelCase field (`clientAttemptId`). The server attempt UUID (`attemptId`) remains authoritative for persisted attempt identity; client ID is the cross-stream correlation key.

Hint actions now carry the current `clientAttemptId` from `PhotoSingleChoice` through `HintBox` and LearningScreen. The Learning Runtime includes it in the authoritative `hint_used` event payload.

## Interpretation boundaries

These are descriptive process measures, not psychological diagnoses or direct skill scores. More answer changes do not necessarily mean uncertainty; longer decision time does not necessarily mean lower competence; focus changes do not prove distraction. No composite hesitation/confidence/automation score is introduced in this phase.

Correctness remains sourced from server evaluation, not client telemetry. Any later skill evidence policy must combine multiple attempts, task difficulty, opportunity count, and independent assessment criteria.
