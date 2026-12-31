# SisFlow Stage 7 — Acceptance Status v1

This document records implementation and evidence status. It does not mark unexecuted tests as passed.

| Stage | Scope | Status / evidence |
|---|---|---|
| 7.1 | Server-bound learner subject and pinned Organization Graph evidence | Previously passed by the user's PostgreSQL E2E run; `participant/sissy`, active human, active learner assignment and graph pins were present in the audit snapshot. |
| 7.2 | Append-only migration of effective legacy `local-user` constraints to `participant/sissy`; retire orphaned direct permission admin surface | User's latest SQL audit `sql-result(41).csv`: all 3 checks PASS. Historical source rows and provenance remain unchanged. |
| 7.3 | Course/module/exercise/material authorization through the existing shared user-operation AuthorizationService | Implementation and migration `20261231_04` prepared. Patch apply check PASS. PostgreSQL migration audit and Go/PostgreSQL E2E execution are pending. |
| 7.4 | IAC-authorized Governance restriction apply/revoke lifecycle and database-generated audit events | Implementation and sqlmock lifecycle tests prepared. Patch apply check PASS. Runtime execution against the user's PostgreSQL/IAC configuration is pending. |
| 7.5 | Explicit role facts for `assignment.create`; prevent reintroduction of retired `owner-superuser` | Current process-pinned subject resolver already initializes false for every Organization Graph role and true for active assignments. New PostgreSQL E2E assertion checks all six current operational role facts and absence of `owner-superuser`. Test execution is pending. |

## Required verification after applying the combined patch

1. Apply `db/migrations/20261231_04_stage7_learning_resource_authorization.sql`.
2. Run `db/audits/20261231_04_stage7_learning_resource_authorization_readiness.sql`; all three checks must be `PASS`.
3. Run targeted tests:

```powershell
go test ./internal/ai -run 'Test(ApplyAccessRestriction|RevokeAccessRestriction|Restriction|GovernanceToolExposesRestrictionLifecycleOperations|GovernanceCommandForArgs|UserOperationResourceResolver)' -count=1 -v
go test ./internal/httpapi -run 'TestCourseTree' -count=1 -v
go test ./cmd/server -run 'TestLearningRuntimeHandlerFailsClosedWhenCourseAccessIsDenied' -count=1 -v
```

4. Run PostgreSQL E2E tests with the isolated test database configured:

```powershell
go test ./internal/ai -run 'Test(PostgresUserOperationAuthorizationE2E|GovernanceAuthorizationLifecyclePostgresE2E)' -count=1 -v
go test ./internal/iac -run '^TestOrganizationV7PolicyV21RestrictionAuthorization$' -count=1 -v
```

5. Run the full suite:

```powershell
go test ./... -count=1
```

Stage 7 is accepted only after the migration audit, targeted tests, PostgreSQL E2E tests, and full suite pass. No historical graph version, process, decision, constraint, binding, or audit record is to be rewritten.
