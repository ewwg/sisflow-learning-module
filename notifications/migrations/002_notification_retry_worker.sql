-- Durable retry queue support. Additive: preserves legacy BIGINT user_id and rows.
ALTER TABLE public.notifications
    ADD COLUMN IF NOT EXISTS delivery_metadata JSONB NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE public.notification_deliveries
    ADD COLUMN IF NOT EXISTS next_attempt_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS lease_until TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS last_attempt_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS claimed_by TEXT,
    ADD COLUMN IF NOT EXISTS max_attempts INTEGER NOT NULL DEFAULT 8;

DO $$ BEGIN
    ALTER TABLE public.notification_deliveries
        ADD CONSTRAINT notification_deliveries_max_attempts_positive CHECK (max_attempts > 0) NOT VALID;
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

CREATE INDEX IF NOT EXISTS idx_notification_deliveries_retry_due
    ON public.notification_deliveries (next_attempt_at, id)
    WHERE status IN ('pending','failed');
CREATE INDEX IF NOT EXISTS idx_notification_deliveries_expired_lease
    ON public.notification_deliveries (lease_until, id)
    WHERE status='processing';
