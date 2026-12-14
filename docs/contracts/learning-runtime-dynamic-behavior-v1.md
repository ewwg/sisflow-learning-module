# Learning Runtime Dynamic Behavior Contract v1

## Purpose

Allow a backend-owned decision component to change the effective behavior of an already mounted exercise. The frontend receives the updated `behavior` snapshot in the normal Learning Runtime response and renders it; it does not choose the adaptation or submit behavior patches.

## Flow

1. Learning Runtime evaluates a learner response and records the authoritative result.
2. If a backend `BehaviorPolicy` is attached, Runtime calls `DecideBehavior(BehaviorContext)`.
3. The policy may return no update, or a `BehaviorUpdate` containing `patch`, `source`, `reason`, and optional `expectedVersion`.
4. Runtime validates the patch against the current course/unit baseline and applies it as a per-unit overlay.
5. Runtime records `behavior_updated` with previous/new versions, patch, source, reason, and the full effective snapshot.
6. The existing HTTP response returns the new `behavior` snapshot. The frontend re-renders the same mounted task using that snapshot.

The exported `ApplyBehaviorUpdate` method is also available to trusted backend orchestration code between learner actions. It is not exposed as a learner action or public frontend command.

## Scope and lifecycle

- Dynamic overlays are scoped to the currently mounted unit.
- Entering/reloading/repeating a unit clears its overlay and returns to the authored course/unit baseline.
- `behaviorVersion` is a deterministic hash of the effective behavior and changes when the effective snapshot changes.
- A stale `expectedVersion` is rejected to prevent updates based on an outdated snapshot.
- No-op patches do not emit duplicate `behavior_updated` events.

## Mutable fields

The initial allowlist covers presentation and interaction behavior: layout/columns, photo/prompt/option visibility, feedback/explanation visibility, zoom, labels, auto-submit/confirmation, option shuffling, selection and answer-change controls, retry/hint permissions, metric collection toggles, and attempt/hint limits.

Scoring keys, correct answers, options, course routing, progression state, and arbitrary unknown keys are not dynamically mutable.

## Hard boundaries

- A patch cannot re-enable a capability explicitly disabled by course/unit configuration (`allowRetry`, `allowHint`, `allowSkip`, `selectionEnabled`, `allowAnswerChange`, or telemetry collection gates).
- A finite configured `maxAttempts`/`maxHints` can only stay the same or decrease; a dynamic patch cannot increase it or make it unlimited.
- `columns` is restricted to 1..6; `layout` is `grid` or `list`.
- Updates require an active exercise and non-empty source/reason.

## Persistence and replay

Backend policy decisions are journaled as `behavior_update` commands immediately after the learner action that triggered them. Session restoration replays the exact patch and expected version rather than re-running an AI/policy decision. This preserves deterministic session history even when the policy is non-deterministic.

## Policy injection

The host injects a `BehaviorPolicy` into `LearningRuntime`. The runtime deliberately does not invent a universal pedagogical strategy: course/decision-engine policy determines *what* adaptation is appropriate; Runtime validates and applies it. A policy can be deterministic, model-assisted, or backed by a broader Decision Engine.
