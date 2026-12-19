-- +goose Up
CREATE TABLE mood_jobs (
    id SERIAL PRIMARY KEY,
    user_id INT NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    file_id INT NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    mood TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ,
    attempts INT NOT NULL DEFAULT 0,
    -- Small private JPEGs, capped at 12 jobs per owner. Use private object storage for larger histories.
    result BYTEA CHECK (octet_length(result) <= 1048576)
);
CREATE UNIQUE INDEX mood_jobs_active ON mood_jobs(user_id) WHERE status IN ('queued', 'running');
CREATE INDEX mood_jobs_history ON mood_jobs(user_id, id DESC);
CREATE INDEX mood_jobs_queue ON mood_jobs(id) WHERE status IN ('queued', 'running');

-- Single desktop worker. Key heartbeats by worker ID if a second machine joins.
CREATE TABLE mood_worker (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    ready BOOLEAN NOT NULL,
    seen_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE mood_worker;
DROP TABLE mood_jobs;
