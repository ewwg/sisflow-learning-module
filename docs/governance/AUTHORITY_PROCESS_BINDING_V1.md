# Authority Process Binding v1

## Purpose

Connect the Authority Engine to persisted governance processes without accepting an actor identity or role from client JSON. The HTTP adapter resolves the single-user deployment identity as `local-user`; this value is configured in the server route and is not request-controlled.

## Process start

`POST /api/v1/governance/processes`

Request fields:

- `workflow_id`, `workflow_version`
- `organization_graph_id`, `organization_version`
- `policy_graph_id`, `policy_version`
- optional `context`

The handler does not accept `participant_id`, `actor_id`, `role`, or `authority`. The store loads all three exact graph versions in one database transaction and requires each to be published. It resolves the server actor from the Organization Graph, evaluates `workflow.start` against the Policy Graph, then creates the process while pinning all three graph versions.

## Process advance

`POST /api/v1/governance/processes/{process_id}/advance`

Request fields:

- `command`
- optional `context_patch`

The actor is resolved again from the process's pinned Organization Graph version. Authorization uses the process's pinned Policy Graph version and a server-derived resource `workflow.{workflow_id}`. Client JSON cannot choose the actor, resource, or authorization attributes. The existing row lock and transactional workflow transition/event write remain responsible for process mutation.

## Version behavior

- A process started through this path is bound to exact Workflow, Organization and Policy versions.
- Later graph publications do not silently change a running process's definitions or authority rules.
- Retired graph versions remain readable for already-pinned processes.
- Existing processes created before this migration have no authority snapshot and are rejected by the Authority Engine advance path. They are not silently upgraded.
- Revoking a role in a newer Organization Graph version does not retroactively alter an already-running process pinned to an older version. A separate emergency revocation mechanism is not part of v1.

## Boundaries

- No graph publication endpoint is exposed here; graph lifecycle administration remains a separate authorized operation.
- The current server identity is the intentional single-user `local-user` convention.
- No Assignment executor or business command execution is introduced.
- No changes are made to CourseGraph, Learning Runtime, or course JSON.
