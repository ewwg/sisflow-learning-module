-- Pin the authority graph versions used to authorize each governance process.
-- Existing rows remain NULL and are treated as legacy/unbound processes.
ALTER TABLE public.governance_process_instances
    ADD COLUMN IF NOT EXISTS organization_graph_type TEXT NOT NULL DEFAULT 'organization' CHECK (organization_graph_type = 'organization'),
    ADD COLUMN IF NOT EXISTS organization_graph_id TEXT,
    ADD COLUMN IF NOT EXISTS organization_version INTEGER,
    ADD COLUMN IF NOT EXISTS policy_graph_type TEXT NOT NULL DEFAULT 'policy' CHECK (policy_graph_type = 'policy'),
    ADD COLUMN IF NOT EXISTS policy_graph_id TEXT,
    ADD COLUMN IF NOT EXISTS policy_version INTEGER;

DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='fk_governance_process_organization_graph') THEN
        ALTER TABLE public.governance_process_instances
            ADD CONSTRAINT fk_governance_process_organization_graph
            FOREIGN KEY (organization_graph_type, organization_graph_id, organization_version)
            REFERENCES public.governance_graph_definitions(graph_type, graph_id, version);
    END IF;
END $$;
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='fk_governance_process_policy_graph') THEN
        ALTER TABLE public.governance_process_instances
            ADD CONSTRAINT fk_governance_process_policy_graph
            FOREIGN KEY (policy_graph_type, policy_graph_id, policy_version)
            REFERENCES public.governance_graph_definitions(graph_type, graph_id, version);
    END IF;
END $$;
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='governance_process_authority_versions_all_or_none') THEN
        ALTER TABLE public.governance_process_instances
        ADD CONSTRAINT governance_process_authority_versions_all_or_none
        CHECK (
        (organization_graph_id IS NULL AND organization_version IS NULL AND policy_graph_id IS NULL AND policy_version IS NULL)
        OR
        (organization_graph_id IS NOT NULL AND organization_version >= 1 AND policy_graph_id IS NOT NULL AND policy_version >= 1)
        );
    END IF;
END $$;

-- Authority graph references are immutable after process creation, just like
-- the Workflow Graph version. New authority snapshots require a new process.
CREATE OR REPLACE FUNCTION public.governance_process_graph_version_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.graph_type IS DISTINCT FROM NEW.graph_type
       OR OLD.graph_id IS DISTINCT FROM NEW.graph_id
       OR OLD.graph_version IS DISTINCT FROM NEW.graph_version
       OR OLD.organization_graph_type IS DISTINCT FROM NEW.organization_graph_type
       OR OLD.organization_graph_id IS DISTINCT FROM NEW.organization_graph_id
       OR OLD.organization_version IS DISTINCT FROM NEW.organization_version
       OR OLD.policy_graph_type IS DISTINCT FROM NEW.policy_graph_type
       OR OLD.policy_graph_id IS DISTINCT FROM NEW.policy_graph_id
       OR OLD.policy_version IS DISTINCT FROM NEW.policy_version
       OR OLD.created_by IS DISTINCT FROM NEW.created_by
       OR OLD.created_at IS DISTINCT FROM NEW.created_at THEN
        RAISE EXCEPTION 'governance process graph identity/version is immutable';
    END IF;
    IF OLD.status IN ('completed','cancelled') AND NEW.status IS DISTINCT FROM OLD.status THEN
        RAISE EXCEPTION 'completed/cancelled governance process cannot be reopened';
    END IF;
    RETURN NEW;
END;
$$;

CREATE INDEX IF NOT EXISTS idx_governance_process_authority_versions
    ON public.governance_process_instances(organization_graph_id, organization_version, policy_graph_id, policy_version)
    WHERE organization_graph_id IS NOT NULL;
