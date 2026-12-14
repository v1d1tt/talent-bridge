-- A save may be sent twice: the reply is lost on a bad network and the page
-- sends it again. The page gives each save a random key (the Idempotency-Key
-- header); a second request with the same key gets the row already stored.
-- Additive only: the preview app and the live app share one database.

-- +goose Up
ALTER TABLE analyses ADD COLUMN save_key uuid;
CREATE UNIQUE INDEX analyses_user_save_key_idx ON analyses (user_id, save_key)
    WHERE save_key IS NOT NULL;

ALTER TABLE pro_references ADD COLUMN save_key uuid;
CREATE UNIQUE INDEX pro_references_creator_save_key_idx ON pro_references (created_by, save_key)
    WHERE save_key IS NOT NULL;

-- +goose Down
ALTER TABLE pro_references DROP COLUMN save_key;
ALTER TABLE analyses DROP COLUMN save_key;
