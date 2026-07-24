-- name: GetPostByID :one
SELECT * FROM posts WHERE post_id = $1;

-- name: CreatePost :one
INSERT INTO posts (user_id, cat_id, title, body)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListPosts :many
SELECT * FROM posts ORDER BY created_at DESC LIMIT $1 OFFSET $2;

-- name: ListPostsByCatID :many
SELECT * FROM posts WHERE cat_id = $1 ORDER BY created_at DESC LIMIT $2 OFFSET $3;

-- name: ListPostsByUserID :many
SELECT * FROM posts WHERE user_id = $1 ORDER BY created_at DESC LIMIT $2 OFFSET $3;

-- name: UpdatePost :one
UPDATE posts
SET title = COALESCE($2, title),
    body = COALESCE($3, body),
    updated_at = NOW()
WHERE post_id = $1 AND (
    posts.user_id = $4 OR EXISTS (SELECT 1 FROM users WHERE users.user_id = $4 AND is_admin)
)
RETURNING *;

-- name: DeletePost :one
DELETE FROM posts WHERE post_id = $1 AND (
    posts.user_id = $2 OR EXISTS (SELECT 1 FROM users WHERE users.user_id = $2 AND is_admin)
) RETURNING post_id;
