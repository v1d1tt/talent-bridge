-- Slice 11: reports, the admin's hide and ban, and the audit log (ADR 0005).
-- Additive only: the preview app and the live app share one database.
-- 00010 is slice 7's follow-up (drill groups, PR #31); this file must land after it.
-- The columns for hide and ban exist already: profiles.hidden_at (slice 9)
-- and users.banned_at (slice 2).

-- +goose Up

-- What a report is about. profile: an athlete's card (target_id = the
-- athlete's user id). coach: the coach who sent a contact request
-- (target_id = the coach's user id). contact_request: one request's message
-- (target_id = the request id).
CREATE TYPE report_target AS ENUM ('profile', 'coach', 'contact_request');

-- open, then once actioned (the admin hid or banned) or dismissed.
CREATE TYPE report_state AS ENUM ('open', 'actioned', 'dismissed');

CREATE TABLE reports (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    reporter_id uuid          NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    target_type report_target NOT NULL,
    target_id   uuid          NOT NULL,
    -- The user the report is about: the one the admin may hide or ban.
    -- For a profile and a coach it is target_id; for a contact request,
    -- the coach who sent it.
    subject_id  uuid          NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- The request a coach or contact-request report was made from, for the
    -- admin's context. NULL for a profile report, or once the request is gone.
    request_id  uuid          REFERENCES contact_requests (id) ON DELETE SET NULL,
    -- The fixed reason list the owner approved on 2026-11-30.
    reason      text          NOT NULL CHECK (reason IN ('impersonation', 'harassment', 'inappropriate', 'minor_safety', 'spam', 'other')),
    -- The reporter's own words: untrusted, plain text, shown only as text.
    details     text          NOT NULL DEFAULT '' CHECK (char_length(details) <= 500),
    state       report_state  NOT NULL DEFAULT 'open',
    created_at  timestamptz   NOT NULL DEFAULT now(),
    resolved_at timestamptz,
    resolved_by uuid          REFERENCES users (id) ON DELETE SET NULL,
    CHECK (reporter_id <> subject_id),
    CHECK ((state = 'open') = (resolved_at IS NULL))
);

-- One open report per reporter and target. After the admin resolves it, the
-- same user may report the same target again.
CREATE UNIQUE INDEX reports_one_open_idx ON reports (reporter_id, target_type, target_id) WHERE state = 'open';

-- The admin's queue, oldest first, and the open reports about one user.
CREATE INDEX reports_open_idx ON reports (created_at, id) WHERE state = 'open';
CREATE INDEX reports_open_subject_idx ON reports (subject_id) WHERE state = 'open';

-- The reporter's rate limit counts their reports of the last 24 hours.
CREATE INDEX reports_reporter_idx ON reports (reporter_id, created_at DESC);

-- The audit log: every admin action, who, what and when. No foreign keys,
-- so a row stays exactly as written; the trigger below refuses any change.
CREATE TYPE moderation_action AS ENUM ('dismiss', 'hide', 'unhide', 'ban', 'unban');

CREATE TABLE moderation_log (
    id         bigint            GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    admin_id   uuid              NOT NULL, -- the admin who acted
    action     moderation_action NOT NULL,
    subject_id uuid              NOT NULL, -- the user acted on
    report_id  uuid,                       -- the report the action came from (NULL for unhide, unban)
    created_at timestamptz       NOT NULL DEFAULT now()
);

CREATE INDEX moderation_log_subject_idx ON moderation_log (subject_id, id);

-- Append-only: the log is evidence, so nobody edits or deletes a row.
-- +goose StatementBegin
CREATE FUNCTION moderation_log_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'moderation_log is append-only (% refused)', TG_OP
        USING ERRCODE = 'insufficient_privilege';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER moderation_log_append_only BEFORE UPDATE OR DELETE ON moderation_log
    FOR EACH ROW EXECUTE FUNCTION moderation_log_append_only();

-- +goose Down
DROP TRIGGER moderation_log_append_only ON moderation_log;
DROP FUNCTION moderation_log_append_only();
DROP TABLE moderation_log;
DROP TYPE moderation_action;
DROP TABLE reports;
DROP TYPE report_state;
DROP TYPE report_target;
