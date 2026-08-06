-- name: GetFileByID :one
SELECT * FROM files WHERE id = $1;

-- name: GetAllFiles :many
SELECT * FROM files ORDER BY id;

-- name: CreateFile :one
INSERT INTO files (user_id, cat_id, post_id, key, url, width, height, size, quality, type, is_title)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: GetFilesByCatID :many
SELECT * FROM files WHERE cat_id = $1 AND post_id IS NULL ORDER BY is_title DESC, created_at, id;

-- name: GetAllFilesByCatID :many
SELECT * FROM files WHERE cat_id = $1 ORDER BY is_title DESC, created_at, id;

-- name: GetFilesByPostID :many
SELECT * FROM files WHERE post_id = $1 ORDER BY created_at, id;

-- name: UpdateFileOptimization :exec
UPDATE files
SET url = $2,
    width = $3,
    height = $4,
    size = $5,
    type = $6,
    updated_at = NOW()
WHERE id = $1;

-- name: DeleteFileByID :exec
DELETE FROM files WHERE id = $1;

-- name: DeleteFilesByCatID :exec
DELETE FROM files WHERE cat_id = $1 AND post_id IS NULL;

-- name: DeleteFilesByPostID :exec
DELETE FROM files WHERE post_id = $1;
