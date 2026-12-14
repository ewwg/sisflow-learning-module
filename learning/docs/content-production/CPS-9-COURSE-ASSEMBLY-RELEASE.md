# CPS-9 — Course Assembly & Release

CPS-9 is the release gate at the end of the production pipeline. It compiles the canonical production specification, runs source and runtime quality validation, and emits a small release directory:

- `bundle.json` — Core runtime bundle;
- `quality-report.json` — machine-readable validation report;
- `manifest.json` — course identity, version, entry Unit, counts, and SHA-256/size for each payload artifact.

A release is blocked if `CheckQuality` reports any error. The manifest is deterministic for identical source and template inputs. Files are written via temporary files and rename to avoid leaving partially-written individual artifacts.

## Command

```powershell
go run ./cmd/release-production --spec learning/specs/<course>.json --out-dir releases/<course>/<version>
```

Optional screen template:

```powershell
go run ./cmd/release-production --spec learning/specs/<course>.json --template learning/templates/course-template.json --out-dir releases/<course>/<version>
```

The command does not publish to a server, mutate the course registry, or overwrite a live course. It creates a local release directory only. External media existence and actual photo-tag matches remain outside the current validator's reach.
