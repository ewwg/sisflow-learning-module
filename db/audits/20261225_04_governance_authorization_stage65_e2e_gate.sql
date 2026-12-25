-- SisFlow Governance Authorization Stage 6.5.2
-- STRICT READ-ONLY acceptance gate. No DDL, DML, temporary objects, or explicit
-- transaction control: safe when invoked by runners that already own a transaction.
\set ON_ERROR_STOP on

-- Result set 1: complete operation coverage. Zero means failure, not pass.
WITH expected_operations(operation,lifecycle_area) AS (VALUES
 ('workflow.start','process lifecycle'),
 ('workflow.advance','process lifecycle'),
 ('process.policy.reauthorize','process lifecycle'),
 ('analysis.decide','owner decision'),
 ('directive.issue','directive'),
 ('assignment.create','assignment lifecycle'),
 ('assignment.acknowledge','assignment lifecycle'),
 ('assignment.start','assignment lifecycle'),
 ('assignment.report_blocked','assignment execution'),
 ('assignment.request_clarification','assignment execution'),
 ('assignment.resolve_blocker','assignment execution'),
 ('assignment.resolve_clarification','assignment execution'),
 ('assignment.submit_result','assignment execution'),
 ('assignment.review_result','assignment review'),
 ('assignment.retry_execution','assignment retry'),
 ('assignment.retry_review','assignment retry'),
 ('process.read','process read'),
 ('process.events.read','process read')
)
SELECT e.operation, e.lifecycle_area,
       count(p.id) AS observations,
       count(p.id) FILTER (WHERE p.parity_status='match') AS matches,
       count(p.id) FILTER (WHERE p.parity_status='mismatch') AS mismatches,
       count(p.id) FILTER (WHERE p.parity_status='evaluation_error') AS evaluation_errors,
       count(p.id) FILTER (WHERE p.parity_status='not_comparable') AS not_comparable,
       CASE WHEN count(p.id)=0 THEN 'FAIL_NOT_EXERCISED'
            WHEN count(p.id) FILTER (WHERE p.parity_status <> 'match') > 0 THEN 'FAIL_NON_MATCH'
            ELSE 'PASS' END AS acceptance_status
FROM expected_operations e
LEFT JOIN public.governance_authorization_parity_observations p ON p.operation=e.operation
GROUP BY e.operation,e.lifecycle_area ORDER BY e.lifecycle_area,e.operation;

-- Result set 2: both Owner decision branches must have real observations.
SELECT branch.approved, count(p.id) AS observations,
       count(p.id) FILTER (WHERE p.parity_status='match') AS matches,
       count(p.id) FILTER (WHERE p.parity_status <> 'match') AS non_matches,
       CASE WHEN count(p.id)=0 THEN 'FAIL_NOT_EXERCISED'
            WHEN count(p.id) FILTER (WHERE p.parity_status <> 'match') > 0 THEN 'FAIL_NON_MATCH'
            ELSE 'PASS' END AS acceptance_status
FROM (VALUES ('true'),('false')) AS branch(approved)
LEFT JOIN public.governance_authorization_parity_observations p
  ON p.operation='analysis.decide' AND p.details->'attributes'->>'approved'=branch.approved
GROUP BY branch.approved ORDER BY branch.approved DESC;

-- Result set 3: durable audit linkage and request-id uniqueness.
WITH expected_operations(operation,lifecycle_area) AS (VALUES
 ('workflow.start','process lifecycle'),
 ('workflow.advance','process lifecycle'),
 ('process.policy.reauthorize','process lifecycle'),
 ('analysis.decide','owner decision'),
 ('directive.issue','directive'),
 ('assignment.create','assignment lifecycle'),
 ('assignment.acknowledge','assignment lifecycle'),
 ('assignment.start','assignment lifecycle'),
 ('assignment.report_blocked','assignment execution'),
 ('assignment.request_clarification','assignment execution'),
 ('assignment.resolve_blocker','assignment execution'),
 ('assignment.resolve_clarification','assignment execution'),
 ('assignment.submit_result','assignment execution'),
 ('assignment.review_result','assignment review'),
 ('assignment.retry_execution','assignment retry'),
 ('assignment.retry_review','assignment retry'),
 ('process.read','process read'),
 ('process.events.read','process read')
)
SELECT
  (SELECT count(*) FROM public.governance_authorization_parity_observations p
    LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
    WHERE p.operation IN (SELECT operation FROM expected_operations)
      AND (p.registry_audit_id IS NULL OR a.id IS NULL OR a.correlation_id IS DISTINCT FROM p.request_id)) AS broken_audit_links,
  (SELECT count(*) FROM (SELECT request_id FROM public.governance_authorization_parity_observations
    WHERE operation IN (SELECT operation FROM expected_operations)
    GROUP BY request_id HAVING count(*)>1) duplicates) AS duplicate_request_ids;

-- Result set 4: compact overall verdict.
WITH expected_operations(operation,lifecycle_area) AS (VALUES
 ('workflow.start','process lifecycle'),
 ('workflow.advance','process lifecycle'),
 ('process.policy.reauthorize','process lifecycle'),
 ('analysis.decide','owner decision'),
 ('directive.issue','directive'),
 ('assignment.create','assignment lifecycle'),
 ('assignment.acknowledge','assignment lifecycle'),
 ('assignment.start','assignment lifecycle'),
 ('assignment.report_blocked','assignment execution'),
 ('assignment.request_clarification','assignment execution'),
 ('assignment.resolve_blocker','assignment execution'),
 ('assignment.resolve_clarification','assignment execution'),
 ('assignment.submit_result','assignment execution'),
 ('assignment.review_result','assignment review'),
 ('assignment.retry_execution','assignment retry'),
 ('assignment.retry_review','assignment retry'),
 ('process.read','process read'),
 ('process.events.read','process read')
), operation_results AS (
  SELECT e.operation,count(p.id) AS observations,
         count(p.id) FILTER (WHERE p.parity_status <> 'match') AS non_matches
  FROM expected_operations e LEFT JOIN public.governance_authorization_parity_observations p
    ON p.operation=e.operation GROUP BY e.operation
), branch_results AS (
  SELECT branch.approved,count(p.id) AS observations,
         count(p.id) FILTER (WHERE p.parity_status <> 'match') AS non_matches
  FROM (VALUES ('true'),('false')) AS branch(approved)
  LEFT JOIN public.governance_authorization_parity_observations p
    ON p.operation='analysis.decide' AND p.details->'attributes'->>'approved'=branch.approved
  GROUP BY branch.approved
), integrity AS (
  SELECT
   (SELECT count(*) FROM public.governance_authorization_parity_observations p
    LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
    WHERE p.operation IN (SELECT operation FROM expected_operations)
      AND (p.registry_audit_id IS NULL OR a.id IS NULL OR a.correlation_id IS DISTINCT FROM p.request_id)) AS broken_audit_links,
   (SELECT count(*) FROM (SELECT request_id FROM public.governance_authorization_parity_observations
    WHERE operation IN (SELECT operation FROM expected_operations)
    GROUP BY request_id HAVING count(*)>1) d) AS duplicate_request_ids
)
SELECT CASE WHEN EXISTS (SELECT 1 FROM operation_results WHERE observations=0 OR non_matches>0)
               OR EXISTS (SELECT 1 FROM branch_results WHERE observations=0 OR non_matches>0)
               OR (SELECT broken_audit_links FROM integrity)>0
               OR (SELECT duplicate_request_ids FROM integrity)>0
            THEN 'FAIL' ELSE 'PASS' END AS stage65_e2e_acceptance,
       (SELECT count(*) FROM operation_results WHERE observations>0) AS exercised_operations,
       (SELECT count(*) FROM expected_operations) AS expected_operations,
       (SELECT sum(observations) FROM operation_results) AS total_observations,
       (SELECT sum(non_matches) FROM operation_results) AS non_matching_observations,
       (SELECT broken_audit_links FROM integrity) AS broken_audit_links,
       (SELECT duplicate_request_ids FROM integrity) AS duplicate_request_ids;

-- Make the gate fail with a non-zero psql exit code if any criterion fails.
DO $$
DECLARE missing_operations text; failed_operations text; missing_branches text;
        broken_links bigint; duplicate_ids bigint;
BEGIN
  WITH expected_operations(operation,lifecycle_area) AS (VALUES
 ('workflow.start','process lifecycle'),
 ('workflow.advance','process lifecycle'),
 ('process.policy.reauthorize','process lifecycle'),
 ('analysis.decide','owner decision'),
 ('directive.issue','directive'),
 ('assignment.create','assignment lifecycle'),
 ('assignment.acknowledge','assignment lifecycle'),
 ('assignment.start','assignment lifecycle'),
 ('assignment.report_blocked','assignment execution'),
 ('assignment.request_clarification','assignment execution'),
 ('assignment.resolve_blocker','assignment execution'),
 ('assignment.resolve_clarification','assignment execution'),
 ('assignment.submit_result','assignment execution'),
 ('assignment.review_result','assignment review'),
 ('assignment.retry_execution','assignment retry'),
 ('assignment.retry_review','assignment retry'),
 ('process.read','process read'),
 ('process.events.read','process read')
)
  SELECT string_agg(e.operation, ', ' ORDER BY e.operation) INTO missing_operations
  FROM expected_operations e WHERE NOT EXISTS (
    SELECT 1 FROM public.governance_authorization_parity_observations p WHERE p.operation=e.operation);

  WITH expected_operations(operation,lifecycle_area) AS (VALUES
 ('workflow.start','process lifecycle'),
 ('workflow.advance','process lifecycle'),
 ('process.policy.reauthorize','process lifecycle'),
 ('analysis.decide','owner decision'),
 ('directive.issue','directive'),
 ('assignment.create','assignment lifecycle'),
 ('assignment.acknowledge','assignment lifecycle'),
 ('assignment.start','assignment lifecycle'),
 ('assignment.report_blocked','assignment execution'),
 ('assignment.request_clarification','assignment execution'),
 ('assignment.resolve_blocker','assignment execution'),
 ('assignment.resolve_clarification','assignment execution'),
 ('assignment.submit_result','assignment execution'),
 ('assignment.review_result','assignment review'),
 ('assignment.retry_execution','assignment retry'),
 ('assignment.retry_review','assignment retry'),
 ('process.read','process read'),
 ('process.events.read','process read')
)
  SELECT string_agg(e.operation, ', ' ORDER BY e.operation) INTO failed_operations
  FROM expected_operations e WHERE EXISTS (
    SELECT 1 FROM public.governance_authorization_parity_observations p
    WHERE p.operation=e.operation AND p.parity_status <> 'match');

  SELECT string_agg(branch.approved, ', ' ORDER BY branch.approved) INTO missing_branches
  FROM (VALUES ('true'),('false')) AS branch(approved)
  WHERE NOT EXISTS (SELECT 1 FROM public.governance_authorization_parity_observations p
    WHERE p.operation='analysis.decide' AND p.details->'attributes'->>'approved'=branch.approved
      AND p.parity_status='match');

  WITH expected_operations(operation,lifecycle_area) AS (VALUES
 ('workflow.start','process lifecycle'),
 ('workflow.advance','process lifecycle'),
 ('process.policy.reauthorize','process lifecycle'),
 ('analysis.decide','owner decision'),
 ('directive.issue','directive'),
 ('assignment.create','assignment lifecycle'),
 ('assignment.acknowledge','assignment lifecycle'),
 ('assignment.start','assignment lifecycle'),
 ('assignment.report_blocked','assignment execution'),
 ('assignment.request_clarification','assignment execution'),
 ('assignment.resolve_blocker','assignment execution'),
 ('assignment.resolve_clarification','assignment execution'),
 ('assignment.submit_result','assignment execution'),
 ('assignment.review_result','assignment review'),
 ('assignment.retry_execution','assignment retry'),
 ('assignment.retry_review','assignment retry'),
 ('process.read','process read'),
 ('process.events.read','process read')
)
  SELECT count(*) INTO broken_links FROM public.governance_authorization_parity_observations p
  LEFT JOIN public.policy_authorization_decisions a ON a.id=p.registry_audit_id
  WHERE p.operation IN (SELECT operation FROM expected_operations)
    AND (p.registry_audit_id IS NULL OR a.id IS NULL OR a.correlation_id IS DISTINCT FROM p.request_id);

  WITH expected_operations(operation,lifecycle_area) AS (VALUES
 ('workflow.start','process lifecycle'),
 ('workflow.advance','process lifecycle'),
 ('process.policy.reauthorize','process lifecycle'),
 ('analysis.decide','owner decision'),
 ('directive.issue','directive'),
 ('assignment.create','assignment lifecycle'),
 ('assignment.acknowledge','assignment lifecycle'),
 ('assignment.start','assignment lifecycle'),
 ('assignment.report_blocked','assignment execution'),
 ('assignment.request_clarification','assignment execution'),
 ('assignment.resolve_blocker','assignment execution'),
 ('assignment.resolve_clarification','assignment execution'),
 ('assignment.submit_result','assignment execution'),
 ('assignment.review_result','assignment review'),
 ('assignment.retry_execution','assignment retry'),
 ('assignment.retry_review','assignment retry'),
 ('process.read','process read'),
 ('process.events.read','process read')
)
  SELECT count(*) INTO duplicate_ids FROM (
    SELECT request_id FROM public.governance_authorization_parity_observations
    WHERE operation IN (SELECT operation FROM expected_operations)
    GROUP BY request_id HAVING count(*)>1) d;

  IF missing_operations IS NOT NULL OR failed_operations IS NOT NULL
     OR missing_branches IS NOT NULL OR broken_links>0 OR duplicate_ids>0 THEN
    RAISE EXCEPTION 'Stage 6.5 E2E acceptance FAILED. missing_operations=[%], non_matching_operations=[%], missing_or_failed_analysis_branches=[%], broken_audit_links=%, duplicate_request_ids=%',
      COALESCE(missing_operations,''),COALESCE(failed_operations,''),COALESCE(missing_branches,''),broken_links,duplicate_ids;
  END IF;
END $$;
