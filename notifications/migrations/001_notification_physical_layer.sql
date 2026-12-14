-- Additive migration for the existing public.notifications table.
-- Preserves BIGINT user_id, existing rows, primary key and existing indexes.

ALTER TABLE public.notifications
    ALTER COLUMN user_id DROP NOT NULL;

ALTER TABLE public.notifications
    ADD COLUMN IF NOT EXISTS recipient_key TEXT,
    ADD COLUMN IF NOT EXISTS notification_type TEXT NOT NULL DEFAULT 'general',
    ADD COLUMN IF NOT EXISTS source_event_id TEXT,
    ADD COLUMN IF NOT EXISTS read_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_notifications_recipient_created
    ON public.notifications (recipient_key, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_notifications_recipient_unread
    ON public.notifications (recipient_key, created_at DESC, id DESC)
    WHERE read_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_notifications_recipient_source_event
    ON public.notifications (recipient_key, source_event_id)
    WHERE recipient_key IS NOT NULL AND source_event_id IS NOT NULL;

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
    UNIQUE (notification_id, channel)
);

CREATE INDEX IF NOT EXISTS idx_notification_deliveries_status
    ON public.notification_deliveries (status, updated_at);
