# CPS-6 — Exercise bank production and diagnostic quality

CPS-6 extends each canonical `exercise_bank[]` item with an optional `quality` block. It is backward compatible: legacy exercises without this block continue to validate.

## Quality metadata

```json
"quality": {
  "difficulty": "basic",
  "variant_group": "shirt-neckline-recognition",
  "diagnostic_target": "distinguish collar construction from neckline shape",
  "hint": "Compare the edge finishing and the collar piece",
  "rationale": "A collar is a distinct construction element attached at the neckline",
  "distractor_rationales": {
    "b": "The distractor has a neckline but no separate collar piece"
  }
}
```

Allowed difficulty values: `introductory`, `basic`, `intermediate`, `advanced`.

When `quality` is present, all five core fields are required. For choice interactions, every incorrect option must have a `distractor_rationales` entry. This makes each distractor diagnostically intentional rather than merely incorrect. The compiler preserves this block under runtime content `data.exercise_quality`; runtime scoring and progression remain Core responsibilities.

## Bank coverage

The validator checks that every allowed operation in every Educational Context has at least one exercise, every exercise uses the skill assigned to its context, and every required evidence item is declared by the skill and context distinctions. CPS-6 adds per-exercise diagnostic metadata and distractor explanations; it does not invent a target number of exercises or claim broad example diversity from a single item. Use `variant_group` to identify exercises that are alternate examples of the same assessment target.

## Commands

```powershell
go run ./cmd/validate-production --spec learning/specs/<course>.json
go run ./cmd/compile-production --spec learning/specs/<course>.json --out learning/courses/<course>/config/default.json
```
