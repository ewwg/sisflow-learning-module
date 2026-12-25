-- SisFlow Governance: retire legacy processes pinned to Policy Graph v8 and v11.
-- Explicit one-time operational migration. Historical pins and append-only
-- process event history are preserved.

BEGIN;

-- Prevent concurrent process/event writes while extending the event whitelist
-- and retiring the selected process instances.
LOCK TABLE public.governance_process_instances IN SHARE ROW EXCLUSIVE MODE;
LOCK TABLE public.governance_process_events IN SHARE ROW EXCLUSIVE MODE;

-- Preserve every value in the currently deployed CHECK constraint and add
-- process_retired. In particular, keep the newer event types already present
-- in this database: process_policy_reauthorized and analysis_decision_recorded.
ALTER TABLE public.governance_process_events
    DROP CONSTRAINT IF EXISTS governance_process_events_event_type_check;
ALTER TABLE public.governance_process_events
    ADD CONSTRAINT governance_process_events_event_type_check
    CHECK (event_type IN (
        'process_started',
        'transition_resolved',
        'process_completed',
        'process_blocked',
        'clarification_requested',
        'result_submitted',
        'process_policy_reauthorized',
        'analysis_decision_recorded',
        'process_retired'
    ));

-- Retire all still-active processes bound to the two obsolete policy versions.
-- Completed/cancelled processes are terminal and remain unchanged.
WITH retired AS (
    UPDATE public.governance_process_instances
       SET status = 'cancelled',
           updated_at = clock_timestamp(),
           context = COALESCE(context, '{}'::jsonb) || jsonb_build_object(
               'legacy_retirement', jsonb_build_object(
                   'reason', 'legacy_process_retired',
                   'policy_graph_id', policy_graph_id,
                   'policy_version', policy_version,
                   'retired_by', 'local-user',
                   'retired_at', clock_timestamp(),
                   'note', 'Legacy process retired by explicit owner decision; historical policy pin was not rewritten.'
               )
           )
     WHERE graph_type = 'workflow'
       AND policy_graph_id = 'sisflow-ai-governance-policy'
       AND policy_version IN (8, 11)
       AND status IN ('running', 'blocked')
    RETURNING id, current_node, graph_id, graph_version,
              policy_graph_id, policy_version
), recorded AS (
    INSERT INTO public.governance_process_events (
        process_id, event_type, actor_id, from_node, to_node, command, metadata
    )
    SELECT id,
           'process_retired',
           'local-user',
           current_node,
           current_node,
           'legacy_process_retire',
           jsonb_build_object(
               'reason', 'legacy_process_retired',
               'policy_graph_id', policy_graph_id,
               'policy_version', policy_version,
               'workflow_graph_id', graph_id,
               'workflow_graph_version', graph_version,
               'historical_policy_pin_preserved', true
           )
      FROM retired
    RETURNING process_id
)
SELECT
    (SELECT count(*) FROM retired) AS processes_retired,
    (SELECT count(*) FROM recorded) AS retirement_events_written;

-- Final state summary for the two retired policy versions.
SELECT policy_version,
       status,
       count(*) AS process_count
  FROM public.governance_process_instances
 WHERE graph_type = 'workflow'
   AND policy_graph_id = 'sisflow-ai-governance-policy'
   AND policy_version IN (8, 11)
 GROUP BY policy_version, status
 ORDER BY policy_version, status;

COMMIT;
