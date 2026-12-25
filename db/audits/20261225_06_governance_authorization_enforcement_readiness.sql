-- SisFlow Stage 6.6.0 — Enforcement Readiness Audit (READ ONLY)
-- Baseline: 9d25df5be0a26079ec176348003dc7110b68a97d
-- Purpose: inspect Registry pins, process coverage, shadow parity and audit evidence
-- before any Governance Enforcement cutover. This script makes no changes.
-- Run with psql or a SQL client that displays every result set.

BEGIN;
SET TRANSACTION READ ONLY;
SET LOCAL statement_timeout = '60s';

-- 1. Required schema objects and relevant columns.
SELECT t.table_name,
       string_agg(c.column_name, ', ' ORDER BY c.ordinal_position) AS columns
FROM information_schema.tables t
JOIN information_schema.columns c
  ON c.table_schema=t.table_schema AND c.table_name=t.table_name
WHERE t.table_schema='public'
  AND t.table_type='BASE TABLE'
  AND t.table_name IN (
    'governance_process_instances',
    'governance_policy_registry_pins',
    'policy_registry_documents',
    'policy_registry_rule_sets',
    'policy_registry_rules',
    'policy_authorization_decisions',
    'governance_authorization_parity_observations',
    'iac_access_decisions',
    'ai_roles'
  )
GROUP BY t.table_name
ORDER BY t.table_name;

-- 2. Published and retired Governance Registry documents / normalized Rule Sets.
-- Retired documents are valid for historical immutable process pins.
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
ORDER BY d.version,rs.rule_set_id,rs.version;

-- 3. Every process's immutable Policy Graph -> Registry Rule Set pin.
-- Any row with pin_status <> valid is a hard blocker for cutover.
SELECT p.id AS process_id, p.status AS process_status,
       p.policy_graph_id, p.policy_version,
       pin.rule_set_id, pin.rule_set_version,
       rs.policy_id, rs.policy_version AS registry_policy_version,
       rs.decision_type_id, rs.scope, d.status AS registry_document_status,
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

-- 4. Pin integrity summary, including process counts per exact pin.
SELECT pin.policy_graph_id, pin.policy_graph_version,
       pin.rule_set_id, pin.rule_set_version,
       rs.policy_id, rs.policy_version,
       d.status AS document_status,
       count(DISTINCT p.id) AS process_count,
       count(DISTINCT r.rule_id) AS normalized_rule_count
FROM public.governance_policy_registry_pins pin
LEFT JOIN public.policy_registry_rule_sets rs
  ON rs.rule_set_id=pin.rule_set_id AND rs.version=pin.rule_set_version
LEFT JOIN public.policy_registry_documents d
  ON d.policy_id=rs.policy_id AND d.version=rs.policy_version
LEFT JOIN public.governance_process_instances p
  ON p.policy_graph_id=pin.policy_graph_id AND p.policy_version=pin.policy_graph_version
LEFT JOIN public.policy_registry_rules r
  ON r.rule_set_id=pin.rule_set_id AND r.rule_set_version=pin.rule_set_version
GROUP BY pin.policy_graph_id,pin.policy_graph_version,pin.rule_set_id,pin.rule_set_version,
         rs.policy_id,rs.policy_version,d.status
ORDER BY pin.policy_graph_id,pin.policy_graph_version;

-- 5. Governance Shadow Parity coverage against the 18-operation Stage 6.5 E2E set.
-- Historical counters are intentionally retained. Readiness is based on the
-- latest observation per operation, not on whether any old incident ever existed.
WITH expected(operation) AS (
  VALUES
    ('workflow.start'),
    ('workflow.advance'),
    ('process.policy.reauthorize'),
    ('analysis.decide'),
    ('directive.issue'),
    ('assignment.create'),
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
    ('process.read'),
    ('process.events.read')
), historical AS (
  SELECT operation,
         count(*) AS total,
         count(*) FILTER (WHERE parity_status='match') AS historical_matches,
         count(*) FILTER (WHERE parity_status='mismatch') AS historical_mismatches,
         count(*) FILTER (WHERE parity_status='evaluation_error') AS historical_evaluation_errors,
         count(*) FILTER (WHERE parity_status='not_comparable') AS historical_not_comparable,
         count(*) FILTER (WHERE parity_status IN ('mismatch','evaluation_error','not_comparable')) AS historical_incidents,
         count(*) FILTER (WHERE legacy_outcome='allowed') AS legacy_allowed,
         count(*) FILTER (WHERE legacy_outcome='not_allowed') AS legacy_denied,
         count(*) FILTER (WHERE legacy_outcome='indeterminate') AS legacy_indeterminate,
         count(*) FILTER (WHERE registry_audit_id IS NOT NULL) AS correlated_registry_audits,
         max(created_at) AS last_observed_at
  FROM public.governance_authorization_parity_observations
  GROUP BY operation
), ranked AS (
  SELECT p.*,
         row_number() OVER (
           PARTITION BY operation ORDER BY created_at DESC,id DESC
         ) AS observation_rank
  FROM public.governance_authorization_parity_observations p
), latest AS (
  SELECT * FROM ranked WHERE observation_rank=1
)
SELECT e.operation,
       coalesce(h.total,0) AS total,
       coalesce(h.historical_matches,0) AS historical_matches,
       coalesce(h.historical_mismatches,0) AS historical_mismatches,
       coalesce(h.historical_evaluation_errors,0) AS historical_evaluation_errors,
       coalesce(h.historical_not_comparable,0) AS historical_not_comparable,
       coalesce(h.historical_incidents,0) AS historical_incidents,
       coalesce(h.legacy_allowed,0) AS legacy_allowed,
       coalesce(h.legacy_denied,0) AS legacy_denied,
       coalesce(h.legacy_indeterminate,0) AS legacy_indeterminate,
       coalesce(h.correlated_registry_audits,0) AS correlated_registry_audits,
       l.id AS latest_observation_id,
       l.parity_status AS latest_parity_status,
       l.registry_outcome AS latest_registry_outcome,
       l.registry_audit_id AS latest_registry_audit_id,
       l.registry_error AS latest_registry_error,
       l.created_at AS latest_observed_at,
       CASE
         WHEN l.id IS NULL THEN 'no_runtime_evidence'
         WHEN l.parity_status IN ('mismatch','evaluation_error','not_comparable')
           THEN 'latest_observation_blocker'
         WHEN l.parity_status='match' AND l.registry_audit_id IS NULL
           THEN 'latest_match_missing_registry_audit'
         WHEN l.parity_status='match' THEN 'latest_observation_match'
         ELSE 'latest_status_requires_review'
       END AS latest_readiness,
       CASE
         WHEN coalesce(h.historical_incidents,0)>0
              AND l.parity_status='match' AND l.registry_audit_id IS NOT NULL
           THEN 'historical_incidents_superseded_by_later_match'
         WHEN coalesce(h.historical_incidents,0)>0
           THEN 'historical_incidents_not_yet_superseded'
         ELSE 'no_historical_incidents'
       END AS history_disposition
FROM expected e
LEFT JOIN historical h USING(operation)
LEFT JOIN latest l ON l.operation=e.operation
ORDER BY e.operation;

-- 6. Immutable historical incidents with an explicit latest-observation disposition.
-- This query never deletes or rewrites append-only observations.
WITH ranked AS (
  SELECT p.*,
         row_number() OVER (
           PARTITION BY operation ORDER BY created_at DESC,id DESC
         ) AS observation_rank
  FROM public.governance_authorization_parity_observations p
), latest AS (
  SELECT * FROM ranked WHERE observation_rank=1
)
SELECT incident.id AS incident_id,
       incident.request_id,
       incident.operation,
       incident.parity_status AS historical_status,
       incident.registry_error AS historical_error,
       incident.created_at AS incident_created_at,
       latest.id AS latest_observation_id,
       latest.parity_status AS latest_status,
       latest.created_at AS latest_observed_at,
       CASE
         WHEN latest.id<>incident.id
          AND latest.parity_status='match'
          AND latest.registry_audit_id IS NOT NULL
           THEN 'superseded_by_later_correlated_match'
         WHEN latest.id=incident.id
           THEN 'still_latest_blocker'
         ELSE 'not_superseded_by_correlated_match'
       END AS incident_disposition
FROM public.governance_authorization_parity_observations incident
JOIN latest ON latest.operation=incident.operation
WHERE incident.parity_status IN ('mismatch','evaluation_error','not_comparable')
ORDER BY incident.created_at DESC,incident.id DESC;

-- 7. Registry audit coverage by caller, operation and outcome.
-- This is evidence of AuthorizationService use, not proof it is authoritative.
SELECT caller, decision_type_id, scope, operation, outcome,
       count(*) AS decisions,
       min(created_at) AS first_seen_at,
       max(created_at) AS last_seen_at
FROM public.policy_authorization_decisions
WHERE decision_type_id='governance.action' OR caller LIKE 'governance.%'
GROUP BY caller,decision_type_id,scope,operation,outcome
ORDER BY caller,operation,outcome;

-- 8. Parity-to-Registry audit correlation integrity.
SELECT count(*) AS parity_rows,
       count(*) FILTER (WHERE p.registry_audit_id IS NOT NULL) AS rows_with_audit_id,
       count(*) FILTER (WHERE a.id IS NOT NULL) AS audit_rows_found,
       count(*) FILTER (WHERE a.id IS NOT NULL AND a.correlation_id=p.request_id) AS matching_correlations,
       count(*) FILTER (WHERE p.registry_audit_id IS NOT NULL AND a.id IS NULL) AS dangling_audit_refs,
       count(*) FILTER (WHERE a.id IS NOT NULL AND a.correlation_id IS DISTINCT FROM p.request_id) AS correlation_mismatches
FROM public.governance_authorization_parity_observations p
LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id;

-- 9. Duplicate parity request IDs and duplicate Registry audit correlation IDs.
SELECT 'parity_request_id' AS source, request_id AS key, count(*) AS occurrences
FROM public.governance_authorization_parity_observations
GROUP BY request_id HAVING count(*)>1
UNION ALL
SELECT 'registry_correlation_id', correlation_id, count(*)
FROM public.policy_authorization_decisions
WHERE caller LIKE 'governance.%'
GROUP BY correlation_id HAVING count(*)>1
ORDER BY source,key;

-- 10. Legacy IAC evidence, separately from Registry. Rows show that the
-- legacy evaluator is still producing decisions; they do not prove cutover.
SELECT operation_id,effect,policy_graph_id,policy_version,count(*) AS decisions,
       min(created_at) AS first_seen_at,max(created_at) AS last_seen_at
FROM public.iac_access_decisions
GROUP BY operation_id,effect,policy_graph_id,policy_version
ORDER BY operation_id,effect,policy_graph_id,policy_version;

-- 11. Role-catalog permissions remain an independent source-level gate.
-- Inspect the permission identifiers for normative rules vs technical metadata.
SELECT role_id,enabled,permissions,
       jsonb_array_length(permissions) AS permission_count
FROM public.ai_roles
ORDER BY role_id;

-- 12. Append-only trigger inventory for Registry and parity audit tables.
SELECT c.relname AS table_name,t.tgname AS trigger_name,
       pg_get_triggerdef(t.oid) AS trigger_definition
FROM pg_trigger t
JOIN pg_class c ON c.oid=t.tgrelid
JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname='public' AND NOT t.tgisinternal
  AND c.relname IN ('policy_authorization_decisions','governance_authorization_parity_observations')
ORDER BY c.relname,t.tgname;

ROLLBACK;
