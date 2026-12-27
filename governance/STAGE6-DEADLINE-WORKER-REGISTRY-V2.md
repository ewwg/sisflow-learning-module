# SisFlow Stage 6 — Deadline Worker Registry correction v2

The first deadline-worker Registry release exposed a vocabulary mismatch: Governance graph effects are `allow`/`deny`, while normalized Policy Registry effects must be `allowed`/`not_allowed`. The published v20 -> Rule Set v6 release is retained unchanged for auditability and is not used as the new active pin.

## Activation

1. Set the configured Governance Policy Graph to `sisflow-ai-governance-policy@21`.
2. Run `go run ./cmd/governance-bootstrap`; only policy graph v21 should be newly published. Organization and Workflow selections remain unchanged.
3. Apply `db/migrations/20261227_02_governance_deadline_worker_authorization_v2.sql`.
4. Run `db/audits/20261227_02_governance_deadline_worker_authorization_v2.sql`.
5. Run:

```powershell
go test ./internal/governance ./internal/ai -run "GovernanceDeadlineWorker|DefaultCommandsIncludesDedicatedDeadlineEscalation" -count=1
go test ./internal/ai -run "^TestGovernanceDeadlineWorkerRegistryAuthorizationPostgresE2E$" -count=1 -v
go test ./... -count=1
```

The migration creates normalized Rule Set v7 and the new immutable pin v21 -> v7. It does not update or delete v6 rows or the v20 -> v6 pin. Prior Registry documents may have their publication status retired through the normal single-published-document lifecycle; their JSON, normalized rows, audit history and pins are not rewritten.
