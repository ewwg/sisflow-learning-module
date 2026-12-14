# PhotoSingleChoice frontend configuration v1

## Scope

This contract applies to `photo_single_choice` elements rendered by the main
`/learning/:id` Learning Runtime. `/practice` and `/lady` remain test paths and
are not part of the target runtime.

The renderer receives three configuration layers. The Learning Runtime also
returns a deterministic `behaviorVersion` derived from the effective course
and unit behavior; the renderer records it with the applied behavior snapshot.

1. `element.properties` (`config` prop): static per-element presentation and
   interaction defaults.
2. `element.properties.data`: task content and task-level defaults.
3. `behavior` from the Learning Runtime: server-controlled runtime behavior;
   it takes precedence over element properties and may change while the
   component remains mounted.

The frontend renders the supplied state and reports user actions. It does not
select the next exercise, calculate correctness, or decide course progression.
Task-level labels and display options are fallbacks when not overridden by
runtime behavior. The renderer uses responsive laptop-first image sizing unless
`photoHeight` is explicitly supplied.

## Supported configuration

| Field | Meaning | Default |
|---|---|---|
| `columns` | Number of option columns | `2` |
| `layout` | `grid` or `list` | `grid` |
| `shuffleOptions` | Shuffle displayed options | `false` |
| `showPhoto` | Show the main task photo | `true` |
| `showZoom` | Allow opening the main photo in the lightbox | `true` |
| `zoomLabel` / `zoomCloseLabel` | Accessible zoom and close labels | Russian defaults |
| `photoHeight` | Optional main photo height in pixels (1–1200); otherwise responsive laptop-first CSS sizing | responsive |
| `showPrompt` | Show the prompt | `true` |
| `showOptionImages` | Show option images | `true` |
| `showOptionLabels` | Show option labels | `true` |
| `photoAspect` / `photoFit` | Main image aspect ratio and object-fit | `4 / 3` / `contain` |
| `optionImageAspect` / `optionImageFit` | Option image aspect ratio and object-fit | `4 / 3` / `contain` |
| `selectionEnabled` | Allow selecting options | `true` |
| `allowAnswerChange` | Allow changing a selected option | `true` |
| `autoSubmit` | Submit immediately after selection; otherwise show one explicit check button | `false` |
| `confirmationRequired` | Require an explicit submit button; it does not add a second confirmation click | `false` |
| `allowRetry` / `maxAttempts` | Allow retry; zero means unlimited | `true` / `0` |
| `allowHint` | Show the hint control | `true` |
| `showFeedback` | Show correctness feedback | `true` |
| `showExplanation` | Show explanation after a correct answer | `false` |
| `showWrongExplanation` / `showWhyWrong` | Show explanation after an incorrect answer | `false` |
| `submitLabel`, `confirmLabel`, `submittingLabel` | Button labels; `confirmLabel` is used when `confirmationRequired` is true | Russian defaults |
| `correctLabel`, `incorrectLabel`, `retryLabel`, `attemptLimitLabel` | Feedback, retry and exhausted-attempt labels | Russian defaults |
| `showRetry` | Hide or show the retry control; server `allowRetry` remains authoritative | follows `allowRetry` |
| `trackMetrics` | Enable client-side supplemental telemetry | `true` |
| `trackFirstResponse`, `trackAttemptTime`, `trackAnswerChanges`, `trackSelectionSequence`, `trackFocusChanges` | Enable individual telemetry groups | `true` |

Each option supports `id` (required and stable), `label`, `image`, `disabled`,
`hidden`, and `ariaLabel`. The server receives the stable option ID, not its
visual array index.

## Runtime behavior

- Runtime behavior overrides static element properties.
- Changing the option set removes a selected option if its ID no longer exists.
- Replacing the task content when no explicit `taskId` is supplied creates a
  new local task identity and resets attempt-local state.
- A submission lock prevents duplicate requests while a response is pending.
  The lock is released if the Learning Runtime reports an action failure.
- First-response time is measured from the beginning of the current attempt;
  total task time remains measured from the beginning of the task.
- Correctness and retry availability continue to come from the server response.

## Non-goals

This frontend contract does not define course sequencing, exercise selection,
correctness evaluation, skill scoring, or adaptation policy. Those remain
server responsibilities.
