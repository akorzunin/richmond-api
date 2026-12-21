-- +goose Up
DROP INDEX mood_jobs_active;
CREATE INDEX mood_jobs_active ON mood_jobs(user_id) WHERE status IN ('queued', 'running');

-- +goose Down
-- Drain accounts with multiple active jobs before rolling back.
DROP INDEX mood_jobs_active;
CREATE UNIQUE INDEX mood_jobs_active ON mood_jobs(user_id) WHERE status IN ('queued', 'running');
