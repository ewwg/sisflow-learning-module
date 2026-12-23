BEGIN;

INSERT INTO public.policy_registry_decision_types (decision_type_id, description, outcomes)
VALUES ('ai_memory.read', 'Решение о чтении конкретной записи долговременной памяти AI.',
        '["allowed","not_allowed","indeterminate"]'::jsonb)
ON CONFLICT (decision_type_id) DO NOTHING;

INSERT INTO public.policy_registry_documents (
    policy_id, version, status, document, created_by, published_by, published_at
)
VALUES (
    'sisflow-ai-memory-access', 1, 'published',
    '{
      "policy_id":"sisflow-ai-memory-access",
      "version":1,
      "scope":"ai_memory.read",
      "source":"Shared AI Memory read access; all active AI roles have equal access",
      "rules":[
        {"id":"ai-memory-allow-active-role-active-record","effect":"allowed","priority":10,
         "when":[
           {"path":"subject.kind","operator":"equals","value":"ai_role"},
           {"path":"resource.status","operator":"equals","value":"active"},
           {"path":"resource.not_expired","operator":"equals","value":true}
         ],
         "rationale":"Любая активная AI-роль может читать активную и не просроченную запись общей долговременной памяти."}
      ]
    }'::jsonb,
    'system-bootstrap', 'system-bootstrap', now()
)
ON CONFLICT (policy_id, version) DO NOTHING;

INSERT INTO public.policy_registry_rule_sets (
    rule_set_id, version, policy_id, policy_version, decision_type_id, scope, metadata
)
VALUES (
    'sisflow-ai-memory-access.default', 1, 'sisflow-ai-memory-access', 1,
    'ai_memory.read', 'ai_memory.read',
    '{"source":"20261223_02_ai_memory_policy_authorization.sql"}'::jsonb
)
ON CONFLICT (rule_set_id, version) DO NOTHING;

INSERT INTO public.policy_registry_rules (
    rule_set_id, rule_set_version, rule_id, priority, rule_order,
    effect, conditions, rationale, metadata
)
VALUES (
    'sisflow-ai-memory-access.default', 1, 'ai-memory-allow-active-role-active-record', 10, 0,
    'allowed',
    '[{"path":"subject.kind","operator":"equals","value":"ai_role"},
      {"path":"resource.status","operator":"equals","value":"active"},
      {"path":"resource.not_expired","operator":"equals","value":true}]'::jsonb,
    'Любая активная AI-роль может читать активную и не просроченную запись общей долговременной памяти.',
    '{}'::jsonb
)
ON CONFLICT (rule_set_id, rule_set_version, rule_id) DO NOTHING;

INSERT INTO public.policy_registry_publication_history (policy_id, policy_version, event_type, actor, details)
SELECT d.policy_id, d.version, 'document_registered', d.created_by,
       jsonb_build_object('source', '20261223_02_ai_memory_policy_authorization.sql')
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-ai-memory-access' AND d.version=1
  AND NOT EXISTS (
      SELECT 1 FROM public.policy_registry_publication_history h
      WHERE h.policy_id=d.policy_id AND h.policy_version=d.version
        AND h.event_type='document_registered'
  );

INSERT INTO public.policy_registry_publication_history (policy_id, policy_version, event_type, actor, details)
SELECT d.policy_id, d.version, 'published', COALESCE(d.published_by, d.created_by),
       jsonb_build_object('source', '20261223_02_ai_memory_policy_authorization.sql')
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-ai-memory-access' AND d.version=1 AND d.status='published'
  AND NOT EXISTS (
      SELECT 1 FROM public.policy_registry_publication_history h
      WHERE h.policy_id=d.policy_id AND h.policy_version=d.version
        AND h.event_type='published'
  );

COMMIT;
