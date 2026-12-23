BEGIN;

-- Preserve the existing AI Knowledge Access contract in the universal
-- Policy Registry: active AI roles may read reviewed/canonical internal and
-- public KB resources. Private and all other visibility/status combinations
-- remain denied. No broader/private grant is introduced by this migration.
INSERT INTO public.policy_registry_decision_types (
    decision_type_id, description, outcomes
)
VALUES (
    'kb.read',
    'Решение о чтении конкретного материала базы знаний SisFlow.',
    '["allowed","not_allowed","indeterminate"]'::jsonb
)
ON CONFLICT (decision_type_id) DO NOTHING;

INSERT INTO public.policy_registry_documents (
    policy_id, version, status, document, created_by, published_by, published_at
)
VALUES (
    'sisflow-kb-access', 1, 'published',
    '{
      "policy_id":"sisflow-kb-access",
      "version":1,
      "scope":"kb.read",
      "source":"Existing AI Knowledge Access behavior; explicit Registry projection",
      "rules":[
        {"id":"kb-deny-private","effect":"not_allowed","priority":100,"when":[{"path":"resource.visibility","operator":"equals","value":"private"}],"rationale":"Материалы с visibility=private не входят в разрешённый контур AI Knowledge Access."},
        {"id":"kb-allow-internal-reviewed","effect":"allowed","priority":10,"when":[{"path":"subject.kind","operator":"equals","value":"ai_role"},{"path":"resource.visibility","operator":"equals","value":"internal"},{"path":"resource.status","operator":"equals","value":"reviewed"}],"rationale":"Активная AI-роль может читать проверенный внутренний материал."},
        {"id":"kb-allow-internal-canonical","effect":"allowed","priority":10,"when":[{"path":"subject.kind","operator":"equals","value":"ai_role"},{"path":"resource.visibility","operator":"equals","value":"internal"},{"path":"resource.status","operator":"equals","value":"canonical"}],"rationale":"Активная AI-роль может читать канонический внутренний материал."},
        {"id":"kb-allow-public-reviewed","effect":"allowed","priority":10,"when":[{"path":"subject.kind","operator":"equals","value":"ai_role"},{"path":"resource.visibility","operator":"equals","value":"public"},{"path":"resource.status","operator":"equals","value":"reviewed"}],"rationale":"Активная AI-роль может читать проверенный публичный материал."},
        {"id":"kb-allow-public-canonical","effect":"allowed","priority":10,"when":[{"path":"subject.kind","operator":"equals","value":"ai_role"},{"path":"resource.visibility","operator":"equals","value":"public"},{"path":"resource.status","operator":"equals","value":"canonical"}],"rationale":"Активная AI-роль может читать канонический публичный материал."}
      ]
    }'::jsonb,
    'system-bootstrap', 'system-bootstrap', now()
)
ON CONFLICT (policy_id, version) DO NOTHING;

INSERT INTO public.policy_registry_rule_sets (
    rule_set_id, version, policy_id, policy_version, decision_type_id, scope, metadata
)
VALUES (
    'sisflow-kb-access.default', 1, 'sisflow-kb-access', 1,
    'kb.read', 'kb.read', '{"source":"20261223_01_kb_policy_authorization.sql"}'::jsonb
)
ON CONFLICT (rule_set_id, version) DO NOTHING;

INSERT INTO public.policy_registry_rules (
    rule_set_id, rule_set_version, rule_id, priority, rule_order,
    effect, conditions, rationale, metadata
)
VALUES
    ('sisflow-kb-access.default',1,'kb-deny-private',100,0,'not_allowed',
     '[{"path":"resource.visibility","operator":"equals","value":"private"}]'::jsonb,
     'Материалы с visibility=private не входят в разрешённый контур AI Knowledge Access.','{}'::jsonb),
    ('sisflow-kb-access.default',1,'kb-allow-internal-reviewed',10,1,'allowed',
     '[{"path":"subject.kind","operator":"equals","value":"ai_role"},{"path":"resource.visibility","operator":"equals","value":"internal"},{"path":"resource.status","operator":"equals","value":"reviewed"}]'::jsonb,
     'Активная AI-роль может читать проверенный внутренний материал.','{}'::jsonb),
    ('sisflow-kb-access.default',1,'kb-allow-internal-canonical',10,2,'allowed',
     '[{"path":"subject.kind","operator":"equals","value":"ai_role"},{"path":"resource.visibility","operator":"equals","value":"internal"},{"path":"resource.status","operator":"equals","value":"canonical"}]'::jsonb,
     'Активная AI-роль может читать канонический внутренний материал.','{}'::jsonb),
    ('sisflow-kb-access.default',1,'kb-allow-public-reviewed',10,3,'allowed',
     '[{"path":"subject.kind","operator":"equals","value":"ai_role"},{"path":"resource.visibility","operator":"equals","value":"public"},{"path":"resource.status","operator":"equals","value":"reviewed"}]'::jsonb,
     'Активная AI-роль может читать проверенный публичный материал.','{}'::jsonb),
    ('sisflow-kb-access.default',1,'kb-allow-public-canonical',10,4,'allowed',
     '[{"path":"subject.kind","operator":"equals","value":"ai_role"},{"path":"resource.visibility","operator":"equals","value":"public"},{"path":"resource.status","operator":"equals","value":"canonical"}]'::jsonb,
     'Активная AI-роль может читать канонический публичный материал.','{}'::jsonb)
ON CONFLICT (rule_set_id, rule_set_version, rule_id) DO NOTHING;

INSERT INTO public.policy_registry_publication_history (
    policy_id, policy_version, event_type, actor, details
)
SELECT d.policy_id, d.version, 'document_registered', d.created_by,
       jsonb_build_object('source', '20261223_01_kb_policy_authorization.sql')
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-kb-access' AND d.version=1
  AND NOT EXISTS (
      SELECT 1 FROM public.policy_registry_publication_history h
      WHERE h.policy_id=d.policy_id AND h.policy_version=d.version
        AND h.event_type='document_registered'
  );

INSERT INTO public.policy_registry_publication_history (
    policy_id, policy_version, event_type, actor, details
)
SELECT d.policy_id, d.version, 'published', COALESCE(d.published_by, d.created_by),
       jsonb_build_object('source', '20261223_01_kb_policy_authorization.sql')
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-kb-access' AND d.version=1 AND d.status='published'
  AND NOT EXISTS (
      SELECT 1 FROM public.policy_registry_publication_history h
      WHERE h.policy_id=d.policy_id AND h.policy_version=d.version
        AND h.event_type='published'
  );

COMMIT;
