# Stage 6.8 — PostgreSQL audit result (2026-12-26)

**Evidence:** user-supplied `sql-result(37).csv`, produced by the read-only
`sisflow-stage68-postgres-e2e-acceptance-readonly-v1.sql` audit.

**Scope:** record the refreshed database evidence for the four
interdepartmental interaction commands exercised by the Stage 6.8 PostgreSQL
E2E tests. This is an additive audit note. It does not modify historical
processes, decisions, parity observations, policy pins, or audit rows.

## 1. Published policy and normalized registry state

The audit reports the currently published policy document and graph selection:

- Policy: `sisflow-governance-access` v5, status `published`;
- Rule Set: `sisflow-governance-access.default` v5;
- Policy Graph: `sisflow-ai-governance-policy` v19;
- normalized rules: 239;
- expected override relations: 80; actual: 80;
- missing, unexpected, cross-operation, and same-effect relation discrepancies: 0.

The audit also shows older Policy Graph versions 15–18 and their Rule Sets as
retired. Historical process pins remain visible in the export and are not
changed by this note.

## 2. Refreshed command coverage

The four interaction commands now have `OBSERVED` coverage in the refreshed
`policy_authorization_decisions` aggregate:

| Operation | Audit rows | Allowed | Not allowed | Indeterminate | Coverage |
|---|---:|---:|---:|---:|---|
| `governance.message.send` | 3 | 2 | 1 | 0 | OBSERVED |
| `governance.request.send` | 1 | 1 | 0 | 0 | OBSERVED |
| `governance.recommendation.send` | 1 | 1 | 0 | 0 | OBSERVED |
| `governance.consultation.open` | 1 | 1 | 0 | 0 | OBSERVED |
| **Total** | **6** | **5** | **1** | **0** | **OBSERVED** |

These are persisted Registry decision counts, not a count of successful
business mutations. The `not_allowed` result for `governance.message.send` is
retained as authorization evidence and must not be reclassified as an allowed
execution.

## 3. Parity observations and correlation

The refreshed parity section contains one corresponding observation for each
of the four commands:

| Operation | Parity observation ID | Registry audit ID | Parity status | Registry outcome |
|---|---:|---:|---|---|
| `governance.request.send` | 188 | 313 | `not_comparable` | `allowed` |
| `governance.recommendation.send` | 189 | 314 | `not_comparable` | `allowed` |
| `governance.consultation.open` | 190 | 315 | `not_comparable` | `allowed` |
| `governance.message.send` | 192 | 317 | `not_comparable` | `allowed` |

The observations carry Registry audit references and the audit export reports
matching correlation identifiers for these rows. Their `not_comparable` status
means the legacy side did not provide a comparable outcome; it is **not** a
`match` and must not be reported as parity success. Registry authorization
outcomes are independently recorded as `allowed` in these four observations.

The aggregate for `governance.message.send` contains three Registry audit rows,
while this parity listing contains one corresponding observation. Do not infer
that every aggregate audit row has a parity observation from this summary.

## 4. Integrity controls

The audit reports these append-only / immutable triggers as `ENABLED`:

- `governance_authorization_parity_observations.trg_governance_authorization_parity_append_only`;
- `governance_policy_registry_pins.trg_governance_policy_registry_pins_immutable`;
- `policy_authorization_decisions.trg_policy_authorization_decisions_immutable`.

No historical row is to be updated or repaired as part of Stage 6.8.

## 5. Stage 6.8 disposition

The four interaction commands must no longer be classified as `NOT_EXERCISED`.
Their refreshed status is `OBSERVED`, with Registry decision evidence and
corresponding parity observations. The parity status remains `not_comparable`,
so this result confirms Registry execution/audit coverage, not legacy-versus-
Registry parity equivalence.

The remaining command inventory and the bounded source-review conclusions in
the Stage 6.8 coverage document are not changed by this audit result. The
separate deferred `local-user / assignment.create` missing-subject-role-facts
defect remains out of scope. Do not rewrite historical requests, decisions,
parity observations, process pins, or audit records.
