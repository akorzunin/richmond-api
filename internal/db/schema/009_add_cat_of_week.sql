-- +goose Up
ALTER TABLE cats ADD COLUMN is_cat_of_week BOOLEAN NOT NULL DEFAULT FALSE;
CREATE UNIQUE INDEX cats_single_cat_of_week_idx ON cats (is_cat_of_week) WHERE is_cat_of_week = TRUE;

-- +goose Down
DROP INDEX IF EXISTS cats_single_cat_of_week_idx;
ALTER TABLE cats DROP COLUMN IF EXISTS is_cat_of_week;
