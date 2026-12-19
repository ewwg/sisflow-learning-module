-- Read-only verification of the generic Policy Fact Registry.
-- Safe to run repeatedly; performs SELECTs only.

SELECT current_database() AS database_name,
       current_user AS database_user,
       current_setting('server_version') AS postgres_version;

SELECT to_regclass('public.policy_registry_fact_definitions') AS fact_registry_table;

SELECT fact_key,
       value_type,
       owner,
       normative_status,
       status,
       source_document_id,
       source_document_version,
       metadata
FROM public.policy_registry_fact_definitions
ORDER BY fact_key;

SELECT normative_status,
       status,
       COUNT(*) AS definitions
FROM public.policy_registry_fact_definitions
GROUP BY normative_status, status
ORDER BY normative_status, status;

-- Normative readiness only. Provider implementations are registered in trusted
-- server code and are not inferred from this catalog.
SELECT fact_key,
       owner AS intended_owner,
       normative_status,
       CASE
         WHEN normative_status = 'approved' THEN 'NORMATIVE_SOURCE_APPROVED'
         ELSE 'NORMATIVE_SOURCE_NOT_APPROVED'
       END AS normative_readiness
FROM public.policy_registry_fact_definitions
WHERE status = 'active'
ORDER BY fact_key;
