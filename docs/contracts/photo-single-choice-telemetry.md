# PhotoSingleChoice client telemetry

`PhotoSingleChoice` emits supplemental client events through the existing `trackEvent()` queue (`POST /api/v1/telemetry/batch`). It does not create a second journal or duplicate Learning Runtime events.

## Events

| Event | Meaning | Owner |
|---|---|---|
| `photo_choice_rendered` | Renderer mounted for a task | Frontend |
| `photo_choice_first_interaction` | First user selection; includes `first_response_time_ms` | Frontend |
| `photo_choice_answer_changed` | Selection changed after an earlier selection | Frontend |
| `photo_choice_response_submitted` | Client-side timing and selection summary at submit | Frontend |
| `photo_choice_focus_changed` | Window focus/blur transition | Frontend |

The Learning Runtime remains authoritative for `attempt_started`, `answer_received`, `attempt_completed`, `retry_used`, `hint_used`, `skip_used`, and correctness/evaluation. Do not emit these from the component.

## Common payload

- `task_id`, `element_id`, `client_attempt_id`
- `behavior_version` (nullable)
- `source: photo_single_choice`
- `occurred_at` (ISO-8601)

`photo_choice_response_submitted` additionally carries `submitted_at`, `submission_delay_after_first_interaction_ms`, `attempt_duration_ms`, `total_duration_ms`, `attempt_count`, `retry_count`, `answer_changes`, `selection_sequence`, `focus_change_count`, and `selected_option_id`. Optional metric families can be disabled through existing Behavior keys: `trackFirstResponse`, `trackAttemptTime`, `trackAnswerChanges`, `trackSelectionSequence`, `trackFocusChanges`. `trackMetrics: false` disables all client-side events.

## Semantics

- `first_response_time_ms`: task render to first selection.
- `submission_delay_after_first_interaction_ms`: time from first interaction to submit; this is a client-side interval, not a server attempt duration.
- `attempt_duration_ms`: start of current attempt to submit.
- `total_duration_ms`: task render to submit, including retries.
- `answer_changes`: changes after the initial selection; the initial selection is not a change.
- `selection_sequence`: ordered stable option IDs selected during the current attempt.
- Each retry receives a new `client_attempt_id`; the task ID remains stable. This is a frontend correlation identifier, not the authoritative attempt identifier maintained by Learning Runtime.

Durations use `performance.now()` where available; wall-clock timestamps use `Date.now()`. Client timing is observational only and must not be used as authoritative correctness or progress evidence.


## Authority and correlation

`attempt_number` is a client-observed ordinal (`retry_count + 1`). The authoritative attempt count, correctness, and progression remain those returned and persisted by Learning Runtime. Client event IDs and `client_attempt_id` must not be used to infer a server-side attempt record.


## Report integration

Supplemental `photo_choice_*` events are stored in `telemetry_events` under the activity session ID. The course report endpoint reads these events separately from the Learning Runtime journal and returns them in `componentTelemetry`, with per-client-attempt descriptive aggregates in `photoChoiceAttempts`. Runtime timeline, answer correctness, progression, and skill evidence remain sourced only from the Learning Runtime. The report UI flushes queued frontend telemetry before requesting the report so recently emitted observations are included. If raw submission events outnumber submissions recognized by the per-attempt analyzer, the report emits a `photo_choice_aggregation_mismatch` warning rather than silently presenting the derived aggregates as complete.
