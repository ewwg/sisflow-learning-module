# SisFlow Stage 7 — Acceptance Status v2

This document records implementation and evidence status. Historical graph versions, processes, decisions, bindings, constraints, and audit records are not rewritten.

| Stage | Scope | Status / evidence |
|---|---|---|
| 7.1 | Server-bound learner subject and pinned Organization Graph evidence | PASS — PostgreSQL E2E verified `participant/sissy`, active human participant, active learner assignment, and graph pins in the authorization audit snapshot. |
| 7.2 | Append-only migration of effective legacy `local-user` constraints to `participant/sissy`; retire orphaned direct permission admin surface | PASS — SQL audit `sql-result(41).csv`: 3/3 checks PASS. Historical source rows and provenance remain unchanged. |
| 7.3 | Course/module/exercise/material authorization through the existing shared user-operation AuthorizationService | PASS — SQL audit `sql-result(42).csv`: 3/3 checks PASS. `TestPostgresUserOperationAuthorizationE2E` passed with 13 constraints and course/module/exercise/material scopes. The published Rule Set v3 remains authoritative. |
| 7.4 | IAC-authorized Governance restriction apply/revoke lifecycle and database-generated audit events | PASS — `TestGovernanceRestrictionLifecyclePostgresE2E` passed against PostgreSQL. Verified `allowed → not_allowed → allowed`, apply actor `regime-control-head`, revoke actor `owner`, four lifecycle events, denial without DB mutation, and append-only UPDATE rejection. |
| 7.5 | Explicit role facts for `assignment.create`; prevent reintroduction of retired `owner-superuser` | PASS — `TestGovernanceAuthorizationLifecyclePostgresE2E` passed. The persisted `assignment.create` request snapshot contained explicit true/false values for all six current operational roles and no `subject.role.owner-superuser`. |

## Remaining final acceptance command

The complete Go suite passed before the latest Stage 7.4 PostgreSQL E2E test was added. Both Governance lifecycle PostgreSQL E2E tests then passed together. Run the full suite once more to verify the final combined working tree:

```powershell
go test ./... -count=1
```

Stage 7 implementation and targeted PostgreSQL evidence are complete. Final stage sign-off is pending this last full-suite run. No historical graph version, process, decision, constraint, binding, or audit record is to be rewritten.
