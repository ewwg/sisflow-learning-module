-- SisFlow Stage 6.7/6.8 final Governance authorization acceptance audit.
-- READ ONLY. Does not update graphs, pins, processes, interactions or audit rows.
BEGIN;
SET TRANSACTION READ ONLY;

-- A. Published policy and immutable Registry pin alignment.
SELECT d.policy_id,d.version,d.status,rs.rule_set_id,rs.version AS rule_set_version,
       jsonb_array_length(d.document->'rules') AS document_rules,
       (SELECT count(*) FROM public.policy_registry_rules r WHERE r.rule_set_id=rs.rule_set_id AND r.rule_set_version=rs.version) AS normalized_rules,
       p.policy_graph_id,p.policy_graph_version
FROM public.policy_registry_documents d
JOIN public.policy_registry_rule_sets rs ON rs.policy_id=d.policy_id AND rs.policy_version=d.version
LEFT JOIN public.governance_policy_registry_pins p ON p.rule_set_id=rs.rule_set_id AND p.rule_set_version=rs.version
WHERE d.policy_id='sisflow-governance-access' AND d.version=4;

-- B. Required v18 runtime operation rules.
WITH required(rule_id,command) AS (VALUES
 ('participant-can-read-own-assignments','assignment.read'),
 ('participant-can-create-own-assignment-schedule','assignment.schedule.create'),
 ('participant-can-read-own-governance-interactions','governance.interactions.read'),
 ('participant-can-close-own-completed-governance-request','governance.request.close')
)
SELECT q.rule_id,q.command,CASE WHEN r.rule_id IS NULL THEN 'MISSING' ELSE 'PRESENT' END AS status,
       r.effect,r.priority,r.conditions
FROM required q
LEFT JOIN public.policy_registry_rules r
  ON r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=4 AND r.rule_id=q.rule_id
ORDER BY q.command;

-- C. Every registered runtime command has a trusted local-user superuser rule.
SELECT c.command,CASE WHEN r.rule_id IS NULL THEN 'MISSING' ELSE 'PRESENT' END AS status
FROM (VALUES
 ('assignment.create'),
 ('assignment.acknowledge'),
 ('assignment.start'),
 ('assignment.schedule.create'),
 ('assignment.read'),
 ('assignment.retry_execution'),
 ('assignment.retry_review'),
 ('assignment.report_blocked'),
 ('assignment.request_clarification'),
 ('assignment.submit_result'),
 ('assignment.review_result'),
 ('assignment.resolve_blocker'),
 ('assignment.resolve_clarification'),
 ('directive.issue'),
 ('governance.message.send'),
 ('governance.report.submit'),
 ('governance.request.send'),
 ('governance.recommendation.send'),
 ('governance.consultation.open'),
 ('governance.interactions.read'),
 ('governance.request.close'),
 ('governance.role.command'),
 ('intervention.propose'),
 ('process.complete'),
 ('process.escalate'),
 ('process.policy.reauthorize'),
 ('process.read'),
 ('process.events.read'),
 ('workflow.start'),
 ('workflow.advance'),
 ('analysis.decide'),
 ('methodology.department.organize'),
 ('methodology.standard.set'),
 ('methodology.program.review'),
 ('methodology.material.review'),
 ('methodology.executor.assign'),
 ('methodology.change.propose'),
 ('methodology.department.override'),
 ('regime_control.inspection.conduct'),
 ('regime_control.information.request'),
 ('regime_control.explanation.request'),
 ('regime_control.violation.record'),
 ('regime_control.violation.review'),
 ('regime_control.sanction.issue'),
 ('regime_control.sanction.modify'),
 ('regime_control.restriction.apply'),
 ('regime_control.violation.escalate'),
 ('regime_control.report.submit'),
 ('regime_control.code.propose'),
 ('regime_control.code.approve'),
 ('department.decision.override'),
 ('regime_control.decision.override'),
 ('profile_block.domain.coordinate'),
 ('administrative_apparatus.records.manage'),
 ('administrative_apparatus.appointments.manage'),
 ('administrative_apparatus.reports.prepare')
) AS c(command)
LEFT JOIN public.policy_registry_rules r
 ON r.rule_set_id='sisflow-governance-access.default' AND r.rule_set_version=4
AND r.rule_id='local-user-superuser-can-'||regexp_replace(c.command,'[^a-z0-9]+','-','g')
ORDER BY c.command;

-- D. Runtime operation observation coverage. Missing means the operation has not
-- yet been exercised in this database; mismatches and broken audit links are defects.
WITH expected(operation) AS (VALUES
 ('workflow.start'),('workflow.advance'),('analysis.decide'),('process.policy.reauthorize'),
 ('directive.issue'),('assignment.create'),('assignment.acknowledge'),('assignment.start'),
 ('assignment.report_blocked'),('assignment.request_clarification'),('assignment.resolve_blocker'),('assignment.resolve_clarification'),('assignment.submit_result'),
 ('assignment.review_result'),('assignment.retry_execution'),('assignment.retry_review'),
 ('assignment.schedule.create'),('assignment.read'),('process.read'),('process.events.read'),
 ('governance.message.send'),('governance.request.send'),('governance.request.close'),
 ('governance.report.submit'),('governance.recommendation.send'),('governance.consultation.open'),
 ('governance.interactions.read')
), observed AS (
 SELECT p.operation,count(*) AS observations,
        count(*) FILTER (WHERE p.registry_outcome='allowed') AS allowed,
        count(*) FILTER (WHERE p.registry_outcome='not_allowed') AS denied,
        count(*) FILTER (WHERE p.registry_outcome='indeterminate') AS indeterminate,
        count(*) FILTER (WHERE p.registry_audit_id IS NULL OR a.id IS NULL OR a.correlation_id IS DISTINCT FROM p.request_id) AS broken_audit_links
 FROM public.governance_authorization_parity_observations p
 LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
 WHERE NULLIF(p.registry_outcome, '') IS NOT NULL
 GROUP BY p.operation
)
SELECT e.operation,COALESCE(o.observations,0) AS observations,COALESCE(o.allowed,0) AS allowed,
       COALESCE(o.denied,0) AS denied,COALESCE(o.indeterminate,0) AS indeterminate,
       COALESCE(o.broken_audit_links,0) AS broken_audit_links,
       CASE WHEN o.operation IS NULL THEN 'NOT_EXERCISED'
            WHEN o.broken_audit_links>0 THEN 'BROKEN_AUDIT_LINK'
            WHEN o.indeterminate>0 THEN 'INDETERMINATE_REVIEW'
            WHEN o.denied>0 THEN 'DENIALS_REVIEW'
            ELSE 'OBSERVED' END AS status
FROM expected e LEFT JOIN observed o USING(operation)
ORDER BY e.operation;

-- E. No duplicate RequestIDs and no orphaned Registry audit links in observations.
SELECT count(*) FILTER (WHERE p.registry_audit_id IS NULL OR a.id IS NULL OR a.correlation_id IS DISTINCT FROM p.request_id) AS broken_links,
       (SELECT count(*) FROM (SELECT request_id FROM public.governance_authorization_parity_observations WHERE NULLIF(registry_outcome, '') IS NOT NULL GROUP BY request_id HAVING count(*)>1) d) AS duplicate_request_ids
FROM public.governance_authorization_parity_observations p
LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
WHERE NULLIF(p.registry_outcome, '') IS NOT NULL;

-- F. Active processes without a Registry pin are a hard release blocker.
SELECT p.id,p.status,p.policy_graph_id,p.policy_version
FROM public.governance_process_instances p
LEFT JOIN public.governance_policy_registry_pins pin ON pin.policy_graph_id=p.policy_graph_id AND pin.policy_graph_version=p.policy_version
WHERE p.status='running' AND pin.policy_graph_id IS NULL
ORDER BY p.created_at;

-- G. Process pin history: show counts by immutable Policy Graph/Registry Rule Set.
SELECT p.policy_graph_id,p.policy_version,COALESCE(pin.rule_set_id,'<NO_PIN>') AS rule_set_id,
       COALESCE(pin.rule_set_version,0) AS rule_set_version,count(*) AS process_count
FROM public.governance_process_instances p
LEFT JOIN public.governance_policy_registry_pins pin
  ON pin.policy_graph_id=p.policy_graph_id AND pin.policy_graph_version=p.policy_version
GROUP BY p.policy_graph_id,p.policy_version,pin.rule_set_id,pin.rule_set_version
ORDER BY p.policy_graph_id,p.policy_version;

ROLLBACK;
