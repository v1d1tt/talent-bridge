-- Slice 8: the index for an athlete's history of one shot (PRD section 6).
-- The history page reads one athlete's sessions of one shot, newest first,
-- one page at a time with a (created_at, id) cursor; this index serves that
-- read in order, with no sort. Slice 10 (best scores per shot) reads it too.
-- An index only, so the change is additive: the live app and the preview
-- app share one database, and the live app does not notice it.
-- A plain CREATE INDEX locks writes to analyses for the build; the table
-- is small (a few rows per athlete), so that takes milliseconds.

-- +goose Up
CREATE INDEX IF NOT EXISTS analyses_user_shot_created_idx
    ON analyses (user_id, shot_id, created_at, id);

-- +goose Down
DROP INDEX IF EXISTS analyses_user_shot_created_idx;
