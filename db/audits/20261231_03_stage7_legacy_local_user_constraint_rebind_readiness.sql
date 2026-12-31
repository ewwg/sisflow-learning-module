-- Stage 7.2 read-only acceptance audit.
SELECT 'effective local-user constraints have participant/sissy replacements' AS check_name,
       CASE WHEN NOT EXISTS (
           SELECT 1
           FROM public.access_control_constraints source
           WHERE source.subject_kind='user' AND source.subject_id='local-user'
             AND source.status='active' AND source.valid_from<=now()
             AND (source.valid_until IS NULL OR source.valid_until>now())
             AND NOT EXISTS (
                 SELECT 1
                 FROM public.access_control_constraint_legacy_migrations link
                 JOIN public.access_control_constraints target
                   ON target.id=link.target_constraint_id
                 WHERE link.source_constraint_id=source.id
                   AND target.subject_kind='participant'
                   AND target.subject_id='sissy'
                   AND target.status='active'
                   AND target.valid_from<=now()
                   AND (target.valid_until IS NULL OR target.valid_until>now())
                   AND NOT EXISTS (
                       SELECT 1
                       FROM public.access_control_constraint_rules sr
                       WHERE sr.constraint_id=source.id
                         AND NOT EXISTS (
                             SELECT 1 FROM public.access_control_constraint_rules tr
                             WHERE tr.constraint_id=target.id
                               AND tr.operation_id=sr.operation_id
                               AND tr.resource_type=sr.resource_type
                               AND tr.selector_type=sr.selector_type
                               AND tr.selector_value=sr.selector_value
                               AND tr.effect=sr.effect
                         )
                   )
             )
       ) THEN 'PASS' ELSE 'FAIL' END AS status,
       'Legacy rows remain untouched; active enforcement is duplicated under participant/sissy' AS details
UNION ALL
SELECT 'no active generic user/sissy constraints',
       CASE WHEN NOT EXISTS (
           SELECT 1 FROM public.access_control_constraints
           WHERE subject_kind='user' AND subject_id='sissy'
             AND status='active' AND valid_from<=now()
             AND (valid_until IS NULL OR valid_until>now())
       ) THEN 'PASS' ELSE 'FAIL' END,
       'Any such rows require explicit reconciliation; migration does not rewrite them'
UNION ALL
SELECT 'legacy migration links are append-only',
       CASE WHEN EXISTS (
           SELECT 1 FROM pg_trigger
           WHERE tgrelid=to_regclass('public.access_control_constraint_legacy_migrations')
             AND tgname='trg_access_control_legacy_migrations_append_only'
             AND NOT tgisinternal
       ) THEN 'PASS' ELSE 'FAIL' END,
       'Source-to-target provenance is immutable';
