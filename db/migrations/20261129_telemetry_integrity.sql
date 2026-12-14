-- Telemetry Integrity Layer
-- Records server-side rejected/conflicting telemetry without polluting telemetry_events.

CREATE TABLE IF NOT EXISTS public.telemetry_integrity_events
(
    id bigserial NOT NULL,
    session_id text NOT NULL,
    event_type text NOT NULL,
    event_id text,
    runtime_event_id text,
    status text NOT NULL,
    reason text NOT NULL,
    payload jsonb NOT NULL DEFAULT '{}'::jsonb,
    fingerprint text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT telemetry_integrity_events_pkey PRIMARY KEY (id),
    CONSTRAINT telemetry_integrity_events_status_chk CHECK (status IN ('invalid','conflict'))
);

CREATE UNIQUE INDEX IF NOT EXISTS telemetry_integrity_events_fingerprint_uidx
    ON public.telemetry_integrity_events (fingerprint);

CREATE INDEX IF NOT EXISTS telemetry_integrity_events_session_created_idx
    ON public.telemetry_integrity_events (session_id, created_at DESC);

CREATE INDEX IF NOT EXISTS telemetry_integrity_events_status_idx
    ON public.telemetry_integrity_events (status, created_at DESC);
