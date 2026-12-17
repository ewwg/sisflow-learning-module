-- Ensure the Owner's user-facing chat receives the built-in Governance tool.
-- Tool execution remains subject to the pinned Organization, Policy and Workflow graphs.
BEGIN;

UPDATE public.ai_connectors
SET enabled = TRUE,
    updated_at = now()
WHERE connector_id = 'governance_execute'
  AND handler_key = 'governance_execute';

INSERT INTO public.ai_role_connector_assignments
    (role_id, connector_id, enabled, assigned_by)
SELECT r.role_id, c.connector_id, TRUE, 'migration:20261218_01'
FROM public.ai_roles r
JOIN public.ai_connectors c
  ON c.connector_id = 'governance_execute'
 AND c.handler_key = 'governance_execute'
WHERE r.role_id = 'owner'
  AND r.enabled = TRUE
  AND c.enabled = TRUE
ON CONFLICT (role_id, connector_id) DO UPDATE
SET enabled = TRUE,
    assigned_by = 'migration:20261218_01';

COMMIT;
