CREATE TABLE IF NOT EXISTS trainers (
 id TEXT NOT NULL, version TEXT NOT NULL, title TEXT NOT NULL, locale TEXT NOT NULL,
 content JSONB NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(id,version)
);
CREATE TABLE IF NOT EXISTS learning_sessions (
 id TEXT PRIMARY KEY, trainer_id TEXT NOT NULL, trainer_version TEXT NOT NULL,
 user_id TEXT NOT NULL, external_ref TEXT, mode TEXT NOT NULL, locale TEXT NOT NULL,
 current_stage INT NOT NULL DEFAULT 0, current_task INT NOT NULL DEFAULT 0,
 status TEXT NOT NULL, started_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL
);
CREATE TABLE IF NOT EXISTS learning_events (
 id TEXT PRIMARY KEY, session_id TEXT NOT NULL REFERENCES learning_sessions(id),
 type TEXT NOT NULL, stage_id TEXT, task_id TEXT, payload JSONB,
 created_at TIMESTAMPTZ NOT NULL
);
CREATE TABLE IF NOT EXISTS learning_metrics (
 id BIGSERIAL PRIMARY KEY, session_id TEXT NOT NULL REFERENCES learning_sessions(id),
 key TEXT NOT NULL, value DOUBLE PRECISION NOT NULL, unit TEXT, scope TEXT NOT NULL,
 stage_id TEXT, task_id TEXT, computed_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_events_session ON learning_events(session_id,created_at);
CREATE INDEX IF NOT EXISTS idx_metrics_session ON learning_metrics(session_id,key);
