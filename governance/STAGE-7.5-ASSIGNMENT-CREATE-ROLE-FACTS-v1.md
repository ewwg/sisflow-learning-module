# Stage 7.5 — Assignment Creation Role Facts v1

Status: current runtime resolver contract confirmed; PostgreSQL E2E assertion added.

The current `governanceProcessSubjectResolver` loads the process-pinned published Organization Graph, initializes an explicit `subject.role.<role_id>=false` fact for every role defined by that graph, then sets each server-resolved active role assignment to `true`. This is the correct dynamic behavior: role facts are not hardcoded to a fixed role list, and a role added to a later Organization Graph automatically receives an explicit fact.

The `assignment.create` PostgreSQL E2E now reads the actual AuthorizationService `request_snapshot` and verifies the Owner's explicit facts for the six current operational roles: `content_provider=false`, `curator=false`, `learner=false`, `owner=true`, `psychologist=false`, `trainer=false`.

The retired `owner-superuser` / `local-user` authorization path is not restored. The current published Governance Registry release already removes the synthetic owner-superuser rules, and the active Organization Graph does not define that role. The new assertion rejects reappearance of `subject.role.owner-superuser` in this decision. No historical decision, parity observation, process pin, graph version, or audit record is rewritten.
