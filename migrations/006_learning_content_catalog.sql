-- 006_learning_content_catalog.sql
--
-- SisFlow canonical content catalog.
-- This migration is additive: it does not modify user progress, History,
-- legacy Skill runtime tables, or existing course files.
--
-- Canonical hierarchy:
--   Skill -> Concept -> Evidence -> Evidence levels
-- Content execution:
--   Mechanic + MechanicCapability + Variant
--
-- Apply after 005_learning_persistence.sql.

BEGIN;

CREATE TABLE IF NOT EXISTS public.learning_concepts (
    id                  text PRIMARY KEY,
    title               text NOT NULL,
    version             text NOT NULL,
    description         text NOT NULL DEFAULT '',
    transfer_required   boolean NOT NULL DEFAULT false,
    mechanic_coverage   jsonb NOT NULL DEFAULT '[]'::jsonb,
    status              text NOT NULL DEFAULT 'draft',
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT learning_concepts_id_nonempty
        CHECK (length(btrim(id)) > 0),
    CONSTRAINT learning_concepts_title_nonempty
        CHECK (length(btrim(title)) > 0),
    CONSTRAINT learning_concepts_version_nonempty
        CHECK (length(btrim(version)) > 0),
    CONSTRAINT learning_concepts_status_check
        CHECK (status IN ('draft', 'published', 'archived')),
    CONSTRAINT learning_concepts_mechanic_coverage_array
        CHECK (jsonb_typeof(mechanic_coverage) = 'array')
);

CREATE TABLE IF NOT EXISTS public.learning_evidence (
    id              text PRIMARY KEY,
    concept_id      text NOT NULL,
    title           text NOT NULL,
    description     text NOT NULL DEFAULT '',
    sufficiency_window integer NOT NULL,
    sufficiency_min_successes integer NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT learning_evidence_id_nonempty
        CHECK (length(btrim(id)) > 0),
    CONSTRAINT learning_evidence_title_nonempty
        CHECK (length(btrim(title)) > 0),
    CONSTRAINT learning_evidence_sufficiency_window_positive
        CHECK (sufficiency_window > 0),
    CONSTRAINT learning_evidence_sufficiency_min_check
        CHECK (sufficiency_min_successes > 0
           AND sufficiency_min_successes <= sufficiency_window),
    CONSTRAINT learning_evidence_concept_fk
        FOREIGN KEY (concept_id)
        REFERENCES public.learning_concepts(id)
        ON DELETE CASCADE,
    CONSTRAINT learning_evidence_concept_id_unique
        UNIQUE (concept_id, id)
);

CREATE INDEX IF NOT EXISTS idx_learning_evidence_concept
    ON public.learning_evidence(concept_id, id);

CREATE TABLE IF NOT EXISTS public.learning_evidence_levels (
    evidence_id     text NOT NULL,
    level           smallint NOT NULL,
    title           text NOT NULL,
    description     text NOT NULL DEFAULT '',

    CONSTRAINT learning_evidence_levels_pk
        PRIMARY KEY (evidence_id, level),
    CONSTRAINT learning_evidence_levels_level_check
        CHECK (level BETWEEN 1 AND 5),
    CONSTRAINT learning_evidence_levels_title_nonempty
        CHECK (length(btrim(title)) > 0),
    CONSTRAINT learning_evidence_levels_evidence_fk
        FOREIGN KEY (evidence_id)
        REFERENCES public.learning_evidence(id)
        ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS public.learning_concept_required_evidence (
    concept_id                  text NOT NULL,
    evidence_id                 text NOT NULL,
    required_level              smallint NOT NULL,
    required_stability_checks   integer NOT NULL DEFAULT 0,

    CONSTRAINT learning_concept_required_evidence_pk
        PRIMARY KEY (concept_id, evidence_id),
    CONSTRAINT learning_concept_required_evidence_level_check
        CHECK (required_level BETWEEN 1 AND 5),
    CONSTRAINT learning_concept_required_evidence_stability_check
        CHECK (required_stability_checks >= 0),
    CONSTRAINT learning_concept_required_evidence_owner_fk
        FOREIGN KEY (concept_id, evidence_id)
        REFERENCES public.learning_evidence(concept_id, id)
        ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS public.learning_mechanics (
    id              text PRIMARY KEY,
    title           text NOT NULL,
    description     text NOT NULL DEFAULT '',
    config_schema   jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT learning_mechanics_id_nonempty
        CHECK (length(btrim(id)) > 0),
    CONSTRAINT learning_mechanics_title_nonempty
        CHECK (length(btrim(title)) > 0),
    CONSTRAINT learning_mechanics_config_object
        CHECK (jsonb_typeof(config_schema) = 'object')
);

-- A Concept may declare mechanics suitable for use and a subset that is
-- mandatory for coverage/closure. The two flags preserve the contract
-- distinction without duplicating mechanic definitions.
CREATE TABLE IF NOT EXISTS public.learning_concept_mechanics (
    concept_id      text NOT NULL,
    mechanic_id     text NOT NULL,
    suitable        boolean NOT NULL DEFAULT true,
    required        boolean NOT NULL DEFAULT false,

    CONSTRAINT learning_concept_mechanics_pk
        PRIMARY KEY (concept_id, mechanic_id),
    CONSTRAINT learning_concept_mechanics_required_suitable
        CHECK (NOT required OR suitable),
    CONSTRAINT learning_concept_mechanics_concept_fk
        FOREIGN KEY (concept_id)
        REFERENCES public.learning_concepts(id)
        ON DELETE CASCADE,
    CONSTRAINT learning_concept_mechanics_mechanic_fk
        FOREIGN KEY (mechanic_id)
        REFERENCES public.learning_mechanics(id)
        ON DELETE RESTRICT
);

CREATE TABLE IF NOT EXISTS public.learning_mechanic_capabilities (
    mechanic_id     text NOT NULL,
    evidence_id     text NOT NULL,
    max_level       smallint NOT NULL,
    evaluation_mode text NOT NULL,

    CONSTRAINT learning_mechanic_capabilities_pk
        PRIMARY KEY (mechanic_id, evidence_id),
    CONSTRAINT learning_mechanic_capabilities_level_check
        CHECK (max_level BETWEEN 1 AND 5),
    CONSTRAINT learning_mechanic_capabilities_mode_check
        CHECK (evaluation_mode IN ('backend', 'client', 'hybrid')),
    CONSTRAINT learning_mechanic_capabilities_mechanic_fk
        FOREIGN KEY (mechanic_id)
        REFERENCES public.learning_mechanics(id)
        ON DELETE CASCADE,
    CONSTRAINT learning_mechanic_capabilities_evidence_fk
        FOREIGN KEY (evidence_id)
        REFERENCES public.learning_evidence(id)
        ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS public.learning_variants (
    id              text PRIMARY KEY,
    concept_id      text NOT NULL,
    mechanic_id     text NOT NULL,
    target_evidence text NOT NULL,
    target_level    smallint NOT NULL,
    difficulty      integer NOT NULL,
    payload         jsonb NOT NULL DEFAULT '{}'::jsonb,
    tags            text[] NOT NULL DEFAULT ARRAY[]::text[],
    version         text NOT NULL,
    status          text NOT NULL DEFAULT 'draft',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT learning_variants_id_nonempty
        CHECK (length(btrim(id)) > 0),
    CONSTRAINT learning_variants_target_level_check
        CHECK (target_level BETWEEN 1 AND 5),
    CONSTRAINT learning_variants_difficulty_check
        CHECK (difficulty > 0),
    CONSTRAINT learning_variants_payload_object
        CHECK (jsonb_typeof(payload) = 'object'),
    CONSTRAINT learning_variants_version_nonempty
        CHECK (length(btrim(version)) > 0),
    CONSTRAINT learning_variants_status_check
        CHECK (status IN ('draft', 'published', 'archived')),
    CONSTRAINT learning_variants_concept_evidence_fk
        FOREIGN KEY (concept_id, target_evidence)
        REFERENCES public.learning_evidence(concept_id, id)
        ON DELETE CASCADE,
    CONSTRAINT learning_variants_mechanic_fk
        FOREIGN KEY (mechanic_id)
        REFERENCES public.learning_mechanics(id)
        ON DELETE RESTRICT,
    CONSTRAINT learning_variants_concept_id_unique
        UNIQUE (concept_id, id)
);

CREATE INDEX IF NOT EXISTS idx_learning_variants_target
    ON public.learning_variants(target_evidence, target_level, status);

CREATE INDEX IF NOT EXISTS idx_learning_variants_concept
    ON public.learning_variants(concept_id, status);

-- Prerequisites are relational references, not opaque strings in JSON.
-- This relation is the authoritative prerequisite representation.
CREATE TABLE IF NOT EXISTS public.learning_concept_prerequisites (
    concept_id              text NOT NULL,
    prerequisite_concept_id text NOT NULL,

    CONSTRAINT learning_concept_prerequisites_pk
        PRIMARY KEY (concept_id, prerequisite_concept_id),
    CONSTRAINT learning_concept_prerequisites_no_self
        CHECK (concept_id <> prerequisite_concept_id),
    CONSTRAINT learning_concept_prerequisites_concept_fk
        FOREIGN KEY (concept_id)
        REFERENCES public.learning_concepts(id)
        ON DELETE CASCADE,
    CONSTRAINT learning_concept_prerequisites_prerequisite_fk
        FOREIGN KEY (prerequisite_concept_id)
        REFERENCES public.learning_concepts(id)
        ON DELETE RESTRICT
);

-- Skill -> Concept mapping is intentionally separate from the catalog.
-- Existing Skills/Operations remain untouched. This supports a many-to-many
-- mapping until content ownership/cardinality is explicitly constrained.
CREATE TABLE IF NOT EXISTS public.learning_skill_concepts (
    skill_id    bigint NOT NULL,
    concept_id  text NOT NULL,
    sort_order  integer NOT NULL DEFAULT 0,
    mapping_role text NOT NULL DEFAULT 'primary',

    CONSTRAINT learning_skill_concepts_pk
        PRIMARY KEY (skill_id, concept_id),
    CONSTRAINT learning_skill_concepts_role_check
        CHECK (mapping_role IN ('primary', 'supporting')),
    CONSTRAINT learning_skill_concepts_skill_fk
        FOREIGN KEY (skill_id)
        REFERENCES public.skills(id)
        ON DELETE CASCADE,
    CONSTRAINT learning_skill_concepts_concept_fk
        FOREIGN KEY (concept_id)
        REFERENCES public.learning_concepts(id)
        ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_learning_skill_concepts_concept
    ON public.learning_skill_concepts(concept_id);

COMMIT;
