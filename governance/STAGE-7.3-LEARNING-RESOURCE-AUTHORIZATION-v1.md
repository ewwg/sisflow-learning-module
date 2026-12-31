# Stage 7.3 — Learning Resource Authorization v1

Status: implementation patch prepared; local Go/PostgreSQL test execution is pending the user's project environment.

## Authorization contract

Stage 7.3 reuses the existing `UserOperationAccessAuthorizer` and its single shared `policy.AuthorizationService`. It does not introduce a second evaluator, new subject identity, or a new policy version. The server-bound subject remains `participant/sissy`; the published policy and Rule Set remain pinned to `sisflow-user-operation-access@3` / `sisflow-user-operation-access.default@3`.

The existing access-constraint fact provider now accepts the additional resource types `course`, `module`, `exercise` and `material`. Migration `20261231_04_stage7_learning_resource_authorization.sql` expands the existing resource-type CHECK without changing any stored rule. Active deny and allow-only constraints continue to be selected by the exact operation and resource type, and matched against the server-resolved resource ID. The matching read-only audit is `20261231_04_stage7_learning_resource_authorization_readiness.sql`.

## HTTP enforcement points

| Route | Operation | Resource |
|---|---|---|
| `GET /api/v1/courses` | `course.read` | each active course ID; denied courses are omitted |
| `GET /api/v1/course-tree/{course}` | `course.read`, `module.read`, `exercise.read`, `material.read` | loaded course, module, exercise and content IDs |
| `GET /api/v1/learning/{course}` | `course.read`, `module.read`, `exercise.read`, `material.read` | course and current unit resources |
| `POST /api/v1/learning/{course}` | `course.progress.write`, `module.read`, `exercise.read`, `material.read` | course and current/destination unit resources |
| `GET /api/v1/learning/{course}/report` | `course.report.read` | course ID |
| `GET /api/v1/practice` | `exercise.read` | each practice exercise ID; denied exercises are omitted |
| `GET /api/v1/photos/dump` | `material.read` | each photo asset path; denied assets are omitted |
| `GET /api/v1/glossary` | `material.read` | `glossary` |
| `/media/{asset}` | `material.read` | normalized asset path |

Only an explicit `allowed` result proceeds. `not_allowed`, `indeterminate`, unknown outcomes, missing AuthorizationService, and evaluation errors do not grant access. Evaluation errors return 503; non-allowed decisions return 403 (catalog entries are filtered out individually).

## Scope boundary

The Learning State repository continues to resolve state ownership from the existing activity session. It is not rebound to `participant/sissy` in this stage because the repository's persisted `sessions.user_id` storage contract is distinct from the Organization Graph subject contract. A separate explicit storage-to-subject binding is required before adding Learning State authorization; this patch does not treat `local-user` as an authorization identity.

The practice authoring POST/PUT/DELETE routes remain an administrative content-management surface and are not authorized as learner operations; they require a separate administrative actor contract before being exposed beyond the trusted admin environment. Governance restriction lifecycle enforcement remains Stage 7.4. This stage ensures the shared access-constraint engine can evaluate course, module, exercise and material resources and that the listed HTTP routes invoke it.

## Tests added

- Resource resolver coverage for course, module, exercise and material resources.
- HTTP course-tree denial test proving fail-closed behavior.
- PostgreSQL E2E deny/baseline checks for course, module, exercise and material resources through the existing Policy Registry v3, fact provider and durable audit pipeline.
