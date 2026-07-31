-- +goose Up
ALTER TABLE sessions
    ADD COLUMN refresh_token VARCHAR(255),
    ADD COLUMN refresh_expires_at TIMESTAMP;
CREATE UNIQUE INDEX idx_sessions_refresh_token
    ON sessions(refresh_token)
    WHERE refresh_token IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_sessions_refresh_token;
ALTER TABLE sessions
    DROP COLUMN refresh_expires_at,
    DROP COLUMN refresh_token;
