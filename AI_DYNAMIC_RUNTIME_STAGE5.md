# SisFlow — Stage 5: Dynamic AI Runtime

## Scope

This stage switches the server's role-aware chat path to the PostgreSQL role
catalog introduced in Stage 2, the role-to-model resolver from Stage 3, and the
connector assignment registry from Stage 4.

The three user-facing role-card fields remain unchanged:

1. Name (`ai_roles.name`)
2. Description and operating instructions (`ai_roles.description`)
3. Role / permissions (`ai_roles.permissions`, JSON array)

`role_id` and lifecycle fields remain technical metadata. Model/provider and
connector assignments remain separate settings, not role-card fields.

## Runtime changes

- `PostgresRoleCatalog` resolves enabled roles by `role_id`, returning the
  database name, description/instructions, and permissions JSON.
- When the database catalog is configured, an unknown or disabled role is
  rejected. It is not silently converted to Curator.
- Conversation creation and role changes validate against the same catalog.
- The chat handler uses the database description as the role's system
  instruction. The mandatory embedded Owner Governance supplement remains
  appended for the Owner role.
- Owner-initiated conversations also resolve role metadata and instructions
  from PostgreSQL.
- The role's LLM model/provider continues to be resolved by the Stage 3
  `Role -> Model -> Provider` assignment. No role-specific provider path was
  added.
- The orchestrator now obtains the tool list from the role's enabled connector
  assignments. Only assigned connectors with registered trusted handlers are
  offered and dispatched. `search_user_context` and `governance_execute` keep
  their dedicated runtime paths; other registered connectors use the common
  handler dispatch path.
- If a role has no assigned connectors, the model receives a normal chat
  request without tools. Connector lookup failures fail closed.

## Authority boundary

`ai_roles.permissions` is loaded as role metadata but is not yet the final
Governance authorization engine. Governance Policy and Organization graphs
remain authoritative. A connector assignment does not grant Governance
permission. Dynamic Governance participant/permission integration is Stage 7.

A new role can be added as data without adding a Go role switch. It still needs
an active model assignment to answer through the configured LLM. It may be
assigned existing connectors through the catalog. A genuinely new connector
still requires a trusted server-side handler; PostgreSQL cannot introduce
executable code.

## Compatibility

- Database-free/test construction retains the existing embedded-prompt and
  built-in role fallback path.
- Existing five system roles and their current prompt content are seeded by
  Stage 2 and remain usable.
- No new SQL migration or Go dependency is required in this stage.

## Apply and verify

Apply from the repository root:

```powershell
git -c core.whitespace=cr-at-eol apply sisflow-stage5-dynamic-runtime.patch
git diff --check
go test ./internal/ai ./internal/httpapi ./cmd/server
go test ./...
```

The patch was checked for whitespace and generated against the Stage 4 source
baseline. Go tests could not be run in the patch-generation environment because
that environment only has Go 1.23.2, the project requires Go 1.26.0, and the
Go toolchain/dependency download endpoint was unavailable. Run the commands
above in the project's Go 1.26.0 Windows environment before proceeding.
