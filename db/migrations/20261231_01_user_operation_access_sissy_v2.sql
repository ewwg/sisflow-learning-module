BEGIN;

-- Stage 7.1: bind user-operation authorization to SisFlow's actual learner/user,
-- sissy. The v1 document and normalized rules remain unchanged; its lifecycle
-- status is retired atomically when v2 is published. Existing
-- conversation rows may still use the legacy storage key local-user; that key
-- is accepted only as a data-scope compatibility value, never as principal or subject.
-- Registry publication permits one published document per policy_id. Register v2
-- as draft, validate its projections, then retire v1 and publish v2 atomically.

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM public.policy_registry_documents
                   WHERE policy_id='sisflow-user-operation-access'
                     AND version=1 AND status IN ('published','retired')) THEN
        RAISE EXCEPTION 'published user-operation policy v1 is required before v2 promotion';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.policy_registry_rule_sets
                   WHERE rule_set_id='sisflow-user-operation-access.default'
                     AND version=1 AND policy_version=1) THEN
        RAISE EXCEPTION 'user-operation Rule Set v1 is required before v2 promotion';
    END IF;
    IF (SELECT count(*) FROM public.policy_registry_documents
        WHERE policy_id='sisflow-user-operation-access' AND status='published') <> 1 THEN
        RAISE EXCEPTION 'user-operation policy must have exactly one published version before/after v2 promotion';
    END IF;
    IF EXISTS (SELECT 1 FROM public.policy_registry_documents
               WHERE policy_id='sisflow-user-operation-access'
                 AND status='published' AND version NOT IN (1,2)) THEN
        RAISE EXCEPTION 'unexpected published user-operation policy version; refusing implicit retirement';
    END IF;
END $$;

INSERT INTO public.policy_registry_documents (
    policy_id, version, status, document, created_by
) VALUES (
    'sisflow-user-operation-access', 2, 'draft',
    '{
      "policy_id":"sisflow-user-operation-access",
      "version":2,
      "scope":"user.operation.access",
      "source":"Stage 7.1 subject binding: SisFlow user sissy; server-resolved access-control-constraint-provider facts",
      "rules":[
        {"id":"user-operation-deny-explicit","effect":"not_allowed","priority":100,"when":[{"path":"access_control.explicit_deny","operator":"equals","value":true}],"rationale":"Действующее индивидуальное ограничение доступа прямо запрещает эту операцию над указанным ресурсом."},
        {"id":"user-operation-deny-outside-allowlist","effect":"not_allowed","priority":90,"when":[{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":true},{"path":"access_control.in_allowlist","operator":"equals","value":false}],"rationale":"Ресурс не входит в пересечение действующих ограничительных списков доступа."},
        {"id":"user-operation-allow-unrestricted-baseline","effect":"allowed","priority":10,"when":[{"path":"subject.kind","operator":"equals","value":"user"},{"path":"subject.id","operator":"equals","value":"sissy"},{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":false}],"rationale":"Для пользователя SisFlow sissy нет применимого индивидуального запрета или ограничения allow_only."},
        {"id":"user-operation-allow-within-all-allowlists","effect":"allowed","priority":10,"when":[{"path":"subject.kind","operator":"equals","value":"user"},{"path":"subject.id","operator":"equals","value":"sissy"},{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":true},{"path":"access_control.in_allowlist","operator":"equals","value":true}],"rationale":"Ресурс входит в каждое применимое ограничение allow_only и не совпадает с явным запретом."}
      ]
    }'::jsonb,
    'system-bootstrap'
) ON CONFLICT (policy_id, version) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-user-operation-access'
          AND version=2 AND status IN ('draft','published')
          AND document->>'policy_id'='sisflow-user-operation-access'
          AND document->>'version'='2'
          AND document->>'scope'='user.operation.access'
          AND jsonb_array_length(document->'rules')=4
          AND document::text LIKE '%sissy%'
          AND document::text NOT LIKE '%local-user%'
    ) THEN
        RAISE EXCEPTION 'Stage 7.1 user-operation policy v2 is not registered with the sissy subject contract';
    END IF;
END $$;

INSERT INTO public.policy_registry_rule_sets (
    rule_set_id, version, policy_id, policy_version, decision_type_id, scope, metadata
) VALUES (
    'sisflow-user-operation-access.default', 2,
    'sisflow-user-operation-access', 2,
    'user.operation.access', 'user.operation.access',
    '{"source":"20261231_01_user_operation_access_sissy_v2.sql","subject":"user/sissy","exact_server_resolver":true}'::jsonb
) ON CONFLICT (rule_set_id, version) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_rule_sets
        WHERE rule_set_id='sisflow-user-operation-access.default'
          AND version=2
          AND policy_id='sisflow-user-operation-access'
          AND policy_version=2
          AND decision_type_id='user.operation.access'
          AND scope='user.operation.access'
    ) THEN
        RAISE EXCEPTION 'Stage 7.1 user-operation Rule Set v2 has incompatible metadata';
    END IF;
END $$;

INSERT INTO public.policy_registry_rules (
    rule_set_id, rule_set_version, rule_id, priority, rule_order,
    effect, conditions, rationale, metadata
) VALUES
    ('sisflow-user-operation-access.default',2,'user-operation-deny-explicit',100,0,'not_allowed',
     '[{"path":"access_control.explicit_deny","operator":"equals","value":true}]'::jsonb,
     'Действующее индивидуальное ограничение доступа прямо запрещает эту операцию над указанным ресурсом.','{}'::jsonb),
    ('sisflow-user-operation-access.default',2,'user-operation-deny-outside-allowlist',90,1,'not_allowed',
     '[{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":true},{"path":"access_control.in_allowlist","operator":"equals","value":false}]'::jsonb,
     'Ресурс не входит в пересечение действующих ограничительных списков доступа.','{}'::jsonb),
    ('sisflow-user-operation-access.default',2,'user-operation-allow-unrestricted-baseline',10,2,'allowed',
     '[{"path":"subject.kind","operator":"equals","value":"user"},{"path":"subject.id","operator":"equals","value":"sissy"},{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":false}]'::jsonb,
     'Для пользователя SisFlow sissy нет применимого индивидуального запрета или ограничения allow_only.','{}'::jsonb),
    ('sisflow-user-operation-access.default',2,'user-operation-allow-within-all-allowlists',10,3,'allowed',
     '[{"path":"subject.kind","operator":"equals","value":"user"},{"path":"subject.id","operator":"equals","value":"sissy"},{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":true},{"path":"access_control.in_allowlist","operator":"equals","value":true}]'::jsonb,
     'Ресурс входит в каждое применимое ограничение allow_only и не совпадает с явным запретом.','{}'::jsonb)
ON CONFLICT (rule_set_id, rule_set_version, rule_id) DO NOTHING;

DO $$
BEGIN
    IF (SELECT count(*) FROM public.policy_registry_rules
        WHERE rule_set_id='sisflow-user-operation-access.default'
          AND rule_set_version=2) <> 4 THEN
        RAISE EXCEPTION 'Stage 7.1 user-operation Rule Set v2 must contain exactly four rules';
    END IF;
    IF EXISTS (SELECT 1 FROM public.policy_registry_rules
               WHERE rule_set_id='sisflow-user-operation-access.default'
                 AND rule_set_version=2 AND conditions::text LIKE '%local-user%') THEN
        RAISE EXCEPTION 'user-operation Rule Set v2 must not contain the legacy local-user subject';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.policy_registry_rules
                   WHERE rule_set_id='sisflow-user-operation-access.default'
                     AND rule_set_version=2
                     AND rule_id='user-operation-allow-unrestricted-baseline'
                     AND conditions @> '[{"path":"subject.kind","operator":"equals","value":"user"},{"path":"subject.id","operator":"equals","value":"sissy"}]'::jsonb) THEN
        RAISE EXCEPTION 'user-operation Rule Set v2 baseline rule is not bound to user/sissy';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.policy_registry_rules
                   WHERE rule_set_id='sisflow-user-operation-access.default'
                     AND rule_set_version=2
                     AND rule_id='user-operation-allow-within-all-allowlists'
                     AND conditions @> '[{"path":"subject.kind","operator":"equals","value":"user"},{"path":"subject.id","operator":"equals","value":"sissy"}]'::jsonb) THEN
        RAISE EXCEPTION 'user-operation Rule Set v2 allowlist rule is not bound to user/sissy';
    END IF;
END $$;

INSERT INTO public.policy_registry_publication_history (
    policy_id, policy_version, event_type, actor, details
)
SELECT d.policy_id, d.version, 'document_registered', d.created_by,
       '{"source":"20261231_01_user_operation_access_sissy_v2.sql"}'::jsonb
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-user-operation-access' AND d.version=2
  AND NOT EXISTS (
      SELECT 1 FROM public.policy_registry_publication_history h
      WHERE h.policy_id=d.policy_id AND h.policy_version=d.version
        AND h.event_type='document_registered'
  );

WITH retired AS (
    UPDATE public.policy_registry_documents
       SET status='retired'
     WHERE policy_id='sisflow-user-operation-access'
       AND status='published' AND version<>2
     RETURNING version
)
INSERT INTO public.policy_registry_publication_history (
    policy_id, policy_version, event_type, actor, details
)
SELECT 'sisflow-user-operation-access', version, 'retired', 'system-bootstrap',
       jsonb_build_object('replaced_by_version',2,'source','20261231_01_user_operation_access_sissy_v2.sql')
FROM retired
WHERE NOT EXISTS (
    SELECT 1 FROM public.policy_registry_publication_history h
    WHERE h.policy_id='sisflow-user-operation-access'
      AND h.policy_version=retired.version AND h.event_type='retired'
);

UPDATE public.policy_registry_documents
   SET status='published', published_by='system-bootstrap', published_at=now()
 WHERE policy_id='sisflow-user-operation-access' AND version=2 AND status='draft';

INSERT INTO public.policy_registry_publication_history (
    policy_id, policy_version, event_type, actor, details
)
SELECT d.policy_id, d.version, 'published', COALESCE(d.published_by, d.created_by),
       '{"source":"20261231_01_user_operation_access_sissy_v2.sql"}'::jsonb
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-user-operation-access' AND d.version=2
  AND d.status='published'
  AND NOT EXISTS (
      SELECT 1 FROM public.policy_registry_publication_history h
      WHERE h.policy_id=d.policy_id AND h.policy_version=d.version
        AND h.event_type='published'
  );

DO $$
BEGIN
    IF (SELECT count(*) FROM public.policy_registry_documents
        WHERE policy_id='sisflow-user-operation-access' AND status='published') <> 1 THEN
        RAISE EXCEPTION 'exactly one user-operation policy document must be published';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.policy_registry_documents
                   WHERE policy_id='sisflow-user-operation-access'
                     AND version=2 AND status='published') THEN
        RAISE EXCEPTION 'user-operation policy v2 was not published';
    END IF;
END $$;

COMMIT;
