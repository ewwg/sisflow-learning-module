# Active Governance graph selection

The server reads active immutable Governance graph references from the
`governance` section of `config.json` (or the file selected by `CONFIG_PATH`).
The code defaults select Organization v7, Policy v14, and Workflow v4. A deployment `config.json` overrides these defaults.

```json
{
  "governance": {
    "organization": { "graph_id": "sisflow-organization", "version": 7 },
    "policy": { "graph_id": "sisflow-ai-governance-policy", "version": 18 },
    "workflow": { "graph_id": "management-assignment-lifecycle", "version": 4 }
  }
}
```

`go run ./cmd/governance-bootstrap` processes only these three selected graph
versions. If a selected version is already published in PostgreSQL, the database
version is treated as authoritative and is left untouched, even if a checked-in
example differs. A matching local example is required only to create a missing
version or publish an existing draft. Unselected legacy examples are not read.

At server startup, when PostgreSQL is configured, SisFlow verifies that all
three selected graph versions exist, are published, and pass their contracts.
The server fails fast if a selected graph is missing, invalid, or not published.

New Governance processes use these configured references automatically. A
client may omit graph selectors from `POST /api/v1/governance/processes`. For
backward compatibility, selectors may be repeated, but if any supplied value
differs from the server configuration the request is rejected. Each started
process permanently pins the selected graph versions; changing `config.json`
affects only newly created processes.


## Organization Graph v5 and Methodology Department

Organization Graph v5 preserves all participants, roles, assignments, and relationships from v4 and adds a first-class optional `departments` collection. Existing Organization Graph v1 contract documents without `departments` remain valid.

The initial department registry contains only the Methodology Department because v4 did not define any department entities. Its head is the separate agent participant `methodology-head`, assigned the `methodology_head` role, delegated by Owner, and reporting directly to Owner. The department's initial membership contains only its head; additional staff are not invented.

Policy v12 adds department-scoped methodology commands for organizing the department, setting methodological standards, reviewing programs and learning materials, assigning department executors, and proposing systemic changes. Owner retains higher-priority permissions and an explicit department override command. These new methodology commands are registered as `contract_only`: policy authorization is modeled, but dedicated runtime command handlers are not implemented by this patch and must be added before these operations can execute through Governance.


## Organization Graph v6 — complete department structure

Organization Graph v6 builds on v5 and preserves the existing participants, roles, assignments, relationships, and Methodology Department. It adds the other three previously agreed peer departments: Отдел режима и контроля, Профильный блок, and Административный аппарат. Each of the four department heads reports directly to Owner. There are no intermediate management levels and no reporting or administrative authority between department heads.

The Head of Отдела режима и контроля may inspect activity throughout SisFlow, request information and explanations from any department, record violations, independently review every violation covered by the Code of Violations, and impose Code-prescribed sanctions. The sanction catalogue is defined by the Code and is not hardcoded as a closed list in the Organization Graph. The head may review, soften, replace, or cancel sanctions and apply temporary restrictions within the Code. Violations not covered by the Code are recorded and escalated to Owner; the head may propose Code changes but cannot approve them.

Policy v13 adds department-scoped policy permissions for these functions. Those department-specific commands remain contract-only until dedicated runtime handlers are implemented. Policy v14 separately adds the existing generic Governance request/report commands for peer communication; this does not create cross-department command authority.


## Policy Graph v14 — department-head communication

Policy v14 preserves all v13 permissions and adds narrowly scoped `governance.request.send` and `governance.report.submit` permissions between the four department-head roles. Each head may send a request only to another department head; the same target-role restriction applies to the response. This uses the existing append-only Governance interaction stream and does not grant authority to issue assignments, directives, sanctions, or commands over another department. The legacy `ai_roles.permissions` array is retained as inert historical metadata; it is not an authorization gate. The published Policy Graph is the sole source of operation/resource grants.

The migration `20261221_02_register_department_head_ai_roles.sql` registers the four head roles in `public.ai_roles`, keeps them non-user-facing, and supplies their Governance operating instructions from the approved department regulations. Model routing continues to use the existing dynamic role-to-model resolver and bootstrap; no role-specific runtime branches are introduced.


## Organization Graph v7 — Governance interaction scope for department heads

Organization Graph v7 preserves the complete v6 structure and adds a second active role assignment for each of the four department heads, scoped to `interaction.*`. The original department-scoped assignments remain unchanged and continue to govern department-specific authority. The additional assignments allow the heads to participate as recipients in the existing Governance interaction channel; Policy v14 still determines which sender/recipient role pairs may exchange requests and reports. This does not grant cross-department management authority or expand the department command scopes.


## Policy Graph v18 — complete Registry operation coverage

Policy v18 preserves the 179 v17 participant rules and adds Registry permissions
for assignment-list reads, self-scheduling, interaction reads, and request closure.
The Governance API does not introduce a synthetic participant or service identity
for human operators. Mutating API requests require an explicitly configured
server-trusted Governance participant; absent that identity, the API fails closed.
The `local-user` value may remain in legacy storage and audit rows, but it is not
a valid participant or authorization principal for new Governance operations.

The role-catalog `ai_roles.permissions` array is inert legacy configuration;
Governance operations are authorized by the process-pinned Policy Registry. The
AI role catalog still controls whether a role is enabled and supplies its prompts.
IAC follows the same rule: active role assignments in the selected Organization
Graph and grants/denials in the selected Policy Graph are authoritative. A new
role ID in `llm.catalog.role_assignments` is registered in the AI runtime catalog
and receives its model mapping, but it gains no Governance authority unless the
published Organization Graph defines its role/participant assignment and the
published Policy Graph contains the corresponding grants. No Go role list or
`ai_roles.permissions` allowlist is required.

New processes use Policy Graph v18 and Registry Rule Set v4. Existing process pins
and all historical graph versions remain unchanged.

## Policy Graph v22 and Registry Rule Set v8 — removal of synthetic superuser

Policy Graph v22 removes the 56 global `owner-superuser` grants. It retains the
184 participant/system rules from Policy Graph v21, including the narrow
`governance-deadline-worker` escalation permission. Registry Rule Set v8 is
derived from the published v22 graph and removes the corresponding normalized
rules while retaining all other rule definitions and their relative order.
The v21 → Rule Set v7 pin and all earlier process pins remain immutable. No
historical process, decision, event, or audit row is rewritten.

`local-user` is not an Organization participant and is no longer accepted as a
Governance authorization principal. The value may still appear in legacy
`created_by`, `user_id`, conversation, or notification storage fields; those
separate storage semantics are not changed by this authorization release.