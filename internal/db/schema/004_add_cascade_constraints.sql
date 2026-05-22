-- +goose Up
-- Add ON DELETE CASCADE to foreign keys so deleting a cat/post cascades to files and posts

ALTER TABLE posts DROP CONSTRAINT posts_cat_id_fkey;
ALTER TABLE posts ADD CONSTRAINT posts_cat_id_fkey
  FOREIGN KEY (cat_id) REFERENCES cats(cat_id) ON DELETE CASCADE;

ALTER TABLE files DROP CONSTRAINT files_cat_id_fkey;
ALTER TABLE files ADD CONSTRAINT files_cat_id_fkey
  FOREIGN KEY (cat_id) REFERENCES cats(cat_id) ON DELETE CASCADE;

ALTER TABLE files DROP CONSTRAINT files_post_id_fkey;
ALTER TABLE files ADD CONSTRAINT files_post_id_fkey
  FOREIGN KEY (post_id) REFERENCES posts(post_id) ON DELETE CASCADE;

-- +goose Down
-- Revert to RESTRICT (the default) behavior

ALTER TABLE posts DROP CONSTRAINT posts_cat_id_fkey;
ALTER TABLE posts ADD CONSTRAINT posts_cat_id_fkey
  FOREIGN KEY (cat_id) REFERENCES cats(cat_id);

ALTER TABLE files DROP CONSTRAINT files_cat_id_fkey;
ALTER TABLE files ADD CONSTRAINT files_cat_id_fkey
  FOREIGN KEY (cat_id) REFERENCES cats(cat_id);

ALTER TABLE files DROP CONSTRAINT files_post_id_fkey;
ALTER TABLE files ADD CONSTRAINT files_post_id_fkey
  FOREIGN KEY (post_id) REFERENCES posts(post_id);
--
