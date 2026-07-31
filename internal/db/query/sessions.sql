-- name: CreateSession :one
INSERT INTO sessions (
    user_id, token, expires_at, refresh_token, refresh_expires_at
)
VALUES ($1, $2, $3, $4, $5)
RETURNING session_id, user_id, token, expires_at, refresh_token, refresh_expires_at;

-- name: GetSessionByToken :one
SELECT session_id, user_id, token, expires_at, refresh_token, refresh_expires_at
FROM sessions
WHERE token = $1 AND expires_at > NOW();

-- name: RefreshSession :one
UPDATE sessions
SET
    token = sqlc.arg(token),
    expires_at = sqlc.arg(expires_at),
    refresh_token = sqlc.arg(refresh_token),
    refresh_expires_at = sqlc.arg(refresh_expires_at)
WHERE refresh_token = sqlc.arg(old_refresh_token)
  AND refresh_expires_at > NOW()
RETURNING session_id, user_id, token, expires_at, refresh_token, refresh_expires_at;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token = $1;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = $1;
