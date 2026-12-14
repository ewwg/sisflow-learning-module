-- SisFlow Stage 8: read-only audit of the dynamic AI role system.
-- Run after migrations 20261213_01, _02 and _03.
-- This script does not modify data and does not print provider secrets.

\echo '============================================================'
\echo 'SisFlow dynamic AI role system — PostgreSQL audit'
\echo 'Read-only; no INSERT/UPDATE/DELETE/DDL statements are executed.'
\echo '============================================================'

\echo ''
\echo '[1] Required catalog objects and migration columns'
WITH required_objects(object_name) AS (
    VALUES
      ('public.ai_roles'),
      ('public.ai_providers'),
      ('public.ai_models'),
      ('public.ai_role_model_assignments'),
      ('public.ai_connectors'),
      ('public.ai_role_connector_assignments'),
      ('public.ai_role_events'),
      ('public.governance_graph_definitions'),
      ('public.governance_process_instances')
)
SELECT object_name,
       CASE WHEN to_regclass(object_name) IS NOT NULL THEN 'PASS' ELSE 'FAIL' END AS status
FROM required_objects
ORDER BY object_name;

SELECT 'public.ai_roles.is_user_facing' AS object_name,
       CASE WHEN EXISTS (
           SELECT 1 FROM information_schema.columns
           WHERE table_schema='public' AND table_name='ai_roles' AND column_name='is_user_facing'
       ) THEN 'PASS' ELSE 'FAIL' END AS status;

\echo ''
\echo '[2] Role catalog: three card fields plus technical status'
SELECT
    r.role_id,
    r.name,
    CASE WHEN length(btrim(r.description)) > 0 THEN 'yes' ELSE 'NO' END AS has_description,
    r.permissions,
    jsonb_array_length(r.permissions) AS permission_count,
    r.is_system,
    r.enabled,
    r.is_user_facing,
    CASE
      WHEN NOT r.enabled THEN 'DISABLED'
      WHEN jsonb_array_length(r.permissions)=0 THEN 'NO_GOVERNANCE_COMMANDS'
      ELSE 'OK'
    END AS governance_allowlist_status
FROM public.ai_roles r
ORDER BY r.is_system DESC, r.name, r.role_id;

\echo ''
\echo '[3] Role data quality checks'
WITH checks AS (
    SELECT 'duplicate case-insensitive role names' AS check_name,
           count(*) AS problem_count
    FROM (
        SELECT lower(name) FROM public.ai_roles GROUP BY lower(name) HAVING count(*) > 1
    ) d
    UNION ALL
    SELECT 'enabled roles with empty descriptions', count(*)
    FROM public.ai_roles WHERE enabled AND length(btrim(description))=0
    UNION ALL
    SELECT 'enabled user-facing roles without a model assignment', count(*)
    FROM public.ai_roles r
    LEFT JOIN public.ai_role_model_assignments a ON a.role_id=r.role_id
    WHERE r.enabled AND r.is_user_facing AND a.role_id IS NULL
    UNION ALL
    SELECT 'roles with malformed permission entries (not strings or blank)', count(DISTINCT r.role_id)
    FROM public.ai_roles r
    CROSS JOIN LATERAL jsonb_array_elements(r.permissions) p(value)
    WHERE jsonb_typeof(p.value) <> 'string' OR length(btrim(p.value #>> '{}'))=0
)
SELECT check_name, problem_count,
       CASE WHEN problem_count=0 THEN 'PASS' ELSE 'WARN' END AS status
FROM checks
ORDER BY check_name;

\echo ''
\echo '[4] Role → Model → Provider resolution (credential values are never selected)'
SELECT
    r.role_id,
    r.enabled AS role_enabled,
    r.is_user_facing,
    a.model_id,
    m.name AS model_name,
    m.provider_model_id,
    m.enabled AS model_enabled,
    p.provider_id,
    p.name AS provider_name,
    p.provider_type,
    p.enabled AS provider_enabled,
    CASE
      WHEN p.credential_ref='legacy_config' THEN 'legacy_config bridge'
      WHEN p.credential_ref ~ '^[A-Z_][A-Z0-9_]*$' THEN 'environment-variable reference'
      ELSE 'INVALID credential_ref format'
    END AS credential_reference_status,
    CASE
      WHEN NOT r.enabled THEN 'ROLE_DISABLED'
      WHEN a.role_id IS NULL THEN 'MISSING_MODEL_ASSIGNMENT'
      WHEN m.model_id IS NULL THEN 'MODEL_MISSING'
      WHEN NOT m.enabled THEN 'MODEL_DISABLED'
      WHEN p.provider_id IS NULL THEN 'PROVIDER_MISSING'
      WHEN NOT p.enabled THEN 'PROVIDER_DISABLED'
      WHEN p.credential_ref <> 'legacy_config' AND p.credential_ref !~ '^[A-Z_][A-Z0-9_]*$' THEN 'INVALID_CREDENTIAL_REFERENCE'
      ELSE 'CATALOG_OK; runtime env-secret presence still requires process check'
    END AS resolution_status
FROM public.ai_roles r
LEFT JOIN public.ai_role_model_assignments a ON a.role_id=r.role_id
LEFT JOIN public.ai_models m ON m.model_id=a.model_id
LEFT JOIN public.ai_providers p ON p.provider_id=m.provider_id
ORDER BY r.is_system DESC, r.role_id;

\echo ''
\echo '[5] Connector assignments and built-in handler compatibility'
SELECT
    r.role_id,
    r.enabled AS role_enabled,
    a.connector_id,
    a.enabled AS assignment_enabled,
    c.name AS connector_name,
    c.handler_key,
    c.enabled AS connector_enabled,
    CASE WHEN c.handler_key IN ('search_user_context','governance_execute')
         THEN 'BUILT-IN HANDLER KEY PRESENT IN THIS BASELINE'
         ELSE 'CHECK CUSTOM HANDLER REGISTRATION IN SERVER CODE'
    END AS handler_check,
    CASE WHEN r.enabled AND a.enabled AND c.enabled THEN 'ACTIVE ASSIGNMENT' ELSE 'INACTIVE' END AS assignment_status
FROM public.ai_role_connector_assignments a
JOIN public.ai_roles r ON r.role_id=a.role_id
JOIN public.ai_connectors c ON c.connector_id=a.connector_id
ORDER BY r.role_id, a.connector_id;

\echo ''
\echo '[6] Connector catalog entries not assigned to any active role'
SELECT c.connector_id, c.name, c.handler_key, c.enabled,
       count(a.role_id) FILTER (WHERE a.enabled AND r.enabled) AS active_role_assignments
FROM public.ai_connectors c
LEFT JOIN public.ai_role_connector_assignments a ON a.connector_id=c.connector_id
LEFT JOIN public.ai_roles r ON r.role_id=a.role_id
GROUP BY c.connector_id, c.name, c.handler_key, c.enabled
ORDER BY c.connector_id;

\echo ''
\echo '[7] Latest published SisFlow Policy Graph and role allowlist comparison'
WITH policy AS (
    SELECT id, graph_id, version, definition
    FROM public.governance_graph_definitions
    WHERE graph_type='policy'
      AND graph_id='sisflow-ai-governance-policy'
      AND status='published'
    ORDER BY version DESC
    LIMIT 1
), policy_rules AS (
    SELECT p.graph_id, p.version,
           rule.value->>'subject_role' AS subject_role,
           rule.value->>'command' AS command,
           rule.value->>'effect' AS effect,
           rule.value->>'id' AS rule_id
    FROM policy p
    CROSS JOIN LATERAL jsonb_array_elements(COALESCE(p.definition->'rules','[]'::jsonb)) rule(value)
)
SELECT
    r.role_id,
    p.graph_id AS policy_graph_id,
    p.version AS policy_version,
    perm.value #>> '{}' AS role_allowed_command,
    count(pr.rule_id) FILTER (WHERE pr.effect='allow') AS matching_policy_allow_rules,
    count(pr.rule_id) FILTER (WHERE pr.effect='deny') AS matching_policy_deny_rules,
    CASE
      WHEN p.graph_id IS NULL THEN 'FAIL: REQUIRED PUBLISHED POLICY GRAPH NOT FOUND'
      WHEN perm.value IS NULL THEN 'NO ROLE ALLOWLIST COMMANDS'
      WHEN count(pr.rule_id) FILTER (WHERE pr.effect='allow')=0 THEN 'WARN: ROLE ALLOWLIST COMMAND HAS NO MATCHING POLICY ALLOW'
      WHEN count(pr.rule_id) FILTER (WHERE pr.effect='deny')>0 THEN 'REVIEW: POLICY ALSO CONTAINS DENY RULE; PRIORITY/CONDITIONS DECIDE'
      ELSE 'POLICY HAS MATCHING ALLOW RULE; runtime conditions/resource still apply'
    END AS comparison_status
FROM public.ai_roles r
CROSS JOIN (SELECT 1 AS anchor) a
LEFT JOIN policy p ON true
LEFT JOIN LATERAL jsonb_array_elements(r.permissions) perm(value) ON true
LEFT JOIN policy_rules pr
  ON pr.subject_role=r.role_id
 AND pr.command=perm.value #>> '{}'
GROUP BY r.role_id, p.graph_id, p.version, perm.value
ORDER BY r.role_id, role_allowed_command;

\echo ''
\echo '[8] Organization Graph coverage for AI actors'
\echo 'Actor ID is derived by Runtime from role_id: underscores become hyphens.'
WITH published_orgs AS (
    SELECT graph_id, version, definition
    FROM public.governance_graph_definitions
    WHERE graph_type='organization' AND status='published'
), actor_roles AS (
    SELECT role_id, replace(role_id,'_','-') AS actor_id
    FROM public.ai_roles WHERE enabled=true
), org_actor AS (
    SELECT
      ar.role_id, ar.actor_id,
      o.graph_id, o.version,
      EXISTS (
        SELECT 1 FROM jsonb_array_elements(COALESCE(o.definition->'participants','[]'::jsonb)) p(value)
        WHERE p.value->>'id'=ar.actor_id AND p.value->>'status'='active'
      ) AS has_active_participant,
      EXISTS (
        SELECT 1
        FROM jsonb_array_elements(COALESCE(o.definition->'role_assignments','[]'::jsonb)) ra(value)
        WHERE ra.value->>'participant_id'=ar.actor_id
          AND ra.value->>'status'='active'
      ) AS has_any_active_role_assignment,
      (
        SELECT string_agg(DISTINCT ra.value->>'role_id', ', ' ORDER BY ra.value->>'role_id')
        FROM jsonb_array_elements(COALESCE(o.definition->'role_assignments','[]'::jsonb)) ra(value)
        WHERE ra.value->>'participant_id'=ar.actor_id AND ra.value->>'status'='active'
      ) AS active_org_role_ids
    FROM actor_roles ar
    CROSS JOIN published_orgs o
)
SELECT role_id, actor_id, graph_id, version,
       has_active_participant,
       has_any_active_role_assignment,
       COALESCE(active_org_role_ids,'') AS active_org_role_ids,
       CASE WHEN has_active_participant AND has_any_active_role_assignment
            THEN 'ORG ACTOR PRESENT; verify active role ID matches Policy subject_role'
            ELSE 'NOT READY IN THIS ORGANIZATION GRAPH'
       END AS status
FROM org_actor
ORDER BY role_id, graph_id, version DESC;

\echo ''
\echo '[9] Governance graph inventory (active selection is server configuration, not inferred here)'
SELECT graph_type, graph_id, version, status, published_at
FROM public.governance_graph_definitions
WHERE status='published'
ORDER BY graph_type, graph_id, version DESC;

\echo ''
\echo '[10] Governance processes and pinned authority graph versions'
SELECT
    count(*) AS total_processes,
    count(*) FILTER (WHERE organization_graph_id IS NULL OR policy_graph_id IS NULL) AS legacy_unpinned_processes,
    count(*) FILTER (WHERE organization_graph_id IS NOT NULL AND policy_graph_id IS NOT NULL) AS pinned_processes
FROM public.governance_process_instances;

SELECT graph_id AS workflow_graph_id, graph_version,
       organization_graph_id, organization_version,
       policy_graph_id, policy_version,
       status, count(*) AS process_count
FROM public.governance_process_instances
GROUP BY graph_id, graph_version, organization_graph_id, organization_version,
         policy_graph_id, policy_version, status
ORDER BY max(updated_at) DESC
LIMIT 30;

\echo ''
\echo '[11] Recent role lifecycle and assignment audit events'
SELECT id, role_id, event_type, actor_id, details, created_at
FROM public.ai_role_events
ORDER BY id DESC
LIMIT 50;

\echo ''
\echo 'AUDIT COMPLETE. Review WARN/FAIL rows. This SQL cannot verify process environment secrets,'
\echo 'Go handler registration beyond the built-in keys, or the active GraphSelection in server config.'
