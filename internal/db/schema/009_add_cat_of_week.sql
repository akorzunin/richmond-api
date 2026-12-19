-- +goose Up
-- Workstation already has both objects but no Goose record for this migration.
ALTER TABLE cats ADD COLUMN IF NOT EXISTS is_cat_of_week BOOLEAN NOT NULL DEFAULT FALSE;
CREATE UNIQUE INDEX IF NOT EXISTS cats_single_cat_of_week_idx ON cats (is_cat_of_week) WHERE is_cat_of_week = TRUE;

-- +goose Down
DROP INDEX IF EXISTS cats_single_cat_of_week_idx;
ALTER TABLE cats DROP COLUMN IF EXISTS is_cat_of_week;
