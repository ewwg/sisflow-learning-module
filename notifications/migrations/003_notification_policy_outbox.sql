-- Durable queue for policy evaluation. Runtime telemetry and its outbox row are
-- inserted in one transaction so a committed learning event cannot be lost.
CREATE TABLE IF NOT EXISTS public.notification_policy_outbox (
    id BIGSERIAL PRIMARY KEY,
    event_id TEXT NOT NULL UNIQUE,
    event_payload JSONB NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','processing','processed')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease_until TIMESTAMPTZ,
    locked_by TEXT,
    last_error TEXT,
    processed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_notification_policy_outbox_due
    ON public.notification_policy_outbox (available_at, id)
    WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_notification_policy_outbox_expired_lease
    ON public.notification_policy_outbox (lease_until, id)
    WHERE status = 'processing';
