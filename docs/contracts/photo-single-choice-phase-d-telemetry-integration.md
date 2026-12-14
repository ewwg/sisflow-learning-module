# PhotoSingleChoice — Phase D: Telemetry correlation

## Existing telemetry retained

The component continues to emit the existing observational events through `trackEvent` and `/api/v1/telemetry/batch`. Runtime evaluation and correctness remain authoritative and continue to be written from the Learning Runtime event journal. No duplicate correctness event is emitted by the browser.

## Correlation key

Each rendered client attempt has a `client_attempt_id`. On submit, `PhotoSingleChoice` passes it as `clientAttemptId` with the answer action. The attempt-history record exposes this correlation value as `clientAttemptId` as well. The HTTP host persists it in the existing action journal alongside the server-generated `serverAttemptId`. During runtime execution and journal replay, `attempt_started`, `answer_received`, `answer_submitted`, and `attempt_completed` events include both identifiers.

This allows the observational browser events and authoritative server events to be joined by `clientAttemptId` even though they may be stored under different session IDs. The server attempt ID remains the canonical identity for skill evidence and server-side history.

## Timing semantics

- `first_response_time_ms`: renderer mount to first user selection.
- `attempt_duration_ms`: start of the current client attempt to submit.
- `total_duration_ms`: initial renderer mount to submit, including retries.
- `submission_delay_after_first_interaction_ms`: first selection to submit.
- `answer_changes`: number of changes after initial selection.
- `selection_sequence`: ordered option IDs selected in this client attempt.
- `focus_change_count`: observed window focus/blur transitions.

Client timings are observational. They are not used to decide correctness, progression, or server submission time. The server's `submittedAt` remains the authoritative submission timestamp.

## Retry semantics

Each retry resets client timing state and generates a new `client_attempt_id`. Each accepted submit receives a distinct server `attemptId`. The task identity remains stable across retries.

## Out of scope

This phase establishes reliable correlation, not a new analytics warehouse or a global skill hierarchy. It does not yet derive latency or hesitation scores into skill evidence; those are subsequent analysis policies that must be explicitly defined and validated.
