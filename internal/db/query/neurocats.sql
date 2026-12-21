-- name: LockMoodOwner :one
SELECT user_id FROM users WHERE user_id = $1 FOR NO KEY UPDATE;

-- name: CountActiveMoodJobs :one
SELECT count(*) FROM mood_jobs WHERE user_id = $1 AND status IN ('queued', 'running');

-- name: EnqueueMood :one
WITH inserted AS (
    INSERT INTO mood_jobs (user_id, file_id, mood)
    SELECT c.user_id, f.id, sqlc.arg(mood)
    FROM files f JOIN cats c ON c.cat_id = f.cat_id
    WHERE c.user_id = sqlc.arg(user_id) AND f.key = sqlc.arg(photo_key) AND f.post_id IS NULL
    LIMIT 1
    RETURNING id, user_id
), pruned AS (
    DELETE FROM mood_jobs WHERE id IN (
        SELECT id FROM mood_jobs WHERE user_id = (SELECT user_id FROM inserted)
        ORDER BY (status IN ('queued', 'running')) DESC, id DESC OFFSET 11
    )
)
SELECT id FROM inserted;

-- name: ListMoodJobs :many
SELECT j.id, j.mood, j.created_at, c.name AS cat_name, f.key AS photo_key,
       (CASE WHEN j.status = 'running' AND j.expires_at <= now() THEN 'queued' ELSE j.status END)::text AS status
FROM mood_jobs j JOIN files f ON f.id = j.file_id JOIN cats c ON c.cat_id = f.cat_id
WHERE j.user_id = $1 ORDER BY j.id DESC;

-- name: GetMoodImage :one
SELECT result FROM mood_jobs WHERE id = $1 AND user_id = $2 AND status = 'done';

-- name: MoodWorkerStatus :one
SELECT (CASE
    WHEN worker.seen_at IS NULL THEN 'offline'
    WHEN jobs.running > 0 THEN 'busy'
    WHEN worker.ready THEN 'ready'
    ELSE 'gpu_unavailable'
END)::text AS status, jobs.queued_count
FROM (
    SELECT count(*) FILTER (WHERE status = 'queued' OR (expires_at <= now() AND attempts < 3)) AS queued_count,
           count(*) FILTER (WHERE status = 'running' AND expires_at > now()) AS running
    FROM mood_jobs WHERE status IN ('queued', 'running')
) AS jobs
LEFT JOIN mood_worker AS worker ON worker.seen_at > now() - interval '35 seconds';

-- name: MoodHeartbeat :exec
INSERT INTO mood_worker (ready) VALUES ($1)
ON CONFLICT (singleton) DO UPDATE SET ready = EXCLUDED.ready, seen_at = now();

-- name: RecoverMoodJobs :exec
UPDATE mood_jobs SET status = CASE WHEN attempts >= 3 THEN 'failed' ELSE 'queued' END,
    lease = '', expires_at = NULL
WHERE status = 'running' AND expires_at <= now();

-- name: ClaimMoodJob :one
WITH next_job AS (
    SELECT id FROM mood_jobs WHERE status = 'queued' ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED
), claimed AS (
    UPDATE mood_jobs SET status = 'running', lease = gen_random_uuid()::text,
        expires_at = now() + interval '90 seconds', attempts = attempts + 1
    WHERE id = (SELECT id FROM next_job)
    RETURNING file_id, mood, lease
)
SELECT claimed.mood, claimed.lease, files.key AS photo_key FROM claimed JOIN files ON files.id = claimed.file_id;

-- name: RenewMoodLease :one
WITH renewed AS (
    UPDATE mood_jobs SET expires_at = now() + interval '90 seconds'
    WHERE status = 'running' AND lease = $1 AND expires_at > now()
    RETURNING 1
), heartbeat AS (
    UPDATE mood_worker SET seen_at = now() WHERE EXISTS (SELECT 1 FROM renewed)
)
SELECT count(*) FROM renewed;

-- name: FinishMoodJob :execrows
UPDATE mood_jobs SET status = $1, result = $2, lease = '', expires_at = NULL
WHERE status = 'running' AND lease = $3 AND expires_at > now();
