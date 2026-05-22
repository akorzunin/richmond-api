-- +goose Up
ALTER TABLE cats ADD COLUMN description VARCHAR NOT NULL DEFAULT '';
COMMENT ON COLUMN cats.description IS 'Description of cat';

-- +goose Down
ALTER TABLE cats DROP COLUMN IF EXISTS description;
