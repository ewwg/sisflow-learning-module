BEGIN;

-- Stage 7.1 correction: bind user-operation authorization to the actual
-- Organization Graph participant sissy, not the generic user/local-user key.
-- v1 and v2 remain immutable historical documents; v2 is retired atomically
-- when v3 is published. No constraints, conversations, or audit rows are moved.

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-user-operation-access'
          AND version=2 AND status='published'
    ) THEN
        RAISE EXCEPTION 'published user-operation policy v2 is required before v3 promotion';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_rule_sets
        WHERE rule_set_id='sisflow-user-operation-access.default'
          AND version=2 AND policy_version=2
    ) THEN
        RAISE EXCEPTION 'user-operation Rule Set v2 is required before v3 promotion';
    END IF;
    IF (SELECT count(*) FROM public.policy_registry_documents
        WHERE policy_id='sisflow-user-operation-access' AND status='published') <> 1 THEN
        RAISE EXCEPTION 'user-operation policy must have exactly one published version before v3 promotion';
    END IF;
    IF EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-user-operation-access'
          AND status='published' AND version NOT IN (2,3)
    ) THEN
        RAISE EXCEPTION 'unexpected published user-operation policy version; refusing implicit retirement';
    END IF;
    IF EXISTS (
        SELECT 1 FROM public.access_control_constraints
        WHERE subject_kind='user' AND subject_id='sissy'
          AND status='active' AND valid_from<=now()
          AND (valid_until IS NULL OR valid_until>now())
    ) THEN
        RAISE EXCEPTION 'active user/sissy constraints exist; review and explicitly reconcile them before v3 promotion';
    END IF;
    IF NOT EXISTS (
        SELECT 1
        FROM public.governance_graph_definitions
        WHERE graph_type='organization'
          AND graph_id='sisflow-organization'
          AND status='published'
          AND definition->'definition'->'participants' @>
              '[{"id":"sissy","kind":"human","status":"active"}]'::jsonb
          AND definition->'definition'->'role_assignments' @>
              '[{"participant_id":"sissy","role_id":"learner","status":"active"}]'::jsonb
    ) THEN
        RAISE EXCEPTION 'published Organization Graph does not confirm active human learner sissy';
    END IF;
END $$;

INSERT INTO public.policy_registry_documents (
    policy_id, version, status, document, created_by
) VALUES (
    'sisflow-user-operation-access', 3, 'draft',
    '{
      "policy_id":"sisflow-user-operation-access",
      "version":3,
      "scope":"user.operation.access",
      "source":"Stage 7.1 corrected subject binding: active Organization Graph participant sissy with learner role",
      "rules":[
        {"id":"user-operation-deny-explicit","effect":"not_allowed","priority":100,"when":[{"path":"access_control.explicit_deny","operator":"equals","value":true}],"rationale":"Действующее индивидуальное ограничение доступа прямо запрещает эту операцию над указанным ресурсом."},
        {"id":"user-operation-deny-outside-allowlist","effect":"not_allowed","priority":90,"when":[{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":true},{"path":"access_control.in_allowlist","operator":"equals","value":false}],"rationale":"Ресурс не входит в пересечение действующих ограничительных списков доступа."},
        {"id":"user-operation-allow-unrestricted-baseline","effect":"allowed","priority":10,"when":[{"path":"subject.kind","operator":"equals","value":"participant"},{"path":"subject.id","operator":"equals","value":"sissy"},{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":false}],"rationale":"Для активного участника SisFlow sissy с ролью learner нет применимого индивидуального запрета или ограничения allow_only."},
        {"id":"user-operation-allow-within-all-allowlists","effect":"allowed","priority":10,"when":[{"path":"subject.kind","operator":"equals","value":"participant"},{"path":"subject.id","operator":"equals","value":"sissy"},{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":true},{"path":"access_control.in_allowlist","operator":"equals","value":true}],"rationale":"Ресурс входит в каждое применимое ограничение allow_only и не совпадает с явным запретом."}
      ]
    }'::jsonb,
    'system-bootstrap'
) ON CONFLICT (policy_id, version) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-user-operation-access'
          AND version=3 AND status IN ('draft','published')
          AND document->>'policy_id'='sisflow-user-operation-access'
          AND document->>'version'='3'
          AND document->>'scope'='user.operation.access'
          AND jsonb_array_length(document->'rules')=4
          AND document::text LIKE '%participant%'
          AND document::text LIKE '%sissy%'
          AND document::text NOT LIKE '%local-user%'
          AND NOT EXISTS (
              SELECT 1
              FROM jsonb_array_elements(document->'rules') AS rules(rule_json)
              CROSS JOIN LATERAL jsonb_array_elements(COALESCE(rule_json->'when','[]'::jsonb)) AS conditions(condition_json)
              WHERE condition_json->>'path'='subject.kind'
                AND condition_json->>'value'<>'participant'
          )
    ) THEN
        RAISE EXCEPTION 'user-operation policy v3 does not contain the participant/sissy subject contract';
    END IF;
END $$;

INSERT INTO public.policy_registry_rule_sets (
    rule_set_id, version, policy_id, policy_version, decision_type_id, scope, metadata
) VALUES (
    'sisflow-user-operation-access.default', 3,
    'sisflow-user-operation-access', 3,
    'user.operation.access', 'user.operation.access',
    '{"source":"20261231_02_user_operation_access_participant_sissy_v3.sql","subject":"participant/sissy","organization_graph_resolved":true}'::jsonb
) ON CONFLICT (rule_set_id, version) DO NOTHING;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_rule_sets
        WHERE rule_set_id='sisflow-user-operation-access.default'
          AND version=3 AND policy_id='sisflow-user-operation-access'
          AND policy_version=3 AND decision_type_id='user.operation.access'
          AND scope='user.operation.access'
    ) THEN
        RAISE EXCEPTION 'user-operation Rule Set v3 has incompatible metadata';
    END IF;
END $$;

INSERT INTO public.policy_registry_rules (
    rule_set_id, rule_set_version, rule_id, priority, rule_order,
    effect, conditions, rationale, metadata
) VALUES
    ('sisflow-user-operation-access.default',3,'user-operation-deny-explicit',100,0,'not_allowed',
     '[{"path":"access_control.explicit_deny","operator":"equals","value":true}]'::jsonb,
     'Действующее индивидуальное ограничение доступа прямо запрещает эту операцию над указанным ресурсом.','{}'::jsonb),
    ('sisflow-user-operation-access.default',3,'user-operation-deny-outside-allowlist',90,1,'not_allowed',
     '[{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":true},{"path":"access_control.in_allowlist","operator":"equals","value":false}]'::jsonb,
     'Ресурс не входит в пересечение действующих ограничительных списков доступа.','{}'::jsonb),
    ('sisflow-user-operation-access.default',3,'user-operation-allow-unrestricted-baseline',10,2,'allowed',
     '[{"path":"subject.kind","operator":"equals","value":"participant"},{"path":"subject.id","operator":"equals","value":"sissy"},{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":false}]'::jsonb,
     'Для активного участника SisFlow sissy с ролью learner нет применимого индивидуального запрета или ограничения allow_only.','{}'::jsonb),
    ('sisflow-user-operation-access.default',3,'user-operation-allow-within-all-allowlists',10,3,'allowed',
     '[{"path":"subject.kind","operator":"equals","value":"participant"},{"path":"subject.id","operator":"equals","value":"sissy"},{"path":"access_control.explicit_deny","operator":"equals","value":false},{"path":"access_control.allowlist_applies","operator":"equals","value":true},{"path":"access_control.in_allowlist","operator":"equals","value":true}]'::jsonb,
     'Ресурс входит в каждое применимое ограничение allow_only и не совпадает с явным запретом.','{}'::jsonb)
ON CONFLICT (rule_set_id, rule_set_version, rule_id) DO NOTHING;

DO $$
BEGIN
    IF (SELECT count(*) FROM public.policy_registry_rules
        WHERE rule_set_id='sisflow-user-operation-access.default'
          AND rule_set_version=3) <> 4 THEN
        RAISE EXCEPTION 'user-operation Rule Set v3 must contain exactly four rules';
    END IF;
    IF EXISTS (
        SELECT 1 FROM public.policy_registry_rules
        WHERE rule_set_id='sisflow-user-operation-access.default'
          AND rule_set_version=3
          AND (
              conditions::text LIKE '%local-user%'
              OR conditions @> '[{"path":"subject.kind","operator":"equals","value":"user"}]'::jsonb
          )
    ) THEN
        RAISE EXCEPTION 'user-operation Rule Set v3 contains a legacy or incorrect subject kind';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_rules
        WHERE rule_set_id='sisflow-user-operation-access.default'
          AND rule_set_version=3
          AND rule_id='user-operation-allow-unrestricted-baseline'
          AND conditions @> '[{"path":"subject.kind","operator":"equals","value":"participant"},{"path":"subject.id","operator":"equals","value":"sissy"}]'::jsonb
    ) THEN
        RAISE EXCEPTION 'user-operation Rule Set v3 baseline is not bound to participant/sissy';
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_rules
        WHERE rule_set_id='sisflow-user-operation-access.default'
          AND rule_set_version=3
          AND rule_id='user-operation-allow-within-all-allowlists'
          AND conditions @> '[{"path":"subject.kind","operator":"equals","value":"participant"},{"path":"subject.id","operator":"equals","value":"sissy"}]'::jsonb
    ) THEN
        RAISE EXCEPTION 'user-operation Rule Set v3 allowlist is not bound to participant/sissy';
    END IF;
END $$;

INSERT INTO public.policy_registry_publication_history (
    policy_id, policy_version, event_type, actor, details
)
SELECT d.policy_id, d.version, 'document_registered', d.created_by,
       '{"source":"20261231_02_user_operation_access_participant_sissy_v3.sql"}'::jsonb
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-user-operation-access' AND d.version=3
  AND NOT EXISTS (
      SELECT 1 FROM public.policy_registry_publication_history h
      WHERE h.policy_id=d.policy_id AND h.policy_version=d.version
        AND h.event_type='document_registered'
  );

WITH retired AS (
    UPDATE public.policy_registry_documents
       SET status='retired'
     WHERE policy_id='sisflow-user-operation-access'
       AND status='published' AND version<>3
     RETURNING version
)
INSERT INTO public.policy_registry_publication_history (
    policy_id, policy_version, event_type, actor, details
)
SELECT 'sisflow-user-operation-access', version, 'retired', 'system-bootstrap',
       jsonb_build_object('replaced_by_version',3,'source','20261231_02_user_operation_access_participant_sissy_v3.sql')
FROM retired
WHERE NOT EXISTS (
    SELECT 1 FROM public.policy_registry_publication_history h
    WHERE h.policy_id='sisflow-user-operation-access'
      AND h.policy_version=retired.version AND h.event_type='retired'
);

UPDATE public.policy_registry_documents
   SET status='published', published_by='system-bootstrap', published_at=now()
 WHERE policy_id='sisflow-user-operation-access' AND version=3 AND status='draft';

INSERT INTO public.policy_registry_publication_history (
    policy_id, policy_version, event_type, actor, details
)
SELECT d.policy_id, d.version, 'published', COALESCE(d.published_by, d.created_by),
       '{"source":"20261231_02_user_operation_access_participant_sissy_v3.sql"}'::jsonb
FROM public.policy_registry_documents d
WHERE d.policy_id='sisflow-user-operation-access' AND d.version=3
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
    IF NOT EXISTS (
        SELECT 1 FROM public.policy_registry_documents
        WHERE policy_id='sisflow-user-operation-access'
          AND version=3 AND status='published'
    ) THEN
        RAISE EXCEPTION 'user-operation policy v3 was not published';
    END IF;
END $$;

COMMIT;
