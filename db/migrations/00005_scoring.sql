-- Slice 5: scoring results on the analyses row (PRD section 6, ADR 0002).
-- Every column is new and may be NULL, so the change is additive: the
-- preview app and the live app share one database, and the live app keeps
-- working while a preview with this migration runs.

-- +goose Up
ALTER TABLE analyses
    ADD COLUMN shot_id              smallint    REFERENCES shots (id),
    ADD COLUMN handedness           handedness,
    ADD COLUMN phases               jsonb,       -- frame of each phase
    ADD COLUMN dtw_distance         real,        -- to the closest pro, degrees per aligned frame
    ADD COLUMN closest_reference_id uuid        REFERENCES pro_references (id) ON DELETE SET NULL,
    ADD COLUMN scored_at            timestamptz,
    -- A score always comes with its sheet, faults and phases.
    ADD CONSTRAINT analyses_score_complete CHECK (
        score IS NULL OR (metrics IS NOT NULL AND faults IS NOT NULL AND phases IS NOT NULL AND scored_at IS NOT NULL));

-- +goose Down
ALTER TABLE analyses
    DROP CONSTRAINT analyses_score_complete,
    DROP COLUMN scored_at,
    DROP COLUMN closest_reference_id,
    DROP COLUMN dtw_distance,
    DROP COLUMN phases,
    DROP COLUMN handedness,
    DROP COLUMN shot_id;
