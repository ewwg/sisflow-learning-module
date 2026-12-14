-- SisFlow Governance Graph Foundation v1.
-- Definitions are immutable by version. Publishing changes lifecycle metadata only.
CREATE TABLE IF NOT EXISTS public.governance_graph_definitions (
    id BIGSERIAL PRIMARY KEY,
    graph_type TEXT NOT NULL CHECK (graph_type IN ('organization','workflow','policy')),
    graph_id TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version >= 1),
    contract_version INTEGER NOT NULL CHECK (contract_version = 1),
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published','retired')),
    definition JSONB NOT NULL,
    checksum CHAR(64) NOT NULL,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_by TEXT,
    published_at TIMESTAMPTZ,
    UNIQUE (graph_type, graph_id, version),
    UNIQUE (graph_type, graph_id, version, id)
);
CREATE INDEX IF NOT EXISTS idx_governance_graph_definitions_lookup
    ON public.governance_graph_definitions(graph_type, graph_id, version DESC);
CREATE INDEX IF NOT EXISTS idx_governance_graph_definitions_status
    ON public.governance_graph_definitions(status, graph_type);

CREATE OR REPLACE FUNCTION public.governance_graph_definition_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.graph_type IS DISTINCT FROM NEW.graph_type
       OR OLD.graph_id IS DISTINCT FROM NEW.graph_id
       OR OLD.version IS DISTINCT FROM NEW.version
       OR OLD.contract_version IS DISTINCT FROM NEW.contract_version
       OR OLD.definition IS DISTINCT FROM NEW.definition
       OR OLD.checksum IS DISTINCT FROM NEW.checksum
       OR OLD.created_by IS DISTINCT FROM NEW.created_by
       OR OLD.created_at IS DISTINCT FROM NEW.created_at THEN
        RAISE EXCEPTION 'governance graph definition is immutable; create a new version';
    END IF;
    IF OLD.status = 'published' AND NEW.status NOT IN ('published','retired') THEN
        RAISE EXCEPTION 'published governance graph cannot return to draft';
    END IF;
    IF OLD.status = 'retired' AND NEW.status <> 'retired' THEN
        RAISE EXCEPTION 'retired governance graph cannot be reactivated';
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_graph_definition_immutable ON public.governance_graph_definitions;
CREATE TRIGGER trg_governance_graph_definition_immutable
    BEFORE UPDATE ON public.governance_graph_definitions
    FOR EACH ROW EXECUTE FUNCTION public.governance_graph_definition_immutable();

CREATE TABLE IF NOT EXISTS public.governance_graph_events (
    id BIGSERIAL PRIMARY KEY,
    graph_type TEXT NOT NULL,
    graph_id TEXT NOT NULL,
    graph_version INTEGER NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type IN ('graph_draft_created','graph_published','graph_retired')),
    actor_id TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (graph_type, graph_id, graph_version)
        REFERENCES public.governance_graph_definitions(graph_type, graph_id, version)
);
CREATE INDEX IF NOT EXISTS idx_governance_graph_events_lookup
    ON public.governance_graph_events(graph_type, graph_id, graph_version, created_at DESC);

CREATE OR REPLACE FUNCTION public.governance_graph_event_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'governance graph events are append-only';
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_graph_event_immutable ON public.governance_graph_events;
CREATE TRIGGER trg_governance_graph_event_immutable
    BEFORE UPDATE OR DELETE ON public.governance_graph_events
    FOR EACH ROW EXECUTE FUNCTION public.governance_graph_event_immutable();

CREATE TABLE IF NOT EXISTS public.governance_process_instances (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    graph_type TEXT NOT NULL DEFAULT 'workflow' CHECK (graph_type = 'workflow'),
    graph_id TEXT NOT NULL,
    graph_version INTEGER NOT NULL,
    current_node TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running','completed','blocked','cancelled')),
    context JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (graph_type, graph_id, graph_version)
        REFERENCES public.governance_graph_definitions(graph_type, graph_id, version)
);
CREATE INDEX IF NOT EXISTS idx_governance_process_instances_graph
    ON public.governance_process_instances(graph_type, graph_id, graph_version, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_governance_process_instances_status
    ON public.governance_process_instances(status, updated_at DESC);

CREATE OR REPLACE FUNCTION public.governance_process_graph_version_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.graph_type IS DISTINCT FROM NEW.graph_type
       OR OLD.graph_id IS DISTINCT FROM NEW.graph_id
       OR OLD.graph_version IS DISTINCT FROM NEW.graph_version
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
DROP TRIGGER IF EXISTS trg_governance_process_graph_version_immutable ON public.governance_process_instances;
CREATE TRIGGER trg_governance_process_graph_version_immutable
    BEFORE UPDATE ON public.governance_process_instances
    FOR EACH ROW EXECUTE FUNCTION public.governance_process_graph_version_immutable();

CREATE TABLE IF NOT EXISTS public.governance_process_events (
    id BIGSERIAL PRIMARY KEY,
    process_id UUID NOT NULL REFERENCES public.governance_process_instances(id) ON DELETE RESTRICT,
    event_type TEXT NOT NULL CHECK (event_type IN ('process_started','transition_resolved','process_completed','process_blocked','clarification_requested','result_submitted')),
    actor_id TEXT NOT NULL,
    from_node TEXT,
    to_node TEXT,
    command TEXT,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_governance_process_events_process
    ON public.governance_process_events(process_id, created_at, id);

CREATE OR REPLACE FUNCTION public.governance_process_event_immutable()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'governance process events are append-only';
END;
$$;
DROP TRIGGER IF EXISTS trg_governance_process_event_immutable ON public.governance_process_events;
CREATE TRIGGER trg_governance_process_event_immutable
    BEFORE UPDATE OR DELETE ON public.governance_process_events
    FOR EACH ROW EXECUTE FUNCTION public.governance_process_event_immutable();
