# CPS-4 — Media and Interaction Binding

CPS-4 completes the compiler's mapping from canonical production artifacts to Core runtime data.

## Media assignments

Each `media_assignments[]` record compiles to a runtime `photo_slots` entry named `p-<assignment-id>`. `asset_ref` is emitted as the slot's `code`; optional `tags_all`, `tags_any`, `tags_like_any`, `score_by`, `ttl`, and `strict` are transferred to the corresponding Core `PhotoQuery` fields. The slot is attached to its `target_ref` as `@p-<assignment-id>`:

- material target: `contents[...].data.media[]` and `data.photo` (first assigned slot);
- exercise target: `contents[...].data.task.media[]`, `data.task.src`, and `data.photo` (first assigned slot). Exercise `data.task` also contains the prompt and options in the shape expected by the existing exercise screen.

Core's resolver already resolves `@slot` recursively, so the emitted references are runtime-resolvable. `asset_ref` is treated as a concrete photo/material code; it is not interpreted as a tag expression.

## Interaction payloads

`exercise_bank[].interaction_data` supports `mode`, `basis`, `case_sensitive`, `hotspots`, and `highlight`. These compile to the matching Core exercise fields. Canonical interaction type `hotspot` maps to Core evaluator type `image_hotspot`. The answer key continues to populate the evaluator's answer fields (`correctAnswer`, `correctAnswers`, `acceptedAnswers`, `correctMatches`).

Unknown interaction payload keys and unsupported hotspot modes are rejected during CPS validation. Hotspot payload decoding errors are returned by the compiler.

## Navigation limitation

The canonical graph can describe `on_incomplete`, but the current Core `CourseUnit`/navigation runtime has no corresponding transition field or behavior. CPS compilation therefore fails explicitly when `on_incomplete` is supplied; it is never silently discarded. `next`, `on_correct`, and `on_wrong` remain supported.

## Compile command

```powershell
go run ./cmd/validate-production --spec learning/specs/<course>.json
go run ./cmd/compile-production --spec learning/specs/<course>.json --out learning/courses/<course>/config/default.json
```

Optional template override:

```powershell
go run ./cmd/compile-production --spec <course.json> --template learning/templates/course-template.json --out <bundle.json>
```

The command compiles using the screens from the selected template. It does not generate frontend code or mutate the source production specification.
