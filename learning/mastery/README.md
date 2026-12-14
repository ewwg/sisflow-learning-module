# learning/mastery

Pure Go implementation of the SisFlow Concept/Evidence mastery transitions
from Content Contract v5.2/v5.3.

## Public API

- `CreateInitialConceptState(concept, now)`
- `ApplyConceptEvidenceObservation(concept, state, observation, stabilityWindowSize)`
- `ReopenConceptEvidence(concept, state, evidenceID, now)`
- `EvaluateConceptClosure(concept, state, validAttemptsByMechanic, transferSatisfied)`

The package has no dependencies outside the Go standard library. It performs
no persistence, HTTP, session resolution, or event-journal operations. Callers
must persist the returned state and keep History as the audit source.

## Semantics preserved

- Failed valid observations occupy the rolling sufficiency window.
- Level L requires cumulative sufficiency at every level 1..L.
- Verification is sticky until explicit reopening.
- Stability uses a separate rolling window of independent `variant_id` values.
- Reopening archives active observations and clears both active windows.
- Concept level is the minimum level of all required Evidence, and is zero if
  any required Evidence is not verified.
- Closure is evaluated independently from Concept level. It checks required
  Evidence verification/level/stability, required mechanic coverage, and
  transfer when required; it returns machine-readable blockers and does not
  mutate or persist ConceptState.
- Concept validation follows the Content Contract shape for Evidence levels,
  required mechanics, mechanic coverage, and prerequisites.
- Input states are not mutated.

## Tests

From this directory in the repository:

```powershell
go test ./learning/mastery
```

This package is the first port slice only. It is not yet wired into the HTTP
server, PostgreSQL projector, or History replay lifecycle.

## History replay

`RebuildConceptStateFromHistory(concept, records, now, stabilityWindowSize)`
reconstructs a ConceptState from the append-only History stream. It applies only
`evidence_observation_recorded` and `evidence_reopened`, in strictly increasing
History sequence order; other event types remain audit-only. It rejects
non-increasing sequences, duplicate relevant event IDs, duplicate observation
IDs, and events that reference another Concept. The function is pure and does
not persist the returned snapshot.
