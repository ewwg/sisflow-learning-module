# CPS-5 — Lesson and learning material production

CPS-5 extends canonical `lessons[].materials[]` with optional structured teaching metadata. Existing materials containing only `id`, `type`, and `body` remain valid.

## Staged lesson sequence

A lesson opts into staged validation by assigning `stage` to one or more materials. Once opted in, the lesson must contain all seven stages:

1. `explanation` — explain the concept and decisive rule.
2. `example` — at least one concrete example in `examples`.
3. `counterexample` — at least one misleading/non-example in `counterexamples`.
4. `feature_analysis` — decisive observations in `key_points`.
5. `application` — a short procedure in `steps`.
6. `self_check` — both `check_question` and `expected_response`.
7. `summary` — compact consolidation in `body`.

Optional `learning_operation` associates a material with a SisFlow operation (`recognize`, `differentiate`, `identify_features`, `compare`, `classify`, `explain`, `describe`, `transfer`). The material's body remains Markdown text. `key_points`, `steps`, examples, counterexamples, and self-check fields remain structured data.

## Runtime mapping

The compiler preserves `stage`, `learning_operation`, `key_points`, `steps`, `examples`, `counterexamples`, `check_question`, and `expected_response` in the runtime content `data` object. It does not invent learner responses, assessment outcomes, or navigation. Exercise assessment remains in `exercise_bank` and the Unit Graph.

## Backward compatibility

Legacy lessons that do not specify any `stage` continue to validate. This allows gradual migration without breaking existing course specifications. A staged lesson is validated as a complete sequence; partially staged lessons are rejected.

## Validation

```powershell
go run ./cmd/validate-production --spec learning/specs/<course>.json
go run ./cmd/compile-production --spec learning/specs/<course>.json --out learning/courses/<course>/config/default.json
```
