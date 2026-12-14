-- Fresh-install schema. Existing databases should apply migrations/001_notification_physical_layer.sql.
CREATE TABLE IF NOT EXISTS public.notifications (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT,
    recipient_key TEXT,
    notification_type TEXT NOT NULL DEFAULT 'general',
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    source_event_id TEXT,
    channel TEXT NOT NULL DEFAULT 'inapp',
    status TEXT NOT NULL DEFAULT 'sent',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    read_at TIMESTAMPTZ,
    delivery_metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    CHECK (user_id IS NOT NULL OR recipient_key IS NOT NULL)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_notifications_recipient_source_event
    ON public.notifications (recipient_key, source_event_id)
    WHERE recipient_key IS NOT NULL AND source_event_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_notifications_recipient_created
    ON public.notifications (recipient_key, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_notifications_recipient_unread
    ON public.notifications (recipient_key, created_at DESC, id DESC)
    WHERE read_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_notifications_user_created
    ON public.notifications (user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS public.notification_deliveries (
    id BIGSERIAL PRIMARY KEY,
    notification_id BIGINT NOT NULL REFERENCES public.notifications(id) ON DELETE CASCADE,
    channel TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    last_error TEXT,
    sent_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    next_attempt_at TIMESTAMPTZ,
    lease_until TIMESTAMPTZ,
    last_attempt_at TIMESTAMPTZ,
    claimed_by TEXT,
    max_attempts INTEGER NOT NULL DEFAULT 8 CHECK (max_attempts > 0),
    UNIQUE (notification_id, channel)
);
CREATE INDEX IF NOT EXISTS idx_notification_deliveries_status
    ON public.notification_deliveries (status, updated_at);

CREATE INDEX IF NOT EXISTS idx_notification_deliveries_retry_due ON public.notification_deliveries (next_attempt_at, id) WHERE status IN ('pending','failed');
CREATE INDEX IF NOT EXISTS idx_notification_deliveries_expired_lease ON public.notification_deliveries (lease_until, id) WHERE status='processing';
