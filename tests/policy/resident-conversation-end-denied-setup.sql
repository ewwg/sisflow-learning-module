-- Test fixture only. Use a disposable active conversation, never a live user chat.
-- Run with psql -v conversation_id='<active conversation UUID>'.
\if :{?conversation_id}
\else
  \echo 'ERROR: pass -v conversation_id=<active conversation UUID>'
  \quit 2
\endif

BEGIN;

INSERT INTO public.resident_policy_context (
    user_id,
    representative_role,
    facts,
    source,
    source_ref,
    updated_by,
    updated_at
)
SELECT
    c.user_id,
    c.active_role,
    '{
      "resident.exit_allowed": false,
      "representative.can_end_contact": true,
      "access.exit_allowed": true,
      "procedures.blocking_contact": false
    }'::jsonb,
    'policy-e2e-resident-exit-denied',
    'case://resident-conversation-end/denied-v1',
    'owner',
    now()
FROM public.ai_conversations c
WHERE c.id = :'conversation_id'::uuid
  AND c.lifecycle_status = 'active'
ON CONFLICT (user_id, representative_role)
DO UPDATE SET
    facts = EXCLUDED.facts,
    source = EXCLUDED.source,
    source_ref = EXCLUDED.source_ref,
    updated_by = EXCLUDED.updated_by,
    updated_at = now();

SELECT c.id AS conversation_id, c.user_id, c.active_role, rpc.facts, rpc.source
FROM public.ai_conversations c
JOIN public.resident_policy_context rpc
  ON rpc.user_id = c.user_id
 AND rpc.representative_role = c.active_role
WHERE c.id = :'conversation_id'::uuid
  AND rpc.source = 'policy-e2e-resident-exit-denied';

SELECT EXISTS (
    SELECT 1
    FROM public.ai_conversations c
    JOIN public.resident_policy_context rpc
      ON rpc.user_id = c.user_id
     AND rpc.representative_role = c.active_role
    WHERE c.id = :'conversation_id'::uuid
      AND c.lifecycle_status = 'active'
      AND rpc.source = 'policy-e2e-resident-exit-denied'
      AND rpc.facts->>'resident.exit_allowed' = 'false'
) AS fixture_installed \gset
\if :fixture_installed
\else
  \echo 'ERROR: fixture was not installed; verify conversation ID and active lifecycle.'
  \quit 3
\endif

COMMIT;
