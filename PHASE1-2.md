# sisflow — Phase 1 migration and Phase 2 mastery core

Baseline: Content Contract v5.2, architecture refinements v5.3.

## Phase 1 migration

- The domain contract was moved from `frontend/src/trainer/core` to `packages/contract`.
- `frontend/src/trainer/core/index.ts` remains as a deprecated compatibility re-export.
- `MechanicCapability` now declares `evaluation_mode: backend | client | hybrid`.
- `TaskInstance` is distinct from immutable `Variant`; it stores the concrete seed and parameters for one reproducible presentation.
- Client-evaluated, hybrid, and acceptance-result transport schemas are explicit. Backend plausibility checks do not claim to independently verify client correctness.

## Phase 2 implementation

`packages/mastery` contains pure functions only. It has no database, API, React, or filesystem dependency.

Implemented:
- rolling sufficiency over the latest N observations of all outcomes;
- failure occupies a slot and can reduce mastery;
- cumulative evidence levels 0..5;
- independent-variant stability windows;
- concept level as the minimum verified required evidence level;
- Concept × Mechanic coverage independent of mastery;
- closure gate over verified levels, requested stability checks, mechanic coverage, and optional transfer;
- immutable state transition helper.

Tests: `packages/mastery/test/mastery.test.mjs` (Node built-in test runner). Contract schema tests are in `packages/contract/test/contract.test.mjs` and run after dependencies are installed.

## Verification

Run from repository root:

```bash
npm install
npm run typecheck
npm run test:mastery
npm run build
```

The mastery package compiled with the globally available TypeScript compiler and all 8 mastery tests passed. Workspace dependency installation timed out; Zod-backed contract tests and the full frontend build therefore remain unverified. Run the commands above in an environment with npm registry access.

## Architecture constraints carried forward

- `Mastery` remains a pure state-transition/calculation package; persistence belongs to backend services.
- Backend services must call repositories; repositories own SQL access.
- SQL migrations are authored for SQLite MVP while avoiding SQLite-only constructs that obstruct PostgreSQL migration.
- Phase 3 defines SQL schema and API/service boundaries; SQLite connection/persistence is wired in Phase 4.
- `Task Generator` and generic `Memory` are not Phase 3/4 services. A selector may choose an immutable Variant; procedural presentation parameters belong to a reproducible `TaskInstance`. SRS remains separately defined.
