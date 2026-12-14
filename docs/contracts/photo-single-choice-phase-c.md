# PhotoSingleChoice — Backend hardening (Phase C)

This change reuses the existing Learning Runtime. It does not add a second task, attempt, or telemetry subsystem.

## Changes

### Server-side answer-key redaction

`Resolver.Resolve` now recursively removes answer-key fields from resolved element properties before they can be serialized to the frontend:

- `correctAnswer`, `correctAnswers`
- `correctAnswerId`, `correctOptionId`
- `answerKey`
- snake_case equivalents

Evaluation remains based on the separately loaded server-side `learning/runtime.Exercise`.

### Behavior enforcement

The current merged `LearningRuntime.Behavior()` remains the source of course + unit settings. Runtime actions now enforce:

- `allowSkip=false` rejects skip;
- `allowHint=false` rejects hints;
- `allowRetry=false` rejects retry;
- `maxAttempts>0` rejects submissions after the configured number of submissions on the current screen;
- `maxHints>0` rejects hints after the configured number for the current unit.

For compatibility, omitted boolean settings retain the existing permissive behavior. `maxAttempts=0` and `maxHints=0` mean unlimited.

Retry is rejected when there is no prior evaluation or the prior answer was correct.

## Tests added

- recursive answer-key redaction while preserving ordinary content;
- enforcement of skip, hint and retry switches;
- enforcement of per-unit maxHints.

## Not yet addressed

- End-to-end API tests using the full course repository and HTTP handler;
- durable server-side attempt IDs and idempotency keys for duplicate submit requests;
- frontend telemetry ingestion/correlation with journal records;
- adaptive behavior updates and task replacement.

The supplied source archive does not contain `go.mod` / `go.work`, and the environment lacks the external `github.com/lib/pq` dependency. `gofmt` succeeded, but Go package tests could not be executed in this environment. Run the project test suite in its normal build environment before merging.
