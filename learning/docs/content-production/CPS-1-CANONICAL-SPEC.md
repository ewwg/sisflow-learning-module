# CPS-1 — Canonical Production Specification

Status: first executable contract (schema version `0.1`).

## Files

- `learning/schemas/course-production-spec.schema.json` — JSON Schema Draft 2020-12, for editor/CI structural validation.
- `internal/contentproduction/spec.go` — typed Go model and semantic/cross-reference validation.
- `cmd/validate-production` — command-line validator.

## Validate

```powershell
go run ./cmd/validate-production --spec learning/specs/<course-production-spec>.json
```

The validator checks required course/domain metadata, unique IDs, skill declarations, allowed operations, references between sections/skills/contexts/modules/topics/lessons/exercises, exercise answer keys, and Unit Graph transitions.

## Canonical relationships

`Domain` scopes the subject. `LearningMap` defines sections and skills. `Curriculum` organizes skills into modules and topics. Each topic points to one `EducationalContext`. Lessons and exercises point to that context; exercises additionally point to the skill and declare an operation. `Assembly` is the runtime route, not the learning map.

## Compatibility boundary

This is a new production-source contract. Existing `lessons`, `learning_plan`, and `steps` specifications remain untouched and continue to serve the current `cmd/build-course` paths. CPS-1 does not silently migrate or reinterpret them. The next implementation step is an explicit compiler adapter from this contract to the existing runtime bundle, with fixtures proving output compatibility.

## Current validator limits

The validator does not yet inspect media assets in the photo database, validate screen bindings against the frontend registry, or compile the Unit Graph into runtime JSON. Those belong to media assignment validation and CPS compiler integration, not to this contract-only step.
