# SisFlow — Stage 6.6 diagnostic findings (TEST database)

**Patch target:** repository commit `9d25df5be0a26079ec176348003dc7110b68a97d` plus the already-applied Stage 6.5 Shadow Parity, Resolver hardening, Stage 6.5.4 negative E2E, and Stage 6.6.0 audit package.
**Database evidence:** user-supplied `sql-result(22).csv`, explicitly identified as TEST database output.
**Source snapshot for the permission call-site inventory:** uploaded archive `sisflow-learning-module-v2-20261224-234237.zip` (no Git metadata). Verify these exact call sites against the current local tree before any removal.
**Scope:** diagnostic only; no runtime behavior, process pin, policy document, or role permission was changed.

## 1. Corrected interpretation of Shadow Parity

The TEST database contains 44 parity observations:

- 42 observations have a Registry Audit ID;
- all 42 referenced audit rows exist and have matching correlation IDs;
- 0 dangling audit references;
- 0 correlation mismatches;
- 0 parity mismatches;
- 0 `not_comparable` observations;
- 2 historical `evaluation_error` observations.

The two historical errors are:

1. `assignment.create`, 2026-12-25 14:38:04 — collection resource `assignment.*` was incorrectly treated as a UUID;
2. `process.policy.reauthorize`, 2026-12-25 14:37:57 — exact historical pin Graph v16 → Registry Rule Set v2 was not resolvable while the document had been retired.

The same TEST database later records successful correlated `match` observations for both operations at approximately 15:08. Therefore these two incidents are **historical and superseded by later successful observations**. They remain immutable evidence and are not deleted or rewritten.

The prior readiness SQL aggregated all historical errors into the current readiness field. This made both operations remain `blocker` after successful retests. The revised SQL separates:

- historical counts (`historical_evaluation_errors`, etc.);
- the latest observation per operation (`latest_parity_status`, latest audit ID and error);
- a history disposition indicating whether a later correlated match superseded the incident.

For this database, `assignment.create` and `process.policy.reauthorize` should now report `latest_observation_match`, while retaining one historical evaluation error each.

## 2. Rule Set v2 ordering defect — confirmed source cause

The source migration `db/migrations/20261224_01_governance_process_access_fact.sql` creates Rule Set v2 with an INSERT into `policy_registry_rules` that omits the `rule_order` column. The schema default introduced by `20261219_04_policy_registry_runtime.sql` is `DEFAULT 0`; consequently all 179 v2 rules received `rule_order=0`.

The evaluator orders normalized rules by:

`priority DESC, rule_order ASC, rule_id ASC`.

With all v2 `rule_order` values equal to zero, equal-priority rules are ordered by `rule_id`, not by the source Graph v16 array order. This can change the relative evaluation order for same-priority rules. The exact number of same-priority inversions is intentionally left to the new read-only diagnostic SQL, which compares source order with the actual runtime comparator against the target TEST database.

Rule Set v3 corrects the projection: the migration `20261225_01_governance_policy_registry_v3.sql` explicitly stores `(ordinality-1)` and verifies 179 distinct positions from 0 through 178. The supplied TEST audit confirms v3 has 179 distinct positions, while v2 has one distinct position (all zero).

The TEST database currently has **two running processes** pinned to Graph v16 → Rule Set v2. Their immutable pins must not be rewritten. Do not repair v2 in place or silently redirect those processes to v3. The next diagnostic determines whether the v2 tie-break changes actual same-priority ordering; even if it does, remediation must preserve the exact historical pin contract.

## 3. `ai_roles.permissions` — confirmed runtime use

Source inspection of the supplied project source shows that `ai_roles.permissions` is not merely descriptive metadata today.

The helper `GovernanceRuntime.requireRoleGovernancePermission` in `internal/ai/governance_tools.go` reads the JSON array directly from `public.ai_roles` and denies a command unless it appears in the role's array. Process reads are an explicit exception. This helper is called from:

- `internal/ai/governance_tools.go` — generic Governance tool command path;
- `internal/ai/governance_tools.go` — `delegateTask` preflight for `workflow.start`, `workflow.advance`, `analysis.decide`, `directive.issue`, and `assignment.create`;
- `internal/ai/governance_interaction_requests.go` — report submission when declining an interdepartmental request;
- `internal/ai/governance_interaction_worker.go` — worker reply/report path.

These are additional **deny-only role allowlists**, not standalone grants: passing the helper does not authorize an operation, because the legacy Policy/IAC path still performs its own checks. Nevertheless, they are a second normative gate and must be migrated or explicitly retained as non-normative capability metadata before Enforcement cutover.

`PostgresRoleCatalog.ResolveRole` also loads and validates the JSON array and copies it into `RoleContext.Permissions`. In the inspected source tree, no further runtime authorization use of `RoleContext.Permissions` was found beyond this population; the direct command denials occur in `requireRoleGovernancePermission`.

The supplied TEST DB lists these role permission counts:

| Role | Entries |
|---|---:|
| `owner` | 23 |
| `curator` | 13 |
| `trainer` | 13 |
| `psychologist` | 13 |
| `content_provider` | 13 |
| `administrative_apparatus_head` | 2 |
| `methodology_head` | 2 |
| `profile_block_head` | 2 |
| `regime_control_head` | 2 |
| `girlfriend` | 0 |

Do not remove these arrays or their checks in this diagnostic step. First compare each permission identifier with Registry operation coverage and verify that the Registry policy expresses the same role/subject constraints. The new SQL diagnostic emits this mapping for the TEST database.

## 4. Immediate disposition

- Shadow Parity: historical evaluation errors are superseded by later correlated matches; no current parity mismatch is shown in the supplied result.
- Rule Set v2: confirmed order-projection defect; two running TEST processes remain pinned to it. Do not mutate historical v2 or its pins.
- `ai_roles.permissions`: confirmed additional deny-only runtime gate in four call sites; not yet safe to remove.
- Enforcement: remains OFF. The source-level blockers (mutation authority, mandatory AuthorizationService boundary, uncovered HTTP/worker surfaces, role allowlist migration, transaction/race safety, rollback) remain independent of Shadow Parity success.

## 5. Next commands

Run the revised readiness audit and the additional read-only diagnostic on the TEST database:

```powershell
psql $env:SISFLOW_TEST_DATABASE_URL -v ON_ERROR_STOP=1 -f .\db\audits\20261225_06_governance_authorization_enforcement_readiness.sql
psql $env:SISFLOW_TEST_DATABASE_URL -v ON_ERROR_STOP=1 -f .\db\audits\20261225_08_governance_authorization_stage66_rule_order_and_role_permissions.sql
```

Both scripts use read-only transactions and end with `ROLLBACK`. No production database command is included.
