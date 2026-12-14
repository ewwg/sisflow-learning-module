# CPS-7 — Media Assignment Production

CPS-7 tightens the contract between authored media assignments and the existing Core `PhotoQuery` resolver. It corrects an earlier mismatch: Core accepts only `lesson` and `exercise` as `photo_slots.role`; `example` and `counterexample` are semantic purposes, not runtime roles.

## Canonical media assignment

```json
{
  "id": "blouse-example-01",
  "target_ref": "mat-blouse-example",
  "role": "lesson",
  "purpose": "example",
  "required_evidence": ["collar"],
  "tags_all": ["cat:top", "type:blouse"],
  "score_by": "garment",
  "ttl": "20m",
  "strict": true
}
```

`asset_ref` is optional when one or more tag selectors are supplied. It remains available for a concrete photo code. At least one selector is required: `asset_ref`, `tags_all`, `tags_any`, or `tags_like_any`.

## Validation rules

- `role` is exactly `lesson` or `exercise`, and must match the referenced material or exercise.
- `purpose` may be `illustration`, `example`, `counterexample`, `comparison`, `detail`, or `reference`.
- `required_evidence` must be declared by the target skill; for exercise targets it must also be required by that exercise. For material targets it must be covered by the Educational Context distinctions when those are specified.
- Every selector tag must use a prefix recognized by the existing Core tag validator (`cat:`, `type:`, `color:`, `material:`, `silhouette:`, `scene:`, etc.; legacy prefixes remain accepted).
- `tags_like_any` patterns must contain `%`, matching Core's SQL-LIKE contract.
- `score_by` is `person` or `garment`.
- `ttl` must be a positive Go duration such as `15m` or `1h`.
- Assignment IDs must be unique and `target_ref` must resolve to a declared lesson material or exercise.

## Compilation

The compiler emits a Core-compatible `photo_slots` entry for each assignment and attaches its `@slot` reference to the target content. `asset_ref` maps to `code`; tag selectors, role, score strategy, TTL, and strictness map to their existing `PhotoQuery` fields. `purpose` and `required_evidence` are authoring-time validation metadata; they do not add unsupported fields to Core's `PhotoQuery`.

The validator checks tag syntax and prefixes, not whether a particular tag currently exists in the connected photo database. Database-level existence and result-count checks require a live photo repository and are intentionally not claimed by this static validator.

## Commands

```powershell
go run ./cmd/validate-production --spec learning/specs/<course>.json
go run ./cmd/compile-production --spec learning/specs/<course>.json --out learning/courses/<course>/config/default.json
```
