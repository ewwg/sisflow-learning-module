# LLM catalog runtime completion

Baseline: `71cd1051aea66c791efb33fef3470ee696bf8d10`.

- Forwards model-specific OpenAI-compatible parameters such as `reasoning`, `top_p`, penalties, response formats, stop sequences and seed.
- Supports provider headers while protecting `Authorization`, `Content-Type` and `Host`.
- Accepts both `max_tokens` and `max_output_tokens` in model parameters.
- Prevents role-specific provider resolution from inheriting legacy global generation and transport defaults.
- Resolves a separate embedding model through the embedding assignment -> model -> provider -> credential chain.
- Applies configured timeouts to chat and embedding requests.
- Replaces the legacy hard-coded role bootstrap list with enabled roles from `ai_roles`.
- Prevents legacy single-provider environment overrides from changing catalog-owned provider/model configuration.
- Adds `20261213_06_ai_embedding_model_assignment.sql` and `embedding_model_id` support in catalog configuration.

`cmd/server/main.go` is updated through a guarded PowerShell replacement rather than included as a full replacement file, because its fetched blob differs from the local snapshot while the required sync condition matches.
