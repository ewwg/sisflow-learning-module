-- Config-managed ownership for declarative LLM catalog synchronization.
-- Rows declared in llm.catalog are upserted at server startup. Rows omitted
-- from config are not deleted. UI-managed entries should use separate IDs.
BEGIN;
ALTER TABLE public.ai_providers
    ADD COLUMN IF NOT EXISTS managed_by_config boolean NOT NULL DEFAULT false;
ALTER TABLE public.ai_models
    ADD COLUMN IF NOT EXISTS managed_by_config boolean NOT NULL DEFAULT false;
ALTER TABLE public.ai_role_model_assignments
    ADD COLUMN IF NOT EXISTS managed_by_config boolean NOT NULL DEFAULT false;
COMMENT ON COLUMN public.ai_providers.managed_by_config IS 'True when the provider row is owned by the declarative llm.catalog configuration.';
COMMENT ON COLUMN public.ai_models.managed_by_config IS 'True when the model row is owned by the declarative llm.catalog configuration.';
COMMENT ON COLUMN public.ai_role_model_assignments.managed_by_config IS 'True when the role/model assignment is owned by the declarative llm.catalog configuration.';
COMMIT;
