# PhotoSingleChoice — Phase C2: Attempt Lifecycle

## Contract

A submitted answer is a server-authoritative attempt. The browser does not choose its attempt ID.

- `clientRequestId`: client-generated idempotency key. The same key must be reused when retrying the same HTTP request after a timeout or lost response.
- `serverAttemptId`: server-generated UUIDv4, inserted by the host before dispatch to LearningHandler and persisted in the session action journal.
- `_recordedAt`: host timestamp recorded with the action and replayed to reconstruct the same `submittedAt`.
- `attemptId` / `submittedAt`: returned in `evaluation` and `attemptHistory`.

## Runtime behavior

`LearningRuntime` records one `AttemptRecord` for each accepted submit. Each record includes attempt ID, unit, exercise, element, submitted answer, correctness, result, and server submission timestamp. `AttemptsHistory()` returns a defensive slice. Reset clears attempt history; ordinary retry does not.

The event journal also includes `attemptId` on `attempt_started`, `answer_submitted`, and `attempt_completed` events. These are correlated to one attempt.

## Idempotency

The HTTP host checks `clientRequestId` against the durable session journal while holding the same session lock used for runtime mutation and journal writes. If a matching key already exists, the action is not executed or appended again; the host returns the current Learning response.

For backward compatibility, requests without a client request ID continue to work, but they do not have network-retry idempotency. The LearningScreen now supplies a unique `clientRequestId` on each action. A caller retrying the same request must preserve and resend the original ID.

## Replay and compatibility

`serverAttemptId` and `_recordedAt` are stored in the existing session journal. Replay reconstructs attempt records and timestamps. Older journal entries without attempt IDs receive deterministic `legacy-attempt-N` identifiers. Existing journal version and format are unchanged.

## Scope limitations

The server submission timestamp is not the user's actual task-start timestamp. True response duration still requires client timing telemetry to be ingested and correlated by `attemptId`. Attempt records are reconstructed from the existing durable action journal; this change does not introduce a second database table or attempt store.
