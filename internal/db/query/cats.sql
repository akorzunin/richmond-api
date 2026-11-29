-- name: GetCatByID :one
SELECT * FROM cats WHERE cat_id = $1;

-- name: CreateCat :one
INSERT INTO cats (user_id, name, birth_date, breed, weight, habits, description)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListCats :many
SELECT * FROM cats ORDER BY created_at DESC LIMIT $1 OFFSET $2;

-- name: GetCatOfWeek :one
SELECT * FROM cats WHERE is_cat_of_week = TRUE LIMIT 1;

-- name: SetCatOfWeek :one
WITH reset AS (
    UPDATE cats SET is_cat_of_week = FALSE WHERE is_cat_of_week = TRUE
)
UPDATE cats
SET is_cat_of_week = TRUE, updated_at = NOW()
WHERE cats.cat_id = $1
  -- Force the reset CTE to complete before the new TRUE value is written.
  AND (SELECT count(*) FROM reset) >= 0
RETURNING *;

-- name: UpdateCat :one
UPDATE cats
SET name = COALESCE($2, name),
    birth_date = COALESCE($3, birth_date),
    breed = COALESCE($4, breed),
    weight = COALESCE($5, weight),
    habits = COALESCE($6, habits),
    description = COALESCE($7, description),
    updated_at = NOW()
WHERE cat_id = $1 AND (
    cats.user_id = $8 OR EXISTS (SELECT 1 FROM users WHERE users.user_id = $8 AND is_admin)
)
RETURNING *;

-- name: DeleteCat :exec
DELETE FROM cats WHERE cat_id = $1 AND (
    cats.user_id = $2 OR EXISTS (SELECT 1 FROM users WHERE users.user_id = $2 AND is_admin)
);
