-- READ ONLY: Governance Authorization Stage 6.5.1 acceptance audit.
-- Run after Stage 6.5 migration and after exercising the listed Governance paths.
-- This audit does not change policy, permissions, observations, or Enforcement.
BEGIN TRANSACTION READ ONLY;

-- 1. Observed outcomes per operation and legacy gate.
SELECT operation,
       legacy_gate,
       parity_status,
       legacy_outcome,
       COALESCE(registry_outcome, '<none>') AS registry_outcome,
       count(*) AS observations,
       min(created_at) AS first_seen,
       max(created_at) AS last_seen
FROM public.governance_authorization_parity_observations
GROUP BY operation, legacy_gate, parity_status, legacy_outcome, registry_outcome
ORDER BY operation, legacy_gate, parity_status, legacy_outcome, registry_outcome;

-- 2. All non-matching, failed, or explicitly non-comparable observations.
SELECT id, request_id, operation, actor_id, process_id, resource, target_id,
       workflow_graph_id, workflow_graph_version,
       organization_graph_id, organization_version,
       source_policy_graph_id, source_policy_version,
       legacy_outcome, legacy_gate, registry_outcome,
       registry_policy_id, registry_policy_version,
       registry_rule_set_id, registry_rule_set_version,
       registry_audit_id, parity_status, registry_error, details, created_at
FROM public.governance_authorization_parity_observations
WHERE parity_status <> 'match'
ORDER BY created_at DESC, id DESC;

-- 3. Comparable decisions must have a Registry audit row, and its correlation
-- id must equal the parity request id. not_comparable rows are excluded.
SELECT p.id AS parity_id, p.request_id, p.operation, p.parity_status,
       p.registry_audit_id,
       a.correlation_id AS audit_correlation_id,
       CASE
         WHEN p.registry_audit_id IS NULL THEN 'missing_registry_audit_id'
         WHEN a.id IS NULL THEN 'registry_audit_row_missing'
         WHEN a.correlation_id IS DISTINCT FROM p.request_id THEN 'correlation_mismatch'
         ELSE 'ok'
       END AS integrity_status
FROM public.governance_authorization_parity_observations p
LEFT JOIN public.policy_authorization_decisions a ON a.id = p.registry_audit_id
WHERE p.parity_status <> 'not_comparable'
  AND (p.registry_audit_id IS NULL OR a.id IS NULL OR a.correlation_id IS DISTINCT FROM p.request_id)
ORDER BY p.created_at DESC, p.id DESC;

-- 4. Request IDs should identify one parity observation. Any rows returned
-- indicate duplicate persistence or accidental request-id reuse.
SELECT request_id, count(*) AS observations,
       array_agg(id ORDER BY id) AS parity_ids,
       array_agg(operation ORDER BY id) AS operations
FROM public.governance_authorization_parity_observations
GROUP BY request_id
HAVING count(*) > 1
ORDER BY count(*) DESC, request_id;

-- 5. Lifecycle coverage matrix. A zero means the corresponding path has not
-- produced an observation in the database; it is not evidence of a pass.
WITH expected(operation, lifecycle_area, coverage_kind) AS (
    VALUES
      ('workflow.start', 'process lifecycle', 'authority start'),
      ('workflow.advance', 'process lifecycle', 'normal and dispatch transition'),
      ('process.policy.reauthorize', 'process lifecycle', 'policy pin change'),
      ('analysis.decide', 'owner decision', 'approve and reject branches'),
      ('directive.issue', 'directive', 'issue directive'),
      ('assignment.create', 'assignment', 'create assignment'),
      ('assignment.acknowledge', 'assignment', 'participant acknowledgement'),
      ('assignment.start', 'assignment', 'participant start'),
      ('assignment.report_blocked', 'assignment execution', 'report blocker'),
      ('assignment.request_clarification', 'assignment execution', 'request clarification'),
      ('assignment.resolve_blocker', 'assignment execution', 'resolve blocker'),
      ('assignment.resolve_clarification', 'assignment execution', 'resolve clarification'),
      ('assignment.submit_result', 'assignment execution', 'submit result'),
      ('assignment.review_result', 'assignment review', 'approve or return result'),
      ('assignment.retry_execution', 'assignment retry', 'retry failed execution'),
      ('assignment.retry_review', 'assignment retry', 'retry failed review handoff'),
      ('process.read', 'process read', 'read process'),
      ('process.events.read', 'process read', 'read process events')
), observed AS (
    SELECT operation,
           count(*) AS total,
           count(*) FILTER (WHERE parity_status='match') AS matches,
           count(*) FILTER (WHERE parity_status='mismatch') AS mismatches,
           count(*) FILTER (WHERE parity_status='evaluation_error') AS evaluation_errors,
           count(*) FILTER (WHERE parity_status='not_comparable') AS not_comparable
    FROM public.governance_authorization_parity_observations
    GROUP BY operation
)
SELECT e.operation, e.lifecycle_area, e.coverage_kind,
       COALESCE(o.total, 0) AS total,
       COALESCE(o.matches, 0) AS matches,
       COALESCE(o.mismatches, 0) AS mismatches,
       COALESCE(o.evaluation_errors, 0) AS evaluation_errors,
       COALESCE(o.not_comparable, 0) AS not_comparable,
       CASE WHEN COALESCE(o.total,0)=0 THEN 'not_exercised'
            WHEN COALESCE(o.mismatches,0)>0 THEN 'mismatch'
            WHEN COALESCE(o.evaluation_errors,0)>0 THEN 'evaluation_error'
            WHEN COALESCE(o.not_comparable,0)>0 THEN 'review_not_comparable'
            ELSE 'observed_match_only' END AS coverage_status
FROM expected e
LEFT JOIN observed o USING (operation)
ORDER BY e.lifecycle_area, e.operation;

-- 6. Owner decision branch evidence. Attributes are diagnostic input only;
-- this does not assert that a business decision was valid or completed.
SELECT details #>> '{attributes,approved}' AS approved,
       parity_status, legacy_outcome,
       COALESCE(registry_outcome, '<none>') AS registry_outcome,
       count(*) AS observations,
       count(*) FILTER (WHERE registry_audit_id IS NOT NULL) AS with_registry_audit
FROM public.governance_authorization_parity_observations
WHERE operation='analysis.decide'
GROUP BY details #>> '{attributes,approved}', parity_status, legacy_outcome, registry_outcome
ORDER BY approved, parity_status;

-- 7. Summary by operation. not_comparable is deliberately not counted as a
-- match; it requires a documented scope decision or an additional adapter.
SELECT operation,
       count(*) AS total,
       count(*) FILTER (WHERE parity_status='match') AS matches,
       count(*) FILTER (WHERE parity_status='mismatch') AS mismatches,
       count(*) FILTER (WHERE parity_status='evaluation_error') AS evaluation_errors,
       count(*) FILTER (WHERE parity_status='not_comparable') AS not_comparable,
       count(*) FILTER (WHERE parity_status <> 'not_comparable' AND registry_audit_id IS NULL) AS missing_registry_audit
FROM public.governance_authorization_parity_observations
GROUP BY operation
ORDER BY operation;

ROLLBACK;
