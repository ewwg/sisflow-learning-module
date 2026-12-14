# CPS-3 — Canonical Course Compiler

`internal/contentproduction.Spec.Compile` converts a validated CPS production spec into the existing Core runtime bundle (`course`, `screens`, `contents`, `exercises`, `photo_slots`). It uses the existing screen template supplied by the caller; it does not create or alter UI screens.

## Graph contract

`assembly.unit_graph[].id` must equal a `lessons[].materials[].id` for teaching units or an `exercise_bank[].id` for assessment units. `type` selects an existing screen: `topic`/`material` → `scr-topic`; `exercise` → `scr-exercise`; `summary`/`finish` → `scr-summary`; `welcome` → `scr-welcome`. `next`, `on_correct`, and `on_wrong` are preserved as runtime transitions. The compiler does not invent routes.

The assembly entry and all transitions must reference declared graph units (checked by CPS-2 validation). Every graph node must resolve to a material or exercise. The compiler currently maps material body/examples and exercise prompt/options/answer-key fields; media asset resolution and richer interaction-specific payloads remain a subsequent CPS stage.

## Go API

```go
data, err := os.ReadFile(path)
var spec contentproduction.Spec
err = json.Unmarshal(data, &spec)
bundle, err := spec.Compile(template.Screens)
encoded, err := json.MarshalIndent(bundle, "", "  ")
```

The compile method calls `Validate` before conversion. Existing `cmd/build-course` legacy input formats remain unchanged; this stage adds a reusable canonical compiler API rather than silently changing legacy CLI behavior.
