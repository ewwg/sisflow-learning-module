# SisFlow Governance Authorization — Stage 6.5 E2E acceptance gate

## Purpose

This is a strict, read-only database acceptance gate for the Stage 6.5 Governance Shadow Parity scenarios. It is intentionally separate from the report query in `20261225_03_governance_authorization_stage65_acceptance.sql`:

- the report shows partial coverage and diagnostic rows;
- this gate fails if any of the 18 expected operations has no durable parity observation;
- this gate fails if any expected operation has a mismatch, Registry evaluation error, or `not_comparable` observation;
- this gate requires both `analysis.decide` branches (`approved=true` and `approved=false`);
- this gate checks Registry audit linkage and request ID uniqueness.

The script is read-only and rolls back its transaction. It does not create test fixtures or fabricate parity observations. Run it only after the actual Go/PostgreSQL E2E scenarios have executed.

## Required scenario coverage

| Lifecycle area | Operation(s) |
|---|---|
| Process lifecycle | `workflow.start`, `workflow.advance`, `process.policy.reauthorize` |
| Owner decision | `analysis.decide` with both `approved=true` and `approved=false` |
| Directive | `directive.issue` |
| Assignment lifecycle | `assignment.create`, `assignment.acknowledge`, `assignment.start` |
| Assignment execution | `assignment.report_blocked`, `assignment.request_clarification`, `assignment.resolve_blocker`, `assignment.resolve_clarification`, `assignment.submit_result` |
| Assignment review | `assignment.review_result` |
| Assignment retry | `assignment.retry_execution`, `assignment.retry_review` |
| Read access | `process.read`, `process.events.read` |

Every observation must originate from a real application authorization path. Do not insert rows into `governance_authorization_parity_observations` manually. Do not turn business-state validation errors into authorization denials.

## Run

```powershell
psql $env:SISFLOW_TEST_DATABASE_URL -v ON_ERROR_STOP=1 -f .\db\audits\20261225_04_governance_authorization_stage65_e2e_gate.sql
```

A successful run ends with `stage65_e2e_acceptance = PASS`. A failure raises a PostgreSQL exception and returns a non-zero `psql` exit code.

## Important limitation

This gate verifies the durable evidence after E2E execution; it does not itself execute the application operations. It does not authorize Stage 6.6 Enforcement Migration by itself. The corresponding Go E2E scenario suite and its test results remain required.
