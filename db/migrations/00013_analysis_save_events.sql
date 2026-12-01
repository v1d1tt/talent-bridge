-- Review pass (docs/review.md, R2). Additive only: the preview app and the
-- live app share one database.

-- +goose Up

-- One row per saved analysis, kept when the athlete deletes the analysis,
-- so the daily limit counts saves, not analyses that still exist. Without
-- it, save -> coach (paid model runs) -> delete -> save again had no limit.
-- Rows older than a day are not needed; the service deletes them as it goes.
CREATE TABLE analysis_save_events (
    id       bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id  uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    saved_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX analysis_save_events_user_saved_at ON analysis_save_events (user_id, saved_at);

-- The last day's saves that still exist, so the limit holds across the deploy.
INSERT INTO analysis_save_events (user_id, saved_at)
SELECT user_id, created_at FROM analyses WHERE created_at > now() - interval '24 hours';

-- +goose Down
DROP TABLE analysis_save_events;
