-- READ ONLY: Governance Authorization Stage 6.5 Shadow Parity summary.
BEGIN TRANSACTION READ ONLY;
SELECT operation, parity_status, legacy_outcome, COALESCE(registry_outcome,'<none>') AS registry_outcome,
       count(*) AS observations, min(created_at) AS first_seen, max(created_at) AS last_seen
FROM public.governance_authorization_parity_observations
GROUP BY operation, parity_status, legacy_outcome, registry_outcome
ORDER BY operation, parity_status, legacy_outcome, registry_outcome;

SELECT id, request_id, operation, actor_id, process_id, resource, target_id,
       legacy_outcome, legacy_gate, registry_outcome, registry_policy_id,
       registry_policy_version, registry_rule_set_id, registry_rule_set_version,
       registry_audit_id, parity_status, registry_error, details, created_at
FROM public.governance_authorization_parity_observations
WHERE parity_status IN ('mismatch','evaluation_error','not_comparable')
ORDER BY created_at DESC, id DESC;

SELECT operation,
       count(*) AS total,
       count(*) FILTER (WHERE parity_status='match') AS matches,
       count(*) FILTER (WHERE parity_status='mismatch') AS mismatches,
       count(*) FILTER (WHERE parity_status='evaluation_error') AS evaluation_errors,
       count(*) FILTER (WHERE parity_status='not_comparable') AS not_comparable
FROM public.governance_authorization_parity_observations
GROUP BY operation ORDER BY operation;
ROLLBACK;
