# Metrics contract

The module emits **observed learning metrics**, not judgments about the person.

## Task metrics

- `task_correctness` — 0/1
- `response_latency_ms` — response time supplied by client
- `hints_used` — count
- `independent_success` — 1 when correct with zero hints
- `hinted_success` — 1 when correct with hints
- `remediation_triggered` — 1 when an error caused remediation

## Recommended session-level derived metrics

These are intentionally derived outside the raw event stream:

- accuracy = correct assessed tasks / assessed tasks
- median response latency
- first-attempt accuracy
- remediation rate
- independent success rate
- transfer completion rate
- retention accuracy on delayed retest
- number of attempts to stable success

## Important separation

Raw observation != interpretation.

For example:

`task_correctness=1`

does not mean:

`"femininity increased"`

The host platform may combine learning metrics with its own domain model, but the learning module should remain semantically neutral.
