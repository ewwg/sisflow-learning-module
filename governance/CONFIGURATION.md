# Active Governance graph selection

The server reads active immutable Governance graph references from the
`governance` section of `config.json` (or the file selected by `CONFIG_PATH`).
The code defaults select Organization v6, Policy v13, and Workflow v4. A deployment `config.json` overrides these defaults.

```json
{
  "governance": {
    "organization": { "graph_id": "sisflow-organization", "version": 6 },
    "policy": { "graph_id": "sisflow-ai-governance-policy", "version": 13 },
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

Policy v13 adds department-scoped policy permissions for these functions. Commands remain contract-only until dedicated runtime handlers are implemented. The three newly represented department heads have no authority over one another.
