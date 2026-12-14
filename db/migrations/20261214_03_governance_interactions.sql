-- Persistent, graph-authorized communication between arbitrary Governance participants.
CREATE TABLE IF NOT EXISTS public.governance_interactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    interaction_type TEXT NOT NULL CHECK (interaction_type IN ('message','request','recommendation','consultation','report')),
    status TEXT NOT NULL DEFAULT 'delivered' CHECK (status IN ('delivered','open','responded','closed')),
    process_id UUID REFERENCES public.governance_process_instances(id) ON DELETE RESTRICT,
    related_id UUID REFERENCES public.governance_interactions(id) ON DELETE RESTRICT,
    sender_id TEXT NOT NULL,
    recipient_id TEXT NOT NULL,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 240),
    body TEXT NOT NULL CHECK (length(trim(body)) BETWEEN 1 AND 20000),
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    organization_graph_id TEXT NOT NULL,
    organization_version INTEGER NOT NULL CHECK (organization_version > 0),
    policy_graph_id TEXT NOT NULL,
    policy_version INTEGER NOT NULL CHECK (policy_version > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (sender_id <> recipient_id)
);
CREATE INDEX IF NOT EXISTS idx_governance_interactions_sender ON public.governance_interactions(sender_id,created_at DESC,id DESC);
CREATE INDEX IF NOT EXISTS idx_governance_interactions_recipient ON public.governance_interactions(recipient_id,created_at DESC,id DESC);
CREATE INDEX IF NOT EXISTS idx_governance_interactions_process ON public.governance_interactions(process_id,created_at DESC) WHERE process_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_governance_interactions_related ON public.governance_interactions(related_id) WHERE related_id IS NOT NULL;

CREATE OR REPLACE FUNCTION public.governance_interaction_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'Governance interactions are append-only';
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_interaction_immutable ON public.governance_interactions;
CREATE TRIGGER trg_governance_interaction_immutable
    BEFORE UPDATE OR DELETE ON public.governance_interactions
    FOR EACH ROW EXECUTE FUNCTION public.governance_interaction_immutable();
