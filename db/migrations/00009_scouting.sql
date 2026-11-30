-- Slice 10: the coach's scouting list and contact requests (ADR 0005).
-- Additive only: the preview app and the live app share one database.
-- 00007 is unused (slice 6 needed no migration); 00008 is slice 7's.

-- +goose Up

-- Moved from slice 8: one athlete's sessions of one shot in (created_at, id)
-- order, for the history pages (keyset paging) without a sort step.
CREATE INDEX analyses_user_shot_created_idx ON analyses (user_id, shot_id, created_at, id);

-- The best score of an athlete, per shot: max(score) is the last entry of
-- (user_id, shot_id) in this index, read without touching the table.
CREATE INDEX analyses_user_shot_score_idx ON analyses (user_id, shot_id, score) WHERE score IS NOT NULL;

-- The scouting list filters discoverable profiles by region and age band.
-- The slice 9 index (user_id) WHERE discoverable AND hidden_at IS NULL
-- already finds the discoverable profiles; these two serve the filters.
CREATE INDEX profiles_scouting_region_idx ON profiles (region) WHERE discoverable AND hidden_at IS NULL;
CREATE INDEX profiles_scouting_age_band_idx ON profiles (age_band) WHERE discoverable AND hidden_at IS NULL;

-- A contact request: a short message from a coach to an athlete. Only
-- 'pending' can change: the athlete accepts or declines it, the coach
-- withdraws it. Every other state is final (internal/scouting/state.go).
CREATE TYPE contact_request_state AS ENUM ('pending', 'accepted', 'declined', 'withdrawn');

CREATE TABLE contact_requests (
    id          uuid                  PRIMARY KEY DEFAULT gen_random_uuid(),
    coach_id    uuid                  NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    athlete_id  uuid                  NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    message     text                  NOT NULL CHECK (char_length(message) BETWEEN 1 AND 500),
    -- The contact details the coach chose to share. The athlete sees them
    -- only once the request is accepted (the queries gate them on state).
    coach_email text                  NOT NULL CHECK (char_length(coach_email) BETWEEN 3 AND 254),
    coach_phone text                  CHECK (coach_phone ~ '^\+?[0-9]{8,15}$'),
    state       contact_request_state NOT NULL DEFAULT 'pending',
    created_at  timestamptz           NOT NULL DEFAULT now(),
    decided_at  timestamptz,          -- when it left 'pending'
    CHECK (coach_id <> athlete_id),
    CHECK ((state = 'pending') = (decided_at IS NULL))
);

-- One live request per coach and athlete. A decline is final for that pair
-- (owner, 2026-11-30); after a withdraw the coach may ask again.
CREATE UNIQUE INDEX contact_requests_pair_idx ON contact_requests (coach_id, athlete_id)
    WHERE state IN ('pending', 'accepted', 'declined');

-- The athlete's inbox and the coach's sent list, newest first. The coach's
-- index also serves the abuse limits (requests in the last 24 hours, pending).
CREATE INDEX contact_requests_athlete_idx ON contact_requests (athlete_id, created_at DESC);
CREATE INDEX contact_requests_coach_idx ON contact_requests (coach_id, created_at DESC);

-- The state rule in the database too: a request leaves 'pending' once, to
-- one of the three end states, and nothing else about it ever changes.
-- +goose StatementBegin
CREATE FUNCTION contact_requests_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.state <> 'pending' OR NEW.state = 'pending'
       OR NEW.id <> OLD.id OR NEW.coach_id <> OLD.coach_id OR NEW.athlete_id <> OLD.athlete_id
       OR NEW.message <> OLD.message OR NEW.coach_email <> OLD.coach_email
       OR NEW.coach_phone IS DISTINCT FROM OLD.coach_phone OR NEW.created_at <> OLD.created_at THEN
        RAISE EXCEPTION 'contact request % cannot go from % to %', OLD.id, OLD.state, NEW.state
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER contact_requests_guard BEFORE UPDATE ON contact_requests
    FOR EACH ROW EXECUTE FUNCTION contact_requests_guard();

-- +goose Down
DROP TRIGGER contact_requests_guard ON contact_requests;
DROP FUNCTION contact_requests_guard();
DROP TABLE contact_requests;
DROP TYPE contact_request_state;
DROP INDEX profiles_scouting_age_band_idx;
DROP INDEX profiles_scouting_region_idx;
DROP INDEX analyses_user_shot_score_idx;
DROP INDEX analyses_user_shot_created_idx;
