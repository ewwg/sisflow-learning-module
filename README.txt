Universal Governance AI Executor

This change replaces per-AI-participant executor registrations with one default
AI executor. Dispatch discovers eligible AI recipients from the Organization
Graph pinned to queued assignments. It does not discover or auto-execute human
participants; the explicit `sissy` Learning Runtime executor remains unchanged.

For each assignment the universal executor:
1. Loads the process and its pinned Organization Graph.
2. For AI participants, automatically acknowledges and starts the assignment
   through the pinned Governance Policy; denied operations remain queued. The
pinned Policy Graph must allow `assignment.acknowledge`, `assignment.start`,
and `assignment.submit_result` for the AI role.
3. Resolves the assigned participant's single active AI role.
4. Loads that role from the PostgreSQL AI Role Catalog.
5. Uses the role description as its system instructions.
6. Calls ChatWithModelForRole, which resolves role -> model -> provider.
7. Returns JSON to Dispatch for Governance submission/review.

No role IDs are hardcoded in the executor. A newly configured role can use the
same path once the participant, active role assignment, AI role catalog entry,
model assignment and Governance permissions are configured.

Install from repository root:
  powershell -ExecutionPolicy Bypass -File .\scripts\install_universal_governance_ai_executor.ps1

The installer is included in this archive. Copy the four Go source/test files
and the installer into the repository preserving their paths, then run it from
the repository root. The installer backs up main.go and dispatch.go before
writing. It refuses to modify files if expected source anchors are not unique.

After installation:
  gofmt -w cmd/server/governance_ai_executor*.go internal/governance/dispatch_dynamic*.go internal/governance/dispatch.go cmd/server/main.go
  go test ./internal/governance ./internal/ai ./internal/httpapi ./cmd/server

Note: this environment could not push a branch to GitHub (integration returned
HTTP 403). The archive is a local installation deliverable; it is not committed
or merged into the repository. Tests have not been run against the full repo.
