BEGIN;

-- Stage 7 policy is isolated from Governance pins and the resident-conversation-end policy.
INSERT INTO public.policy_registry_decision_types (
    decision_type_id, description, outcomes
) VALUES (
    'user.operation.access',
    'Решение о доступе local-user к операции над AI-ролью или беседой с учётом индивидуальных ограничений доступа.',
    '["allowed","not_allowed","indeterminate"]'::jsonb
) ON CONFLICT (decision_type_id) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_decision_types
        WHERE decision_type_id='user.operation.access'
          AND outcomes='["allowed","not_allowed","indeterminate"]'::jsonb
    ) THEN
        RAISE EXCEPTION 'Stage 7 user-operation decision type has an incompatible outcome contract';
    END IF;
END $$;

INSERT INTO public.policy_registry_fact_definitions (
    fact_key, value_type, description, owner,
    source_document_id, source_document_version, normative_status, status, metadata
) VALUES
    ('access_control.explicit_deny', 'boolean',
     'Whether an effective explicit deny constraint matches this subject, operation and resource target.',
     'access-control-constraint-provider', 'sisflow-user-operation-access', '1', 'approved', 'active',
     '{"source":"access_control_constraints","server_resolved":true}'::jsonb),
    ('access_control.allowlist_applies', 'boolean',
     'Whether at least one effective allow_only constraint constrains this subject, operation and resource type.',
     'access-control-constraint-provider', 'sisflow-user-operation-access', '1', 'approved', 'active',
     '{"source":"access_control_constraints","server_resolved":true}'::jsonb),
    ('access_control.in_allowlist', 'boolean',
     'Whether this target is admitted by every applicable allow_only constraint after unioning selectors within each constraint.',
     'access-control-constraint-provider', 'sisflow-user-operation-access', '1', 'approved', 'active',
     '{"source":"access_control_constraints","server_resolved":true}'::jsonb)
ON CONFLICT (fact_key) DO NOTHING;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM public.policy_registry_fact_definitions
        WHERE fact_key IN (
            'access_control.explicit_deny',
            'access_control.allowlist_applies',
            'access_control.in_allowlist'
        ) AND (value_type <> 'boolean'
            OR owner <> 'access-control-constraint-provider'
            OR normative_status <> 'approved'
            OR status <> 'active')
    ) THEN
        RAISE EXCEPTION 'Stage 7 access-control fact definitions conflict with the required approved contract';
    END IF;
    IF (SELECT count(*) FROM public.policy_registry_fact_definitions
        WHERE fact_key IN (
            'access_control.explicit_deny',
            'access_control.allowlist_applies',
            'access_control.in_allowlist'
        )) <> 3 THEN
        RAISE EXCEPTION 'Stage 7 access-control fact definitions are incomplete';
    END IF;
END $$;

INSERT INTO public.policy_registry_documents (
    policy_id, version, status, document, created_by, published_by, published_at
) VALUES (
    'sisflow-user-operation-access', 1, 'published',
    '{
      "policy_id":"sisflow-user-operation-access",
      "version":1,
      "scope":"user.operation.access",
      "source":"Stage 7 individual access constraints; trusted access-control-constraint-provider facts",
      "rules":[
        {"id":"user-operation-deny-explicit","effect":"not_allowed","priority":100,"when":[{"path":"access_control.explicit_deny","operator":"equals","value":true}],"rationale":"Действующее индивидуальное ограничение доступа прямо запрещает эту операцию над указанным ресурсом."},
        {"id":"user-operation-deny-outside-allowlist","effect":"not_allowed","priority":90,"when":[{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":true},{"path":"access_control.in_allowlist","operator":"equals","value":false}],"rationale":"Ресурс не входит в пересечение действующих ограничительных списков доступа."},
        {"id":"user-operation-allow-unrestricted-baseline","effect":"allowed","priority":10,"when":[{"path":"subject.kind","operator":"equals","value":"user"},{"path":"subject.id","operator":"equals","value":"local-user"},{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":false}],"rationale":"Для доверенного local-user нет применимого индивидуального запрета или ограничения allow_only."},
        {"id":"user-operation-allow-within-all-allowlists","effect":"allowed","priority":10,"when":[{"path":"subject.kind","operator":"equals","value":"user"},{"path":"subject.id","operator":"equals","value":"local-user"},{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":true},{"path":"access_control.in_allowlist","operator":"equals","value":true}],"rationale":"Ресурс входит в каждое применимое ограничение allow_only и не совпадает с явным запретом."}
      ]
    }'::jsonb,
    'system-bootstrap', 'system-bootstrap', now()
) ON CONFLICT (policy_id, version) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-user-operation-access'
          AND version=1 AND status='published'
          AND document->>'policy_id'='sisflow-user-operation-access'
          AND document->>'version'='1'
          AND document->>'scope'='user.operation.access'
          AND jsonb_array_length(document->'rules')=4
    ) THEN
        RAISE EXCEPTION 'Stage 7 user-operation policy v1 is not published with the expected scope';
    END IF;
END $$;

INSERT INTO public.policy_registry_rule_sets (
    rule_set_id, version, policy_id, policy_version, decision_type_id, scope, metadata
) VALUES (
    'sisflow-user-operation-access.default', 1,
    'sisflow-user-operation-access', 1,
    'user.operation.access', 'user.operation.access',
    '{"source":"20261227_04_user_operation_access_policy.sql","exact_server_resolver":true}'::jsonb
) ON CONFLICT (rule_set_id, version) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_rule_sets
        WHERE rule_set_id='sisflow-user-operation-access.default'
          AND version=1
          AND policy_id='sisflow-user-operation-access'
          AND policy_version=1
          AND decision_type_id='user.operation.access'
          AND scope='user.operation.access'
    ) THEN
        RAISE EXCEPTION 'Stage 7 user-operation Rule Set v1 has incompatible metadata';
    END IF;
END $$;

INSERT INTO public.policy_registry_rules (
    rule_set_id, rule_set_version, rule_id, priority, rule_order,
    effect, conditions, rationale, metadata
) VALUES
    ('sisflow-user-operation-access.default',1,'user-operation-deny-explicit',100,0,'not_allowed',
     '[{"path":"access_control.explicit_deny","operator":"equals","value":true}]'::jsonb,
     'Действующее индивидуальное ограничение доступа прямо запрещает эту операцию над указанным ресурсом.','{}'::jsonb),
    ('sisflow-user-operation-access.default',1,'user-operation-deny-outside-allowlist',90,1,'not_allowed',
     '[{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":true},{"path":"access_control.in_allowlist","operator":"equals","value":false}]'::jsonb,
     'Ресурс не входит в пересечение действующих ограничительных списков доступа.','{}'::jsonb),
    ('sisflow-user-operation-access.default',1,'user-operation-allow-unrestricted-baseline',10,2,'allowed',
     '[{"path":"subject.kind","operator":"equals","value":"user"},{"path":"subject.id","operator":"equals","value":"local-user"},{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":false}]'::jsonb,
     'Для доверенного local-user нет применимого индивидуального запрета или ограничения allow_only.','{}'::jsonb),
    ('sisflow-user-operation-access.default',1,'user-operation-allow-within-all-allowlists',10,3,'allowed',
     '[{"path":"subject.kind","operator":"equals","value":"user"},{"path":"subject.id","operator":"equals","value":"local-user"},{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":true},{"path":"access_control.in_allowlist","operator":"equals","value":true}]'::jsonb,
     'Ресурс входит в каждое применимое ограничение allow_only и не совпадает с явным запретом.','{}'::jsonb)
ON CONFLICT (rule_set_id, rule_set_version, rule_id) DO NOTHING;

DO $$
BEGIN
    IF (SELECT count(*) FROM public.policy_registry_rules
        WHERE rule_set_id='sisflow-user-operation-access.default'
          AND rule_set_version=1) <> 4 THEN
        RAISE EXCEPTION 'Stage 7 user-operation Rule Set v1 must contain exactly four rules';
    END IF;
END $$;

INSERT INTO public.policy_registry_publication_history (
    policy_id, policy_version, event_type, actor, details
)
SELECT d.policy_id, d.version, 'document_registered', d.created_by,
       '{"source":"20261227_04_user_operation_access_policy.sql"}'::jsonb
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-user-operation-access' AND d.version=1
  AND NOT EXISTS (
      SELECT 1 FROM public.policy_registry_publication_history h
      WHERE h.policy_id=d.policy_id AND h.policy_version=d.version
        AND h.event_type='document_registered'
  );

INSERT INTO public.policy_registry_publication_history (
    policy_id, policy_version, event_type, actor, details
)
SELECT d.policy_id, d.version, 'published', COALESCE(d.published_by, d.created_by),
       '{"source":"20261227_04_user_operation_access_policy.sql"}'::jsonb
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-user-operation-access' AND d.version=1
  AND d.status='published'
  AND NOT EXISTS (
      SELECT 1 FROM public.policy_registry_publication_history h
      WHERE h.policy_id=d.policy_id AND h.policy_version=d.version
        AND h.event_type='published'
  );

COMMIT;
