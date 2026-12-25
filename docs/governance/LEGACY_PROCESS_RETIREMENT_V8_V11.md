# Governance legacy process retirement: Policy Graph v8 and v11

## Decision

Policy Graph versions `sisflow-ai-governance-policy@8` and `@11` are retired from active operation. They are excluded from the future Authorization Enforcement scope. They are not rebound to a newer Registry Rule Set.

## Data handling

- Processes already in `completed` or `cancelled` remain unchanged.
- Processes in `running` or `blocked` are changed to `cancelled`.
- Each changed process receives one append-only `process_retired` event.
- The process context receives a `legacy_retirement` record with the reason, actor, policy version, and timestamp.
- Workflow and policy graph identity/version columns are not changed.
- Process rows, prior events, parity observations, and authorization decisions are not deleted or rewritten.
- The migration is transactional: if the event write fails, the status changes roll back too.

## Enforcement boundary

The retired versions are historical records only. New and current processes continue to use their existing immutable Registry pins. This migration does not enable Enforcement and does not change the authorization behavior of any process on policy versions 15, 16, or 17.

## Execution

Apply `db/migrations/20261225_07_governance_legacy_process_retirement.sql` with `psql -v ON_ERROR_STOP=1`. Review the returned `processes_retired` and `retirement_events_written` counts and the final status summary. The operation is safe to rerun: only rows still in `running` or `blocked` are changed, so reruns do not append duplicate retirement events.
