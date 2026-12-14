# Exercise Format Catalog — first implementation slice

## Purpose

The Practice registry is the discovery catalog for interactive formats. It is
not, by itself, proof that every listed component can be inserted into a
course. Course authoring must use explicit runtime compatibility metadata.

## Compatibility states

- `course_native`: the format is currently supported end-to-end by CPS,
  server-side evaluation and the standard Course Player without translation.
- `adapter_required`: the format exists in Practice, but a mapping to the
  course contract, answer model, evaluation and telemetry has not been
  implemented and verified. Do not select it for a released course.
- `standalone_only`: the component is a tool or conditioning module with its
  own lifecycle, not an ordinary Exercise Bank item.

Unknown formats default to `adapter_required` (fail closed).

## Current first-slice policy

Only `single_choice` and `hotspot` are marked `course_native`. CPS explicitly
accepts these interaction types (with `hotspot` compiled to `image_hotspot`),
and the runtime evaluator and standard Course Player have corresponding
handling. This deliberately conservative allowlist must be expanded only
when a format adapter and end-to-end regression test exist.

Practice-only formats are not removed or rewritten. They remain available in
Practice while the course builder can query `getCourseSelectableExercises` to
obtain only formats that are currently safe to offer for course inclusion.

## Registry integrity

Category counts are derived from `EXERCISES`; they are no longer duplicated as
manual constants. Adding or removing a registry entry therefore updates the
Practice category counts automatically.

## Not implemented in this slice

- No course-builder UI or backend endpoint has been added.
- No new runtime format or answer evaluator has been added.
- No existing course bundle or Exercise schema has been migrated.
- `adapter_required` formats must not be presented as course-ready.

The next vertical slice is to expose this allowlist to the course authoring
surface, then add one adapter at a time with compiler, evaluator, player,
telemetry and regression coverage.
