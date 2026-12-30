# Stage 6.9 — Current Governance command coverage review

**Date:** 2026-12-30  
**Repository:** `ewwg/sisflow-learning-module`  
**Reviewed commit:** `7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b`  
**Scope:** source-only review of Governance command catalogue, AI tool dispatch, HTTP handlers, GraphStore enforcement, and workers.

## 1. Result

The reviewed source confirms Registry-backed enforcement for the implemented process, assignment, analysis, and interaction operations.

The Stage 6.8 inventory contains 33 commands. Recounting its table gives:
- 4 independently invocable interaction commands with Registry runtime paths;
- 1 internal Workflow transition (`process.complete`), not an independent Registry request;
- 28 other commands with no independent Registry-enforced Governance runtime binding found in the reviewed source.

**Documentation discrepancy:** Stage 6.8 says 27 commands remain after excluding the four interaction commands and `process.complete`; its own table yields 28. This is a count discrepancy, not evidence of another runtime defect.

“No runtime binding found” is limited to the reviewed source paths and commit. It does not assert that no related functionality exists elsewhere.

## 2. Confirmed Registry-enforced runtime operations

| Operation / family | Runtime entry point | Enforcement boundary |
|---|---|---|
| `workflow.start` | HTTP process POST; AI `start_process` / `delegate_task` | `StartProcessWithAuthority`, before process creation |
| `workflow.advance` | HTTP process advance; AI `advance_process` | `AdvanceProcessWithAuthority`, before transition mutation |
| `analysis.decide` | AI `decide_analysis` | `DecideAnalysis`, before decision/transition persistence |
| `process.policy.reauthorize` | AI `reauthorize_process_policy` | `ReauthorizeProcessPolicy`, before changing the process Policy pin |
| `directive.issue` | AI `create_directive`; HTTP directives POST | `CreateDirective` → `loadAuthorizedProcessTx` |
| `assignment.create` | AI `create_assignment`; HTTP assignments POST | `CreateAssignmentWithExecution` → `loadAuthorizedProcessTx` |
| Assignment lifecycle | AI and HTTP: `assignment.acknowledge`, `assignment.start`, `assignment.report_blocked`, `assignment.request_clarification`, `assignment.resolve_blocker`, `assignment.resolve_clarification`, `assignment.submit_result`, `assignment.review_result`, `assignment.retry_execution`, `assignment.retry_review`, `assignment.schedule.create` | Pinned-process Registry authorization in GraphStore methods |
| `assignment.read` | AI assignment read; HTTP assignment list | `ListAssignmentsForParticipant` issues a Registry request |
| `process.read`, `process.events.read` | AI `read_process` / `read_process_events` | `authorizeProcessRead` against process-pinned Policy |
| `governance.message.send` | AI `send_message`; interaction worker reply | Registry-backed interaction authorization |
| `governance.request.send` | AI `send_request` | Before interaction insert and dispatch enqueue |
| `governance.recommendation.send` | AI `send_recommendation` | Before interaction insert and dispatch enqueue |
| `governance.consultation.open` | AI `open_consultation` | Before interaction insert and dispatch enqueue |
| `governance.report.submit` | AI `submit_report`, request decline, worker reply | Registry-backed interaction authorization |
| `governance.request.close` | AI `close_request` | Registry-backed interaction authorization |
| `governance.interactions.read` | AI interaction list/read | Before returning interaction data |
| `governance.request.deadline_escalate` | Deadline worker | Dedicated service principal and pinned graphs; before request escalation mutation |

The four Stage 6.8 interaction commands are runtime-bound even though their descriptor metadata defaults to `contract_only`. Runtime coverage must be established from the call path and protected persistence boundary, not from `ExecutionState` alone.

## 3. Commands with no independent Registry-enforced runtime binding found

| Area | Command | Finding |
|---|---|---|
| Administrative apparatus | `administrative_apparatus.appointments.manage` | No runtime binding found |
| Administrative apparatus | `administrative_apparatus.records.manage` | No runtime binding found |
| Administrative apparatus | `administrative_apparatus.reports.prepare` | No runtime binding found |
| Cross-department governance | `department.decision.override` | No runtime binding found |
| Cross-department governance | `governance.role.command` | Not exposed by the reviewed `governance_execute` schema/dispatcher |
| Intervention | `intervention.propose` | `InterventionManager.Propose` is a separate `ai_interventions` subsystem; it does not issue this Governance Registry operation |
| Process lifecycle | `process.escalate` | No process-escalation binding; deadline worker uses distinct `governance.request.deadline_escalate` |
| Methodology | `methodology.department.organize` | Explicitly marked contract-only pending a dedicated handler |
| Methodology | `methodology.standard.set` | Same |
| Methodology | `methodology.program.review` | Same |
| Methodology | `methodology.material.review` | Same |
| Methodology | `methodology.executor.assign` | Same |
| Methodology | `methodology.change.propose` | Same |
| Methodology | `methodology.department.override` | Same |
| Profile block | `profile_block.domain.coordinate` | No runtime binding found |
| Regime control | `regime_control.code.approve` | No runtime binding found |
| Regime control | `regime_control.code.propose` | No runtime binding found |
| Regime control | `regime_control.decision.override` | No runtime binding found |
| Regime control | `regime_control.explanation.request` | No runtime binding found |
| Regime control | `regime_control.information.request` | No runtime binding found |
| Regime control | `regime_control.inspection.conduct` | No runtime binding found |
| Regime control | `regime_control.report.submit` | No runtime binding; distinct from `governance.report.submit` |
| Regime control | `regime_control.restriction.apply` | No runtime binding found |
| Regime control | `regime_control.sanction.issue` | No runtime binding found |
| Regime control | `regime_control.sanction.modify` | No runtime binding found |
| Regime control | `regime_control.violation.escalate` | No runtime binding found |
| Regime control | `regime_control.violation.record` | No runtime binding found |
| Regime control | `regime_control.violation.review` | No runtime binding found |

Do not add dummy handlers or synthetic audit rows. Each command needs a real business contract, trusted actor/resource resolution, exact Registry mapping, protected mutation boundary, and isolated PostgreSQL tests.

## 4. Internal transition: `process.complete`

`process.complete` is an internal Workflow transition in assignment approval. The reviewed implementation does not issue a separate Registry request for it. The externally invoked authorization boundary is `assignment.review_result`. Do not count `process.complete` as an independent command or add a synthetic audit event.

## 5. Additional bounded follow-ups

### 5.1 HTTP Dispatch status read

`GET /api/v1/governance/assignments/{id}/dispatch` calls `Dispatch.GetStatus`; no Registry authorization call is visible in that handler path. Define the trusted actor and resource binding, then add allowed/denied/indeterminate PostgreSQL tests. Do not trust a client-supplied actor ID.

### 5.2 Request lifecycle worker

The deadline escalation mutation is Registry-authorized. `markRequestInProgress` is a separate lifecycle mutation; this review did not establish a separate Registry operation for it. Decide whether it is covered by the authorized reply operation or needs a dedicated worker operation/principal. Do not silently reuse `governance.report.submit` for a different action.

### 5.3 Stage 7 and Learning Resources

Stage 7 (AI roles and conversations) is a separate acceptance track. Its authorizer, constraint register and PostgreSQL E2E exist, but endpoint integration and legacy parity are not accepted by this Governance-only review. Course/module/lesson/exercise authorization is outside Stage 7 and remains a later stage.

## 6. Execution order

1. Close the Dispatch status read boundary with trusted actor/resource binding and PostgreSQL E2E.
2. Decide and document the `markRequestInProgress` authorization boundary.
3. Complete Stage 7 endpoint-by-endpoint acceptance and legacy parity.
4. Define real business contracts for Methodology, Regime & Control, Administrative Apparatus, Profile Block and Owner overrides before implementing handlers.
5. Decide whether the separate Intervention subsystem should be bound to a Governance Registry operation or remain outside Governance command authorization.
6. Design Learning Resource Authorization separately.
7. Run the current read-only DB audit and full uncached Go suite after each implementation stage.

## 7. Historical integrity

This is a source-only review. It does not update, delete, re-pin or repair historical Policy Graphs, Rule Sets, Governance processes, interactions, decisions, parity observations or audit events. Future fixes should target current source and new isolated fixtures.

## 8. Source references

All references are pinned to `7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b`.

- [Command catalogue](https://github.com/ewwg/sisflow-learning-module/blob/7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b/internal/governance/registry.go)
- [AI Governance dispatch and operation mapping](https://github.com/ewwg/sisflow-learning-module/blob/7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b/internal/ai/governance_tools.go)
- [HTTP Governance handlers](https://github.com/ewwg/sisflow-learning-module/blob/7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b/internal/httpapi/governance_handler.go)
- [Registry enforcement and audit persistence](https://github.com/ewwg/sisflow-learning-module/blob/7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b/internal/governance/store.go)
- [Assignment and directive authorization](https://github.com/ewwg/sisflow-learning-module/blob/7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b/internal/governance/assignments.go)
- [Workflow start and Policy reauthorization](https://github.com/ewwg/sisflow-learning-module/blob/7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b/internal/governance/authority_store.go)
- [Analysis decision authorization](https://github.com/ewwg/sisflow-learning-module/blob/7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b/internal/governance/analysis_decision.go)
- [Deadline worker authorization](https://github.com/ewwg/sisflow-learning-module/blob/7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b/internal/ai/governance_interaction_requests.go)
- [Intervention subsystem](https://github.com/ewwg/sisflow-learning-module/blob/7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b/internal/ai/intervention_manager.go)
- [Stage 7 scope](https://github.com/ewwg/sisflow-learning-module/blob/7fbc371e5e9ad1a4f12fecba6d93ef0e0db8953b/docs/authorization/STAGE-7-USER-OPERATION-AUTHORIZATION.md)
