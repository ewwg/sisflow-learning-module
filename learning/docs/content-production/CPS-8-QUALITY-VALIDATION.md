# CPS-8 — Quality Validation

`cmd/quality-check` runs the canonical CPS validator and verifies the compiled runtime bundle.

```powershell
go run ./cmd/quality-check --spec learning/specs/<course>.json
```

To verify a previously compiled bundle and save a machine-readable report:

```powershell
go run ./cmd/quality-check --spec learning/specs/<course>.json --bundle learning/courses/<course>/config/default.json --out quality-report.json
```

The JSON report contains course/version, pass/fail status, artifact counts, and validation errors. A non-zero exit code means a gate failed.

Checks include all CPS-1..7 source constraints plus runtime entry resolution, unique unit IDs, screen/content/exercise references, navigation targets, and photo-slot references embedded in content. The command compiles in memory from the selected template when `--bundle` is omitted.

This stage does not query the live photo database, assess image suitability with a vision model, or guarantee pedagogical quality of prose. Those require external asset inspection and human/content review. `warnings` is reserved for later advisory checks; it is empty in this version.
