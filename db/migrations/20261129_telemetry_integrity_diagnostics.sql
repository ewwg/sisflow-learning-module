-- Extend the integrity audit to retain duplicate delivery attempts.
-- Apply after 20261129_telemetry_integrity.sql.
ALTER TABLE public.telemetry_integrity_events
    DROP CONSTRAINT IF EXISTS telemetry_integrity_events_status_chk;

ALTER TABLE public.telemetry_integrity_events
    ADD CONSTRAINT telemetry_integrity_events_status_chk
    CHECK (status IN ('invalid', 'conflict', 'duplicate'));

CREATE INDEX IF NOT EXISTS telemetry_integrity_events_status_created_idx
    ON public.telemetry_integrity_events (status, created_at DESC);
