-- Tighten the all-or-none check for pinned Organization/Policy graph versions.
-- The old CHECK allowed NULL-valued expressions to pass, so every version
-- column must now be explicitly non-NULL when its graph identity is present.
-- VALIDATE deliberately fails if the database already contains partial pins;
-- inspect and repair such rows explicitly rather than silently rewriting them.
ALTER TABLE public.governance_process_instances
    DROP CONSTRAINT IF EXISTS governance_process_authority_versions_all_or_none;

ALTER TABLE public.governance_process_instances
    ADD CONSTRAINT governance_process_authority_versions_all_or_none
    CHECK (
        (
            organization_graph_id IS NULL
            AND organization_version IS NULL
            AND policy_graph_id IS NULL
            AND policy_version IS NULL
        )
        OR
        (
            organization_graph_id IS NOT NULL
            AND organization_version IS NOT NULL
            AND organization_version >= 1
            AND policy_graph_id IS NOT NULL
            AND policy_version IS NOT NULL
            AND policy_version >= 1
        )
    ) NOT VALID;

ALTER TABLE public.governance_process_instances
    VALIDATE CONSTRAINT governance_process_authority_versions_all_or_none;
