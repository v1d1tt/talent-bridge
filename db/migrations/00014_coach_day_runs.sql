-- Security audit (docs/security/endpoints.md). Additive only: the preview app
-- and the live app share one database.

-- +goose Up

-- One row per UTC day: how many paid model runs the coach agent started that
-- day, over all athletes. The coach service stops calling the model when the
-- count reaches the daily cap (COACH_MAX_RUNS_PER_DAY) and serves the
-- template note instead. It is a table, not a counter in memory, so the cap
-- holds across restarts and across the two server instances.
CREATE TABLE coach_day_runs (
    day  date PRIMARY KEY,
    runs integer NOT NULL
);

-- +goose Down
DROP TABLE coach_day_runs;
