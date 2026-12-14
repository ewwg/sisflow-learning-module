-- Phase 4.5: durable learning state, SRS schedules and append-only history.
-- The owner is resolved from public.sessions.user_id by the Go repository.
-- This migration deliberately does not alter telemetry_events or legacy skill tables.

CREATE TABLE IF NOT EXISTS public.learning_concept_states (
    user_id     text        NOT NULL,
    concept_id  text        NOT NULL,
    state       jsonb       NOT NULL,
    updated_at  timestamptz NOT NULL,
    PRIMARY KEY (user_id, concept_id),
    CHECK (length(btrim(user_id)) > 0),
    CHECK (length(btrim(concept_id)) > 0),
    CHECK (jsonb_typeof(state) = 'object')
);

CREATE TABLE IF NOT EXISTS public.learning_concept_mechanic_states (
    user_id     text        NOT NULL,
    concept_id  text        NOT NULL,
    mechanic_id text        NOT NULL,
    state       jsonb       NOT NULL,
    updated_at  timestamptz NOT NULL,
    PRIMARY KEY (user_id, concept_id, mechanic_id),
    CHECK (length(btrim(user_id)) > 0),
    CHECK (length(btrim(concept_id)) > 0),
    CHECK (length(btrim(mechanic_id)) > 0),
    CHECK (jsonb_typeof(state) = 'object')
);

CREATE TABLE IF NOT EXISTS public.learning_evidence_review_states (
    user_id     text        NOT NULL,
    concept_id  text        NOT NULL,
    evidence_id text        NOT NULL,
    state       jsonb       NOT NULL,
    updated_at  timestamptz NOT NULL,
    PRIMARY KEY (user_id, concept_id, evidence_id),
    CHECK (length(btrim(user_id)) > 0),
    CHECK (length(btrim(concept_id)) > 0),
    CHECK (length(btrim(evidence_id)) > 0),
    CHECK (jsonb_typeof(state) = 'object')
);

CREATE TABLE IF NOT EXISTS public.learning_history_counters (
    user_id       text   PRIMARY KEY,
    last_sequence bigint NOT NULL DEFAULT 0 CHECK (last_sequence >= 0),
    CHECK (length(btrim(user_id)) > 0)
);

CREATE TABLE IF NOT EXISTS public.learning_history_events (
    user_id     text        NOT NULL,
    sequence    bigint      NOT NULL CHECK (sequence > 0),
    event_id    text        NOT NULL,
    event_type  text        NOT NULL,
    occurred_at timestamptz NOT NULL,
    concept_id  text,
    evidence_id text,
    payload     jsonb       NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, sequence),
    UNIQUE (user_id, event_id),
    CHECK (length(btrim(user_id)) > 0),
    CHECK (length(btrim(event_id)) > 0),
    CHECK (length(btrim(event_type)) > 0),
    CHECK (jsonb_typeof(payload) = 'object')
);

CREATE INDEX IF NOT EXISTS learning_history_events_user_time_idx
    ON public.learning_history_events (user_id, occurred_at DESC, sequence DESC);
CREATE INDEX IF NOT EXISTS learning_history_events_user_concept_idx
    ON public.learning_history_events (user_id, concept_id, sequence DESC);
CREATE INDEX IF NOT EXISTS learning_history_events_user_evidence_idx
    ON public.learning_history_events (user_id, evidence_id, sequence DESC);
