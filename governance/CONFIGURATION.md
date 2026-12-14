# Active Governance graph selection

The server reads active immutable Governance graph references from the
`governance` section of `config.json` (or the file selected by `CONFIG_PATH`).
The defaults select Organization v3, Policy v3, and Workflow v3.

```json
{
  "governance": {
    "organization": { "graph_id": "sisflow-organization", "version": 3 },
    "policy": { "graph_id": "sisflow-ai-governance-policy", "version": 3 },
    "workflow": { "graph_id": "management-assignment-lifecycle", "version": 3 }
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
