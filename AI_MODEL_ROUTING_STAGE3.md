# SisFlow — Stage 3: unified LLM model routing

## Result

When PostgreSQL is available, every role-aware AI request resolves its model using one path:

`ai_roles.role_id → ai_role_model_assignments.model_id → ai_models.provider_id → ai_providers`

The runtime no longer chooses a provider from a global role-independent setting for role-aware chat requests. The assigned model determines the provider, endpoint, credential reference, and model identifier sent to the provider.

## Credentials

`ai_providers.credential_ref` contains an environment-variable name, never an API key. The variable must be present in the server process environment. The special value `legacy_config` is a temporary migration bridge: it uses the already-loaded legacy `LLM_API_KEY`/`OPENROUTER_API_KEY` configuration held in process memory. Replace it with a named environment variable when configuring providers independently.

Example provider record:

```sql
INSERT INTO public.ai_providers
    (provider_id, name, provider_type, base_url, credential_ref, enabled)
VALUES
    ('openrouter-main', 'OpenRouter main', 'openrouter',
     'https://openrouter.ai/api/v1', 'OPENROUTER_API_KEY', TRUE);
```

Example model and role assignment:

```sql
INSERT INTO public.ai_models
    (model_id, provider_id, name, provider_model_id, parameters, enabled)
VALUES
    ('nemotron-vl', 'openrouter-main', 'Nemotron 3.5 Super VL',
     'nvidia/nemotron-3.5-super-vl:free',
     '{"temperature":0.7,"max_output_tokens":2048}', TRUE);

INSERT INTO public.ai_role_model_assignments (role_id, model_id, assigned_by)
VALUES ('owner', 'nemotron-vl', 'local-user')
ON CONFLICT (role_id) DO UPDATE
SET model_id = EXCLUDED.model_id,
    assigned_by = EXCLUDED.assigned_by,
    updated_at = now();
```

Do not put provider API keys in SQL, role descriptions, model parameters, or logs.

## Legacy configuration bootstrap

On startup, if the legacy LLM configuration is enabled and has a provider, API key, and model, SisFlow imports it into the new catalog:

- creates a `legacy_<provider>` provider with `credential_ref='legacy_config'`;
- registers configured models;
- assigns the first configured model for each built-in role, using the first role-specific model when configured;
- does not overwrite any existing explicit role/model assignment;
- records newly created assignments in `ai_role_events`.

This keeps the existing deployment running after Stage 2 without copying secrets into PostgreSQL. Once per-role assignments are managed directly in the catalog, PostgreSQL becomes the source of truth for role-aware chat routing.

## Runtime behavior

- Missing/disabled role, model, provider, or assignment fails closed; the runtime does not silently fall back to another role's model.
- `openrouter` and `openai-compatible` use the existing OpenAI-compatible transport adapter. Different providers of those protocols are represented by different provider rows, URLs, and credential references.
- Provider credentials are resolved from the server environment at request time.
- Model parameters can override `temperature`, `max_output_tokens`, and `timeout_seconds`; provider settings can supply `proxy` and `timeout_seconds`.
- Embedding requests continue to use the existing dedicated embedding configuration; this stage changes role-aware chat/tool-call routing, not embedding-space configuration.
- The database-free legacy path remains for deployments running without PostgreSQL. With PostgreSQL connected, role-aware chat uses the database resolver.

## Scope boundary

This stage implements runtime resolution, not provider/model administration UI or CRUD endpoints. Those belong to the later management API/UI stage. Provider rows and assignments can be provisioned through the database until then.

## Verification

Focused tests cover role-to-model/provider resolution, provider credential lookup, missing assignments, and service routing. Run with the project's Go 1.26.0 toolchain:

```powershell
go test ./internal/ai ./cmd/server
```

Then run the full suite:

```powershell
go test ./...
```
