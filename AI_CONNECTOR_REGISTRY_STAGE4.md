# SisFlow — Stage 4: Connector registry and role assignments

## Scope

This stage adds the Go-side read path for the connector catalog introduced by
`20261213_01_ai_dynamic_role_catalog.sql` and a trusted server-side handler
registry. PostgreSQL determines which connector contracts are assigned to an
active role. Go code determines which executable handlers exist.

## Runtime rules

- A connector is visible only when the role, role-to-connector assignment, and
  connector catalog row are all enabled.
- The model receives only connector contracts returned for its active role.
- A database `handler_key` must resolve to a handler explicitly registered by
  trusted server code. Database rows cannot introduce executable code.
- Missing handlers and malformed contracts fail closed.
- Connector assignment is not Governance authority. Each handler must still
  enforce its domain authorization; Governance commands continue to use the
  active Organization and Policy graphs.
- `sissy` remains the learner/participant, not an AI role. `local-user` remains
  the trusted local Governance/API principal.

## New API

- `ConnectorAssignmentResolver`
- `PostgresConnectorResolver`
- `ConnectorHandlerRegistry`
- `ResolveRoleConnectorTools`

This stage deliberately does not yet replace the current orchestrator's tool
execution loop. That integration is Stage 5, where tool offering and dispatch
will be switched together so that the advertised tool set and executable
handler set cannot diverge.

## Apply and verify

Apply `sisflow-stage4-connector-registry.patch` from the repository root:

```powershell
git -c core.whitespace=cr-at-eol apply sisflow-stage4-connector-registry.patch
git diff --check
go test ./internal/ai ./cmd/server
go test ./...
```

No new dependencies or SQL migration are required. The connector tables and
seed records are supplied by Stage 2.
