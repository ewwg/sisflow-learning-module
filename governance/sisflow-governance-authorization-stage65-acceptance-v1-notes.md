# SisFlow Governance Authorization — Stage 6.5.1 acceptance audit

## Baseline

This acceptance audit is intended for repository commit:

`9d25df5be0a26079ec176348003dc7110b68a97d`

It is an additive, read-only acceptance artifact. It does not change the Policy Registry, Policy Engine, Authorization Service, legacy gates, or Enforcement mode.

## What the audit measures

The SQL report groups durable Stage 6.5 observations by operation, legacy gate, three-valued outcomes, and parity status. It also checks:

- every comparable observation has a Registry audit row;
- Registry `correlation_id` equals the parity `request_id`;
- request IDs are not reused for multiple parity observations;
- which lifecycle operations have actually been exercised;
- whether both `analysis.decide` branches (`approved=true` and `approved=false`) have produced observations.

A zero in the lifecycle matrix means **not exercised**, not passed. `not_comparable` is never counted as a match.

## Operation coverage expected from exercised scenarios

- Process lifecycle: `workflow.start`, `workflow.advance`, `process.policy.reauthorize`.
- Owner decision: `analysis.decide` (both approve and reject branches).
- Directive: `directive.issue`.
- Assignment lifecycle: `assignment.create`, `assignment.acknowledge`, `assignment.start`.
- Assignment execution: `assignment.report_blocked`, `assignment.request_clarification`, `assignment.resolve_blocker`, `assignment.resolve_clarification`, `assignment.submit_result`.
- Assignment review and retries: `assignment.review_result`, `assignment.retry_execution`, `assignment.retry_review`.
- Read access: `process.read`, `process.events.read`.

These are expected operation names from the current Governance code paths. The audit does not claim that every operation is automatically exercised by the existing PostgreSQL E2E test. Run the corresponding application/test scenario before treating an operation as covered.

## Important interpretation boundaries

1. A Registry parity observation compares authorization outcomes. It does not prove that the subsequent business operation succeeded.
2. Business validation failures (wrong assignment state, missing result payload, invalid workflow transition, etc.) must not be relabelled as authorization denials.
3. Early validation failures that occur before the legacy Policy Engine/IAC authorization call do not constitute a legacy authorization decision and therefore should not be fabricated as `not_allowed` parity rows.
4. Dispatch worker/internal operations are a separate trusted execution path. They must be assessed against their actual server-side authorization boundary, not inferred from participant-facing operation rows.
5. `not_comparable` rows require explicit review. They are neither matches nor mismatches.
6. No Enforcement switch and no legacy gate removal is part of this acceptance step.

## Automated catalog test

The patch extends `internal/governance/authorization_registry_test.go` with `TestGovernanceParityOperationCatalog`. It checks that all participant-facing Governance command operations listed above remain registered in `DefaultCommands()`. This is a catalog-drift guard; it does not replace PostgreSQL E2E execution or prove that every operation emitted a parity observation.

## Run

From the repository root, after applying the Stage 6.5 migration and running the applicable Governance scenarios:

```powershell
psql $env:SISFLOW_TEST_DATABASE_URL -v ON_ERROR_STOP=1 -f .\db\audits\20261225_03_governance_authorization_stage65_acceptance.sql

go test ./internal/governance ./internal/ai ./internal/policy ./internal/httpapi ./cmd/server -count=1
```

Review all returned rows from sections 2, 3, and 4. Acceptance requires no mismatches, no Registry evaluation errors, no missing or mismatched audit correlations, no duplicate request IDs, and explicit disposition of every `not_comparable` row. The lifecycle matrix must show the relevant operations as exercised; `not_exercised` is not a pass.

## Scope

This deliverable adds a read-only SQL audit, interpretation notes, and a Go command-catalog regression test. It does not claim Go tests or PostgreSQL E2E tests were run in this environment.
