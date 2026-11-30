-- State-machine pass (docs/state-machines.md). Additive only: the preview
-- app and the live app share one database.

-- +goose Up

-- 1. The coach note's "running" state (bug B5). A request that claims a
-- model run sets coach_started_at; storing the note clears it. While it is
-- recent (a lease: coach.RunLease), a second request for the same analysis
-- waits for the stored note instead of starting another paid run. A run
-- that died with its replica frees the lease when it ages out.
ALTER TABLE analyses ADD COLUMN coach_started_at timestamptz;

-- 2. A report changes state once: open -> dismissed | actioned
-- (moderation.Next). The updates already match state = 'open' only; this
-- trigger makes it a database rule too, as contact_requests_guard does for
-- contact requests. Allowed: resolving an open report, and the foreign-key
-- SET NULL of request_id and resolved_by when those rows are deleted.
-- +goose StatementBegin
CREATE FUNCTION reports_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.id <> OLD.id OR NEW.reporter_id <> OLD.reporter_id OR NEW.target_type <> OLD.target_type
       OR NEW.target_id <> OLD.target_id OR NEW.subject_id <> OLD.subject_id OR NEW.reason <> OLD.reason
       OR NEW.details <> OLD.details OR NEW.created_at <> OLD.created_at
       OR (OLD.state <> 'open' AND (NEW.state <> OLD.state OR NEW.resolved_at IS DISTINCT FROM OLD.resolved_at
                                    OR NEW.resolved_by IS NOT NULL AND NEW.resolved_by IS DISTINCT FROM OLD.resolved_by))
       OR (NEW.request_id IS NOT NULL AND NEW.request_id IS DISTINCT FROM OLD.request_id) THEN
        RAISE EXCEPTION 'report % cannot go from % to %', OLD.id, OLD.state, NEW.state
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER reports_guard BEFORE UPDATE ON reports
    FOR EACH ROW EXECUTE FUNCTION reports_guard();

-- +goose Down
DROP TRIGGER reports_guard ON reports;
DROP FUNCTION reports_guard();
ALTER TABLE analyses DROP COLUMN coach_started_at;
