-- Remove only the disposable fixture row created by the matching setup script.
-- Run with psql -v conversation_id='<active conversation UUID>'.
\if :{?conversation_id}
\else
  \echo 'ERROR: pass -v conversation_id=<active conversation UUID>'
  \quit 2
\endif

DELETE FROM public.resident_policy_context rpc
USING public.ai_conversations c
WHERE c.id = :'conversation_id'::uuid
  AND rpc.user_id = c.user_id
  AND rpc.representative_role = c.active_role
  AND rpc.source = 'policy-e2e-resident-exit-denied'
  AND rpc.source_ref = 'case://resident-conversation-end/denied-v1';
