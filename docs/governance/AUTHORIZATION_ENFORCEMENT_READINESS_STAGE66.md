# SisFlow — Stage 6.6.0 Enforcement Readiness Audit

**Status:** audit package prepared; execution against the user's PostgreSQL database is pending.  
**Code baseline:** `9d25df5be0a26079ec176348003dc7110b68a97d` (`ewwg/sisflow-learning-module`).  
**Local layered changes to retain:** Stage 6.5 Shadow Parity, resolver hardening (historical `retired` Rule Set documents remain loadable by exact pin; collection resource `assignment.*` is not queried as a UUID), and Stage 6.5.4 Negative Authorization PostgreSQL E2E.  
**Scope:** Governance only. This package does not change runtime authorization behavior.

## 1. Decision at the start of Stage 6.6.0

**Enforcement is NOT ready to be enabled.** Stage 6.5 has useful positive and negative E2E evidence, but the code inventory still shows multiple legacy enforcement paths and several runtime surfaces that do not yet have a proven AuthorizationService decision. Passing shadow parity for the 18 tested lifecycle operations is not proof that every Governance endpoint, tool, worker, and read path has migrated.

This stage is a read-only readiness audit. It does not switch a feature flag, change a constructor, remove PolicyEngine/IAC, edit `ai_roles.permissions`, alter process pins, or mutate policy documents.

## 2. Confirmed source-level enforcement boundaries

### 2.1 Legacy evaluators still enforce Governance mutations

The source inventory identifies direct Governance `PolicyEngine` decisions in:

- `internal/governance/store.go`: `StartProcess` and `AdvanceProcess`;
- `internal/governance/authority_store.go`: `StartProcessWithAuthority` and `ReauthorizeProcessPolicy`;
- `internal/governance/analysis_decision.go`: `DecideAnalysis`;
- `internal/governance/assignments.go`: shared assignment command path (`loadAuthorizedProcessTx` / recipient-aware branch).

IAC is also invoked on the authority, transition, analysis, and assignment paths, and on separate Governance interaction / worker paths. These remain independent normative evaluators until explicitly migrated. The generic Governance AuthorizationService currently supplies the process read shadow path; it is not yet the authoritative mutation boundary.

### 2.2 Optional IAC dependency is a bypass risk

`GraphStore.authorizeIAC` returns success when `IACAuthorizer` is nil. Production wiring may currently supply IAC, but optional dependency injection means the domain boundary itself does not guarantee authorization. Before cutover, either the unified AuthorizationService must be mandatory at every protected constructor/entry point, or the boundary must reject missing authorization dependencies. Do not silently rely on one current server constructor.

### 2.3 Role-catalog allowlist remains an independent gate

`GovernanceRuntime.requireRoleGovernancePermission` reads `ai_roles.permissions` and is called from Governance tool and worker flows. This is not the universal Registry decision. Each permission must be classified as:

- normative authorization (move to Policy Registry; it must no longer independently deny/allow after cutover); or
- technical capability / role configuration metadata (may remain, but must not be interpreted as a second normative authority).

Role presence alone must never grant access.

### 2.4 Uncovered or differently scoped runtime surfaces

The earlier HTTP/tool/worker inventory records the following as not yet proven to use AuthorizationService:

- HTTP assignment list and dispatch-status reads;
- schedule-slot creation;
- interaction list/read;
- directive creation and assignment endpoints until the exact handler-to-store call path is verified in the deployed revision;
- background interaction deadline escalation;
- the configured `OnResultSubmitted` reviewer callback and its actor binding.

The Dispatch executor's assignment actions use the assigned participant identity. Preserve this subject; do not replace it with Owner or a generic system actor. System-initiated deadline escalation requires its own narrowly scoped service principal and operation. Owner review must remain a separate decision from executor submission.

The HTTP Governance handler's local-trusted assumptions (empty participant in some creation paths and hard-coded `sissy` in participant routes) are not equivalent to a principal resolved by AuthorizationService. Confirm the trusted principal boundary before treating those handlers as cutover-ready.

### 2.5 Out of scope

`conversation_operation_permissions`, resident conversation end, and chat operation authorization are Stage 7 / separate integration work. Do not change or remove them as part of Governance Stage 6.6.

## 3. What the Stage 6.5 evidence proves — and does not prove

The latest user-supplied TEST database diagnostic (`sql-result(22).csv`) reports 44 observations, 42 correlated Registry audit rows, zero correlation mismatches, zero parity mismatches, zero `not_comparable`, and two historical evaluation errors. Both errors are the known Resolver defects and both have later successful correlated `match` observations. The revised readiness query therefore bases current operation readiness on the latest observation while retaining immutable historical incident counts. See `AUTHORIZATION_ENFORCEMENT_DIAGNOSTIC_FINDINGS_STAGE66.md`.

Interpretation:

- Historical observations remain immutable and must not be deleted to make the current report green.
- The 18-operation lifecycle E2E proves those concrete paths in the test fixture; it does not prove every registered operation or every HTTP/tool/worker surface.
- `policy_authorization_decisions` rows show that Registry evaluated and audited a request; they do not prove that the Registry result controlled the mutation.
- A parity match is meaningful only for the authorization outcome. It does not assert that a later business invariant or lifecycle transition succeeded.
- `not_comparable` is not a pass.

## 4. Read-only database audit

Run `20261225_06_governance_authorization_enforcement_readiness.sql` against the same PostgreSQL database used by the E2E tests. The script starts a read-only transaction and rolls it back. It reports:

1. required table/column presence;
2. Governance Registry documents and normalized Rule Set counts/order;
3. every persisted process's immutable Policy Graph-to-Rule Set pin;
4. pin-to-document and pin-to-normalized-rule integrity;
5. coverage for the 18 Stage 6.5 lifecycle operations;
6. historical parity mismatches, evaluation errors, and not-comparable rows;
7. Registry decision audit coverage by caller/operation/outcome;
8. parity-to-Registry audit correlation integrity and duplicate request IDs;
9. IAC audit table presence;
10. `ai_roles` catalog schema;
11. append-only trigger definitions.

A missing observation is `no_runtime_evidence`, not a pass. A historical `retired` policy document is valid for an existing process only when its exact immutable pin resolves to the corresponding Rule Set. Do not require all historical documents to remain `published`.

## 5. Hard blockers before Stage 6.6 Enforcement Migration

All of the following must be closed and evidenced before any cutover:

- **B1 — Mutation authority:** every live Governance mutation uses AuthorizationService as the authoritative decision; no legacy PolicyEngine/IAC decision remains as a second normative gate.
- **B2 — Mandatory dependency:** no production constructor/handler can silently proceed when AuthorizationService is absent. The optional IAC nil-success behavior is removed or rendered unreachable by a mandatory shared boundary.
- **B3 — Surface coverage:** HTTP, AI tools, assignment lifecycle, interaction list/read/write, Dispatch callbacks, and workers have explicit subject, operation, persisted resource, target and server-fact mappings. Catalog-only operations are explicitly identified as non-live.
- **B4 — System identities:** Dispatch executor, reviewer callback, deadline escalation and other background actions use explicit and auditable principals. No human impersonation.
- **B5 — Role metadata:** every `ai_roles.permissions` entry is classified and normative permissions are moved to Registry. Remaining metadata cannot independently authorize or veto a normative action.
- **B6 — Pin completeness:** every existing process pin resolves exactly to a Rule Set and its Registry document (`published` for active publication or `retired` for historical pins); no fallback to latest for existing processes.
- **B7 — Runtime coverage:** all implemented operations have positive, negative, and indeterminate/fail-closed E2E coverage as applicable. Read/list surfaces and system paths are not omitted.
- **B8 — Atomicity/race safety:** mutation authorization is bound to the same persisted resource, target and version that the transaction mutates; stale check-then-write gaps are closed by transaction-aware locking/revalidation.
- **B9 — Audit:** every successful decision is durably audited with correlation ID, exact Rule Set pin, trusted facts/provenance; audit failure blocks the action. Append-only protections remain effective.
- **B10 — Rollback:** a tested, explicit rollback procedure exists that does not re-enable a bypass or permit mixed legacy/Registry authorities.

## 6. Stage 6.6 sequence after audit

1. **6.6.0 Readiness audit (this package):** source findings + read-only database evidence. No behavior changes.
2. **6.6.1 Close gaps:** resolve uncovered surfaces, principals, resource/fact mappings, constructor requirements, and transactional boundaries.
3. **6.6.2 Enforcement adapter:** introduce one mandatory Governance authorization boundary, initially for one narrow operation family, with explicit fail-closed behavior.
4. **6.6.3 Operation-family cutover:** move operations in controlled groups; Registry becomes authoritative; legacy evaluation may remain only as non-blocking shadow observation, never as a second gate.
5. **6.6.4 Legacy removal:** remove obsolete normative PolicyEngine/IAC and role-allowlist checks only after operation parity and tests; preserve business validation and lifecycle invariants.
6. **6.6.5 Full PostgreSQL acceptance:** verify all live surfaces, negative paths, audit integrity, pins, and rollback.

Do not combine all families into one flag flip. Preserve process-pinned Rule Set versions and keep conversation authorization outside this cutover.

## 7. Acceptance rule for this stage

Stage 6.6.0 is accepted only after the user supplies the full output of the read-only SQL audit and the source-level blockers are either closed or explicitly accepted as remaining blockers. A clean database report alone cannot override source-level legacy enforcement findings.

**Current disposition:** Stage 6.5.4 negative E2E — PASS (user-reported). TEST database Shadow Parity: 44 observations, 42 correlated Registry audits, no mismatch/not-comparable; two historical Resolver errors superseded by later correlated matches. Rule Set v2 ordering defect and `ai_roles.permissions` allowlist remain under investigation. Stage 6.6.0 readiness audit is being refined; source-level cutover blockers remain. **Enforcement remains OFF.**
