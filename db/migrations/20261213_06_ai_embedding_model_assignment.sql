-- A dedicated singleton assignment keeps embeddings independent from chat roles.
-- The assigned model resolves its provider and credential through ai_models.
BEGIN;

CREATE TABLE IF NOT EXISTS public.ai_embedding_model_assignment (
    singleton boolean PRIMARY KEY DEFAULT TRUE CHECK (singleton = TRUE),
    model_id text NOT NULL REFERENCES public.ai_models(model_id) ON UPDATE CASCADE ON DELETE RESTRICT,
    assigned_by text NOT NULL DEFAULT 'local-user',
    updated_at timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE public.ai_embedding_model_assignment IS
    'Single active embedding model assignment. Provider, endpoint, credential and transport are resolved through the assigned ai_models row and its provider.';

COMMIT;
