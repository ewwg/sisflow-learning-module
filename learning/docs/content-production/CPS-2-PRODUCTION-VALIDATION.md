# CPS-2 — Production Validation

CPS-2 extends the CPS-1 structural/reference validator with pedagogical coverage checks. It does not replace Core's runtime validator and does not change course JSON consumed by the runtime.

## Checks added

- Every Learning Map skill is assigned to at least one curriculum module.
- Every skill has at least one Educational Context, Lesson, and Exercise.
- Every Educational Context is represented by a Curriculum Topic and has a Lesson.
- A Topic's skill must be included in its Module's skill list.
- An Exercise's skill must match the skill declared by its Educational Context.
- Every operation allowed by an Educational Context has at least one Exercise in that context.
- Context studied concepts must be declared by the skill.
- Distinction evidence and exercise required evidence must be declared by the skill; when distinctions are specified, exercise evidence must be covered by those distinctions.
- Media assignment targets must resolve to a declared Material or Exercise, and assignment fields must be populated.

## Run

```powershell
go test ./internal/contentproduction

go run ./cmd/validate-production --spec learning/specs/<course>.json
```

The validator is intentionally conservative: it checks traceability and declared coverage, not the truth or pedagogical quality of prose, the visual suitability of an image, or whether an answer key is factually correct. Those require later review stages and, where applicable, media/database access.

## Compatibility

Existing runtime course bundles and legacy specification formats are untouched. CPS-2 validates only the canonical CPS specification introduced in CPS-1.
