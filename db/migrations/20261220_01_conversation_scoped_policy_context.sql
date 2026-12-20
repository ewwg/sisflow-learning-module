BEGIN;

-- Policy facts are scoped to a single resident conversation. The legacy
-- resident_policy_context table remains available for compatibility, but is
-- no longer read by the conversation-end Policy Engine.
CREATE TABLE IF NOT EXISTS public.conversation_policy_context (
    conversation_id uuid PRIMARY KEY REFERENCES public.ai_conversations(id) ON DELETE CASCADE,
    user_id text NOT NULL,
    representative_role text NOT NULL,
    facts jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(facts) = 'object'),
    fact_sources jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(fact_sources) = 'object'),
    source text NOT NULL,
    source_ref text NOT NULL DEFAULT '',
    updated_by text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (length(btrim(user_id)) > 0),
    CHECK (length(btrim(representative_role)) > 0),
    CHECK (length(btrim(source)) > 0),
    CHECK (length(btrim(updated_by)) > 0)
);

CREATE INDEX IF NOT EXISTS idx_conversation_policy_context_identity
    ON public.conversation_policy_context(user_id, representative_role);

COMMENT ON TABLE public.conversation_policy_context IS
    'Server-maintained policy facts scoped to one ai_conversations row. Never populate from model-generated or resident-authored chat text.';

-- The policy itself has already been approved. This migration synchronizes
-- the Fact Registry metadata; it does not create or imply domain fact providers.
UPDATE public.policy_registry_fact_definitions
SET normative_status = 'approved',
    source_document_version = '1.0.0',
    updated_at = now()
WHERE source_document_id = 'chat-interaction-policy'
  AND fact_key IN (
      'resident.exit_allowed',
      'representative.can_end_contact',
      'access.exit_allowed',
      'procedures.blocking_contact'
  );

COMMIT;
