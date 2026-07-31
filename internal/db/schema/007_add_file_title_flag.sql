-- +goose Up
ALTER TABLE files ADD COLUMN is_title BOOLEAN NOT NULL DEFAULT FALSE;

WITH ranked_files AS (
    SELECT id, ROW_NUMBER() OVER (PARTITION BY cat_id ORDER BY created_at, id) AS row_num
    FROM files
    WHERE cat_id IS NOT NULL AND post_id IS NULL
)
UPDATE files
SET is_title = TRUE
FROM ranked_files
WHERE files.id = ranked_files.id AND ranked_files.row_num = 1;

-- +goose Down
ALTER TABLE files DROP COLUMN is_title;
