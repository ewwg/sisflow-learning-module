-- SisFlow Stage 6 final read-only acceptance audit.
-- Run against the same isolated PostgreSQL database used by the Stage 6 E2E suite.
-- This script does not mutate data, policy documents, pins, processes, or audit rows.
\set ON_ERROR_STOP on
BEGIN;
SET TRANSACTION READ ONLY;
SET LOCAL statement_timeout = '60s';

-- 1. Identify the exact database/session. Keep this output with the acceptance evidence.
SELECT current_database() AS database_name,
       current_user AS current_user,
       session_user AS session_user,
       inet_server_addr()::text AS server_address,
       inet_server_port() AS server_port,
       current_setting('transaction_read_only') AS transaction_read_only;

-- 2. Current published Governance Registry document and normalized Rule Set.
SELECT d.policy_id, d.version AS policy_version, d.status AS document_status,
       rs.rule_set_id, rs.version AS rule_set_version,
       rs.decision_type_id, rs.scope,
       count(DISTINCT r.rule_id) AS normalized_rule_count,
       count(DISTINCT r.rule_order) AS distinct_rule_order_count,
       min(r.rule_order) AS min_rule_order,
       max(r.rule_order) AS max_rule_order
FROM public.policy_registry_documents d
LEFT JOIN public.policy_registry_rule_sets rs
  ON rs.policy_id=d.policy_id AND rs.policy_version=d.version
LEFT JOIN public.policy_registry_rules r
  ON r.rule_set_id=rs.rule_set_id AND r.rule_set_version=rs.version
WHERE d.policy_id='sisflow-governance-access'
GROUP BY d.policy_id,d.version,d.status,rs.rule_set_id,rs.version,rs.decision_type_id,rs.scope
ORDER BY d.version DESC,rs.version DESC;

-- 3. Every persisted process must resolve through its exact immutable Policy Graph pin.
SELECT p.id AS process_id, p.status AS process_status,
       p.policy_graph_id, p.policy_version,
       pin.rule_set_id, pin.rule_set_version,
       rs.policy_id, rs.policy_version AS registry_policy_version,
       d.status AS registry_document_status,
       CASE
         WHEN pin.policy_graph_id IS NULL THEN 'missing_pin'
         WHEN rs.rule_set_id IS NULL THEN 'missing_rule_set'
         WHEN d.policy_id IS NULL THEN 'missing_policy_document'
         WHEN d.status NOT IN ('published','retired') THEN 'invalid_document_status'
         WHEN rs.policy_id <> 'sisflow-governance-access'
           OR rs.decision_type_id <> 'governance.action'
           OR rs.scope <> 'governance' THEN 'unexpected_rule_set_contract'
         ELSE 'valid'
       END AS pin_status
FROM public.governance_process_instances p
LEFT JOIN public.governance_policy_registry_pins pin
  ON pin.graph_type='policy'
 AND pin.policy_graph_id=p.policy_graph_id
 AND pin.policy_graph_version=p.policy_version
LEFT JOIN public.policy_registry_rule_sets rs
  ON rs.rule_set_id=pin.rule_set_id AND rs.version=pin.rule_set_version
LEFT JOIN public.policy_registry_documents d
  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
ORDER BY pin_status,p.created_at,p.id;

-- 4. Pin integrity summary.
SELECT count(*) AS process_count,
       count(*) FILTER (WHERE pin.policy_graph_id IS NULL) AS missing_pins,
       count(*) FILTER (WHERE rs.rule_set_id IS NULL) AS missing_rule_sets,
       count(*) FILTER (WHERE d.policy_id IS NULL) AS missing_registry_documents,
       count(*) FILTER (
         WHERE pin.policy_graph_id IS NOT NULL
           AND rs.rule_set_id IS NOT NULL
           AND d.policy_id IS NOT NULL
           AND d.status IN ('published','retired')
           AND rs.policy_id='sisflow-governance-access'
           AND rs.decision_type_id='governance.action'
           AND rs.scope='governance'
       ) AS valid_pins
FROM public.governance_process_instances p
LEFT JOIN public.governance_policy_registry_pins pin
  ON pin.graph_type='policy'
 AND pin.policy_graph_id=p.policy_graph_id
 AND pin.policy_graph_version=p.policy_version
LEFT JOIN public.policy_registry_rule_sets rs
  ON rs.rule_set_id=pin.rule_set_id AND rs.version=pin.rule_set_version
LEFT JOIN public.policy_registry_documents d
  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version;

-- 5. Registry audit coverage for all independently invoked Stage 6 operations.
-- This reports actual persisted decisions; it does not fabricate observations.
WITH expected(operation) AS (
  VALUES
    ('workflow.start'),
    ('workflow.advance'),
    ('process.policy.reauthorize'),
    ('analysis.decide'),
    ('directive.issue'),
    ('assignment.create'),
    ('assignment.read'),
    ('assignment.acknowledge'),
    ('assignment.start'),
    ('assignment.report_blocked'),
    ('assignment.request_clarification'),
    ('assignment.resolve_blocker'),
    ('assignment.resolve_clarification'),
    ('assignment.submit_result'),
    ('assignment.review_result'),
    ('assignment.retry_execution'),
    ('assignment.retry_review'),
    ('assignment.schedule.create'),
    ('process.read'),
    ('process.events.read'),
    ('governance.message.send'),
    ('governance.request.send'),
    ('governance.recommendation.send'),
    ('governance.consultation.open'),
    ('governance.report.submit'),
    ('governance.interactions.read'),
    ('governance.request.close'),
    ('governance.request.deadline_escalate')
), actual AS (
  SELECT operation, count(*) AS decisions,
         count(*) FILTER (WHERE outcome='allowed') AS allowed,
         count(*) FILTER (WHERE outcome='not_allowed') AS not_allowed,
         count(*) FILTER (WHERE outcome='indeterminate') AS indeterminate,
         max(created_at) AS last_seen
  FROM public.policy_authorization_decisions
  WHERE decision_type_id='governance.action' AND scope='governance'
  GROUP BY operation
)
SELECT e.operation,
       coalesce(a.decisions,0) AS decisions,
       coalesce(a.allowed,0) AS allowed,
       coalesce(a.not_allowed,0) AS not_allowed,
       coalesce(a.indeterminate,0) AS indeterminate,
       a.last_seen,
       CASE WHEN coalesce(a.decisions,0)=0 THEN 'NO_AUDIT_EVIDENCE'
            ELSE 'AUDIT_EVIDENCE_PRESENT' END AS audit_status
FROM expected e
LEFT JOIN actual a USING(operation)
ORDER BY e.operation;

-- 6. Stage 6.5 18-operation Shadow Parity history.
-- `not_comparable` is deliberately not treated as a match or a Registry failure.
WITH expected(operation) AS (
  VALUES
    ('workflow.start'),('workflow.advance'),('process.policy.reauthorize'),
    ('analysis.decide'),('directive.issue'),('assignment.create'),
    ('assignment.acknowledge'),('assignment.start'),('assignment.report_blocked'),
    ('assignment.request_clarification'),('assignment.resolve_blocker'),
    ('assignment.resolve_clarification'),('assignment.submit_result'),
    ('assignment.review_result'),('assignment.retry_execution'),
    ('assignment.retry_review'),('process.read'),('process.events.read')
), ranked AS (
  SELECT p.*,
         row_number() OVER (PARTITION BY operation ORDER BY created_at DESC,id DESC) AS rn
  FROM public.governance_authorization_parity_observations p
), latest AS (
  SELECT * FROM ranked WHERE rn=1
)
SELECT e.operation,
       count(p.id) AS historical_observations,
       count(p.id) FILTER (WHERE p.parity_status='match') AS historical_matches,
       count(p.id) FILTER (WHERE p.parity_status='mismatch') AS historical_mismatches,
       count(p.id) FILTER (WHERE p.parity_status='evaluation_error') AS historical_errors,
       count(p.id) FILTER (WHERE p.parity_status='not_comparable') AS historical_not_comparable,
       l.parity_status AS latest_parity_status,
       l.registry_outcome AS latest_registry_outcome,
       l.registry_audit_id AS latest_registry_audit_id,
       CASE
         WHEN l.id IS NULL THEN 'NO_PARITY_OBSERVATION'
         WHEN l.parity_status='match' THEN 'LATEST_MATCH'
         WHEN l.parity_status='not_comparable' THEN 'NOT_COMPARABLE_NOT_A_PASS'
         ELSE 'REVIEW_REQUIRED'
       END AS parity_disposition
FROM expected e
LEFT JOIN public.governance_authorization_parity_observations p ON p.operation=e.operation
LEFT JOIN latest l ON l.operation=e.operation
GROUP BY e.operation,l.id,l.parity_status,l.registry_outcome,l.registry_audit_id
ORDER BY e.operation;

-- 7. Correlation integrity for all parity observations that claim a Registry audit.
SELECT count(*) AS parity_rows,
       count(*) FILTER (WHERE p.registry_audit_id IS NOT NULL) AS rows_with_audit_id,
       count(*) FILTER (WHERE a.id IS NOT NULL) AS audit_rows_found,
       count(*) FILTER (WHERE a.id IS NOT NULL AND a.correlation_id=p.request_id) AS matching_correlations,
       count(*) FILTER (WHERE p.registry_audit_id IS NOT NULL AND a.id IS NULL) AS dangling_audit_refs,
       count(*) FILTER (WHERE a.id IS NOT NULL AND a.correlation_id IS DISTINCT FROM p.request_id) AS correlation_mismatches
FROM public.governance_authorization_parity_observations p
LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id;

-- 8. Duplicate request IDs in parity and Governance Registry audit.
SELECT 'parity_request_id' AS source, request_id AS key, count(*) AS occurrences
FROM public.governance_authorization_parity_observations
GROUP BY request_id HAVING count(*)>1
UNION ALL
SELECT 'registry_correlation_id', correlation_id, count(*)
FROM public.policy_authorization_decisions
WHERE decision_type_id='governance.action' AND scope='governance' AND correlation_id IS NOT NULL
GROUP BY correlation_id HAVING count(*)>1
ORDER BY source,key;

-- 9. Append-only trigger inventory for Registry decisions, pins and parity.
SELECT c.relname AS table_name,t.tgname AS trigger_name,
       pg_get_triggerdef(t.oid) AS trigger_definition,
       t.tgenabled AS enabled_state
FROM pg_trigger t
JOIN pg_class c ON c.oid=t.tgrelid
JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname='public' AND NOT t.tgisinternal
  AND c.relname IN (
    'policy_authorization_decisions',
    'governance_authorization_parity_observations',
    'governance_policy_registry_pins'
  )
ORDER BY c.relname,t.tgname;

ROLLBACK;
