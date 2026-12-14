# Go Adaptive Engine — Phase 6-1

## Decision

SisFlow has one backend. Backend learning logic is implemented and executed in
Go; TypeScript backend packages are not a second runtime or a service boundary.
The TypeScript implementations remain reference/parity fixtures during the
migration and can be retired after all consumers and parity checks are closed.

## Go implementation delivered in this slice

| TypeScript responsibility | Go implementation |
|---|---|
| `packages/rotation` | `learning/rotation` |
| `packages/srs` (FSRS-5 scheduling kernel) | `learning/srs` |
| `packages/trainer-engine` (progression/Variant eligibility and explicit choice) | `learning/rotation.ResolveTrainingPlan` and `ResolveTrainingPlanForRequest` |
| `packages/adaptive-learning` (load state, select, append audit event) | `learning/adaptive` |
| `packages/mastery` / `packages/state` | `learning/mastery` |
| `packages/history` / `packages/persistence` | `learning/mastery/history.go` and `internal/learningstore` |
| `packages/contract` learning types | `learning/mastery` plus `learning/rotation` and `learning/srs` domain types |

## Rotation rules preserved

1. SRS-due Evidence ranks before not-due Evidence.
2. Unverified Evidence wins a tie after due status.
3. Least recently selected Evidence wins next; then lowest selection count.
4. Equal top-ranked candidates return `selection_required`; no random choice is made.
5. `REINFORCE` on an unverified level-0 Evidence bootstraps to the normal level-1
   `ADVANCE` target while preserving the requested mode in the audit event.
6. `CHALLENGE` requires the independent stability window and advances by two.
7. Variant eligibility requires a published Variant at the exact target level,
   a suitable mechanic, and sufficient mechanic capability. Multiple eligible
   Variants remain an explicit Trainer choice.
8. Missing SRS state means unscheduled/due. Missing Concept Evidence state,
   archived Evidence, blocked progression, and missing eligible Variants are
   explicit rejections.
9. Selection is pure. The adaptive orchestration persists `evidence_selected`
   only when one Evidence is actually selected.

## FSRS-5

`learning/srs` ports the 17 default FSRS-5 weights and formulas, review grades
(Again/Hard/Good/Easy), retrievability, interval calculation, due checks, and
initial review state. It owns review scheduling only; it does not change
Evidence mastery or observations.

Timestamps are normalized to UTC milliseconds to match the JavaScript Date
contract and avoid sub-millisecond divergence in persisted JSON.

## Persistence and execution

`learning/adaptive.SelectNextEvidenceForTraining` uses the existing
`internal/learningstore` repository contract. It loads ConceptState and SRS
rows, pages the append-only History, calls the Go Rotation implementation, and
appends an idempotent `evidence_selected` event through the existing PostgreSQL
repository. It does not introduce a worker, sidecar, second store, or another
backend process.

## Verification boundary

The new pure Go packages are tested independently of a live PostgreSQL server.
The orchestration tests use an in-memory implementation of the existing
repository interface. A PostgreSQL integration test and an HTTP entry point
are separate follow-up work; this slice does not claim that the adaptive
selection flow is already exposed through the public API.
