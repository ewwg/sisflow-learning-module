# SisFlow — Stage 6 Governance consolidated acceptance

**Source baseline:** `9319b944a23d88f7a0016efb199e5bef8da65853`

## 1. Active configuration boundary

The acceptance target is the currently selected configuration:

- Organization: `sisflow-organization@7`;
- Governance Policy: `sisflow-ai-governance-policy@21`;
- Workflow: `management-assignment-lifecycle@4`;
- Policy Registry pin: `sisflow-governance-access.default@7` for Policy Graph v21.

Do not downgrade any selection to v20. Do not apply the v20/v6 migration as a new release. The v20 -> v6 pin and all earlier pins remain immutable historical evidence.

The corrective v21/v7 migration is additive. It preserves the v20/v6 pin and creates the v21/v7 pin. It normalizes source-graph effects (`allow` / `deny`) into Registry effects (`allowed` / `not_allowed`).

## 2. Stage boundary

AI Memory (Stage 5) is already implemented and accepted. It is not reopened or included in this Governance patch.

Stage 6 consolidates the Governance runtime authorization and execution paths already present in the source baseline. This patch does not claim that every policy-addressable command has an independently invocable runtime handler.

## 3. Existing Governance coverage

The baseline already contains implementation and PostgreSQL E2E coverage for:

- process start/advance and process Subject–Resource binding;
- directive and assignment lifecycle authorization;
- interdepartmental message, request, recommendation, and consultation commands;
- AI interaction replies using the original interaction's exact Organization and Policy pins;
- Registry allow/deny, audit failure, and reply replay protection;
- assignment review callback scope and stale Dispatch claim rejection;
- priority Dispatch and Owner Review;
- the dedicated deadline-worker system principal.

The added E2E assertion calls the actual `GovernanceInteractionDeadlineWorker.escalateOne` path using the selected Organization v7 and Policy v21 pins. It uses a newly generated UUID that has no interaction row, so the worker must authorize and append its correlated Registry decision, then safely perform a no-op conditional transition. It does not update a request or process.

## 4. Deferred scope and parity

The known `local-user / assignment.create` missing-subject-role-facts defect remains deferred. Do not rewrite prior requests or decisions to address it.

Existing parity observations with status `not_comparable` remain `not_comparable`. They are not parity successes and must not be rewritten as `match`.

Commands without an independently invocable runtime binding remain classified by their actual implementation status. Do not invent handlers or synthetic Registry audit rows to inflate coverage.

## 5. Historical integrity

No historical process, decision, parity observation, graph version, policy pin, binding, or audit row is updated or deleted by this patch. No migration, bootstrap, config edit, or DB cleanup is part of this acceptance patch.

## 6. Verification

With `SISFLOW_TEST_DATABASE_URL` set to the isolated PostgreSQL test database:

```powershell
go test ./internal/ai -run "^TestGovernanceDeadlineWorkerRegistryAuthorizationPostgresE2E$" -count=1 -v
go test ./... -count=1
```

Run the existing read-only v21/v7 audit:

```powershell
psql "$env:SISFLOW_TEST_DATABASE_URL" -v ON_ERROR_STOP=1 -f .\db\audits\20261227_02_governance_deadline_worker_authorization_v2.sql
```

Expected Registry state: Policy Graph v21 -> Rule Set v7, 240 normalized rules, zero invalid effects, exact deadline-worker rule, and unchanged historical pins v19/v5 and v20/v6. The PostgreSQL E2E must show the actual worker path produced exactly one correlated allowed Registry audit decision.

No migration or bootstrap is required if the v21 -> v7 pin is already present.
