-- Incremental, crash-safe cursor for mirroring the append-only Runtime metrics journal.
CREATE TABLE IF NOT EXISTS public.learning_runtime_sync_state (
    session_id TEXT PRIMARY KEY REFERENCES public.sessions(id) ON DELETE CASCADE,
    event_count INTEGER NOT NULL DEFAULT 0 CHECK (event_count >= 0),
    reset_epoch INTEGER NOT NULL DEFAULT 0 CHECK (reset_epoch >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
