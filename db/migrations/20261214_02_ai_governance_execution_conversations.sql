-- Bind each Governance dispatch execution to one ordinary persistent SisFlow
-- AI conversation. Retries reuse the same conversation instead of creating
-- parallel chat histories for one execution cycle.
CREATE UNIQUE INDEX IF NOT EXISTS idx_ai_conversations_governance_execution
    ON public.ai_conversations ((state->'governance_assignment'->>'execution_id'))
    WHERE state ? 'governance_assignment';

COMMENT ON INDEX public.idx_ai_conversations_governance_execution IS
     'One persistent AI conversation per Governance dispatch execution ID.';
