# SisFlow Stage 7 — AI role Governance permissions

## Authorization rule

A Governance command is executable only when BOTH checks allow it:

1. `public.ai_roles.permissions` contains the exact Governance command ID for the active, enabled AI role.
2. The pinned Governance Policy Graph independently returns `Allowed=true` for the server-resolved actor, command, resource and attributes.

An empty permissions array denies all Governance commands. The role list is an additional allowlist, not a grant that bypasses Governance Policy.

## Runtime changes

- `GovernanceRuntime.Execute` maps each tool operation to its canonical Governance command and checks the active role's `permissions` in PostgreSQL before invoking any side-effecting or read operation.
- `advance_process` checks the exact `command` supplied in the tool arguments.
- `assignment_action` maps each action to its canonical command.
- The previous hardcoded Owner-only checks for process read and policy reauthorization are removed. Those capabilities are now controlled by the role allowlist AND the pinned Policy Graph.
- Governance actor IDs are derived from the server-resolved AI `role_id` (`_` becomes `-`); no actor identity is accepted from tool arguments.
- The Organization Graph must still contain the active AI participant and role assignment, and the Policy Graph must contain the matching explicit allow rule. The workflow graph is unchanged; no workflow is created per role.

## Migration

Run `db/migrations/20261213_03_ai_role_governance_permissions.sql` after stages 2 and 6. It copies allowed command IDs from the latest published `sisflow-ai-governance-policy` graph into currently empty built-in system-role permission arrays. Existing non-empty administrator settings are not overwritten. If the required published policy graph is absent, migration fails rather than silently granting or inventing permissions.

New roles start with `permissions=[]` and therefore have no Governance command authority. To grant a command, configure the role allowlist AND publish a Policy Graph version with a matching allow rule. The Organization Graph must also represent the role's AI participant/assignment. These are updates to the existing shared graphs, not new graphs or workflows per role.

## Verification

```powershell
git diff --check
go test ./internal/ai ./internal/governance ./internal/httpapi ./cmd/server
go test ./...
```

The migration is idempotent for already-configured roles: it only populates system roles whose permissions remain exactly `[]`.
