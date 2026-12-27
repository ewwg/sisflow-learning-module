-- Read-only acceptance audit for normalized Governance deadline worker Registry v7.
SELECT p.policy_graph_id,p.policy_graph_version,p.rule_set_id,p.rule_set_version,
       d.status AS registry_document_status,
       (SELECT count(*) FROM public.policy_registry_rules r
        WHERE r.rule_set_id=p.rule_set_id AND r.rule_set_version=p.rule_set_version) AS normalized_rule_count,
       (SELECT count(*) FROM public.policy_registry_rules r
        WHERE r.rule_set_id=p.rule_set_id AND r.rule_set_version=p.rule_set_version
          AND r.effect NOT IN ('allowed','not_allowed')) AS invalid_effect_count,
       EXISTS (SELECT 1 FROM public.policy_registry_rules r
        WHERE r.rule_set_id=p.rule_set_id AND r.rule_set_version=p.rule_set_version
          AND r.rule_id='governance-deadline-worker-can-escalate-overdue-request'
          AND r.effect='allowed'
          AND r.conditions @> '[{"path":"operation.name","operator":"equals","value":"governance.request.deadline_escalate"},{"path":"subject.role.governance-deadline-worker","operator":"equals","value":true},{"path":"resource.target.role.owner","operator":"equals","value":true}]'::jsonb) AS exact_deadline_worker_rule_present
FROM public.governance_policy_registry_pins p
JOIN public.policy_registry_rule_sets rs ON rs.rule_set_id=p.rule_set_id AND rs.version=p.rule_set_version
JOIN public.policy_registry_documents d ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
WHERE p.policy_graph_id='sisflow-ai-governance-policy' AND p.policy_graph_version=21
  AND p.rule_set_id='sisflow-governance-access.default';

-- Confirm earlier immutable pins remain unchanged.
SELECT policy_graph_id,policy_graph_version,rule_set_id,rule_set_version
FROM public.governance_policy_registry_pins
WHERE policy_graph_id='sisflow-ai-governance-policy' AND policy_graph_version IN (19,20,21)
ORDER BY policy_graph_version;
