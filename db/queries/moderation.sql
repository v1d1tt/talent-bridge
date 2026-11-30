-- Queries for reports, the admin queue, hide, ban and the audit log
-- (internal/moderation, ADR 0005).

-- ---------------------------------------------------------------- reports

-- name: LockReporter :exec
-- Taken first when a user sends a report, so two at once from one user run
-- one after the other and the limit below counts both.
SELECT pg_advisory_xact_lock(hashtextextended('reports:' || sqlc.arg(reporter_id)::uuid::text, 0));

-- name: ReporterCountLastDay :one
SELECT count(*)::int FROM reports
WHERE reporter_id = $1 AND created_at > now() - interval '24 hours';

-- name: OpenReportExists :one
SELECT EXISTS (
    SELECT 1 FROM reports
    WHERE reporter_id = $1 AND target_type = $2 AND target_id = $3 AND state = 'open'
);

-- name: ReportableProfile :one
-- An athlete's profile a coach may report: one the coach can see now (in
-- the scouting list) or one they have a contact request with.
SELECT p.user_id
FROM profiles p
JOIN users u ON u.id = p.user_id
WHERE p.user_id = sqlc.arg(athlete_id) AND u.role = 'athlete'
  AND ((p.discoverable AND p.hidden_at IS NULL AND u.banned_at IS NULL)
       OR EXISTS (SELECT 1 FROM contact_requests r
                  WHERE r.athlete_id = p.user_id AND r.coach_id = sqlc.arg(coach_id)));

-- name: ReportableRequest :one
-- A contact request the athlete received, with the coach who sent it.
SELECT id, coach_id FROM contact_requests
WHERE id = sqlc.arg(id) AND athlete_id = sqlc.arg(athlete_id);

-- name: CreateReport :one
INSERT INTO reports (reporter_id, target_type, target_id, subject_id, request_id, reason, details)
VALUES ($1, $2, $3, $4, sqlc.narg('request_id'), $5, $6)
RETURNING id, created_at;

-- ---------------------------------------------------------------- the queue

-- name: OpenReports :many
-- One page of the admin's queue, oldest first, with the reporter, the
-- subject and the request a report was made from. The cursor is the id of
-- the last report of the page before (keyset paging on (created_at, id)). The subject's email is for the admin
-- only; this query serves an admin-only route.
SELECT rp.id, rp.target_type, rp.target_id, rp.reason, rp.details, rp.created_at,
       rp.reporter_id, ru.display_name AS reporter_name, ru.role AS reporter_role,
       rp.subject_id, su.display_name AS subject_name, su.email AS subject_email,
       su.role AS subject_role, su.banned_at AS subject_banned_at,
       sp.hidden_at AS subject_hidden_at, (sp.user_id IS NOT NULL)::bool AS subject_has_profile,
       rq.id AS request_id, rq.message AS request_message, rq.state AS request_state,
       rq.created_at AS request_created_at,
       (SELECT count(*) FROM reports o WHERE o.subject_id = rp.subject_id AND o.state = 'open')::int AS open_on_subject
FROM reports rp
JOIN users ru ON ru.id = rp.reporter_id
JOIN users su ON su.id = rp.subject_id
LEFT JOIN profiles sp ON sp.user_id = rp.subject_id
LEFT JOIN contact_requests rq ON rq.id = rp.request_id
WHERE rp.state = 'open'
  AND (sqlc.narg(after)::uuid IS NULL
       OR (rp.created_at, rp.id) > (SELECT a.created_at, a.id FROM reports a WHERE a.id = sqlc.narg(after)::uuid))
ORDER BY rp.created_at, rp.id
LIMIT sqlc.arg(row_limit);

-- name: OpenReportCount :one
SELECT count(*)::int FROM reports WHERE state = 'open';

-- name: GetOpenReport :one
-- A report the admin acts on. The report and its subject are locked, so two
-- admin actions on them run one after the other.
SELECT rp.id, rp.target_type, rp.subject_id, su.role AS subject_role, su.banned_at AS subject_banned_at
FROM reports rp
JOIN users su ON su.id = rp.subject_id
WHERE rp.id = $1 AND rp.state = 'open'
FOR UPDATE OF rp, su;

-- name: ResolveReport :exec
UPDATE reports SET state = sqlc.arg(state), resolved_at = now(), resolved_by = sqlc.arg(admin_id)
WHERE id = sqlc.arg(id) AND state = 'open';

-- name: ResolveSubjectReports :execrows
-- After a hide (profile reports only) or a ban (every report), the other
-- open reports about the same user are actioned too (state: moderation.Next).
UPDATE reports SET state = sqlc.arg(state), resolved_at = now(), resolved_by = sqlc.arg(admin_id)
WHERE subject_id = sqlc.arg(subject_id) AND state = 'open'
  AND (sqlc.narg(target_type)::report_target IS NULL OR target_type = sqlc.narg(target_type)::report_target);

-- ---------------------------------------------------------------- actions

-- name: HideProfile :execrows
UPDATE profiles SET hidden_at = now() WHERE user_id = $1 AND hidden_at IS NULL;

-- name: UnhideProfile :execrows
UPDATE profiles SET hidden_at = NULL WHERE user_id = $1 AND hidden_at IS NOT NULL;

-- name: BanSubject :execrows
-- Never an admin: the admin role comes from config, and the owner must not
-- lock themself out.
UPDATE users SET banned_at = now()
WHERE id = $1 AND banned_at IS NULL AND role IS DISTINCT FROM 'admin';

-- name: UnbanUser :execrows
UPDATE users SET banned_at = NULL WHERE id = $1 AND banned_at IS NOT NULL;

-- name: WithdrawCoachPending :execrows
-- A banned coach's pending contact requests are withdrawn, so no athlete
-- answers a banned coach. Answered requests stay as they are.
UPDATE contact_requests SET state = 'withdrawn', decided_at = now()
WHERE coach_id = $1 AND state = 'pending';

-- name: LogModeration :exec
INSERT INTO moderation_log (admin_id, action, subject_id, report_id)
VALUES ($1, $2, $3, sqlc.narg('report_id'));

-- ---------------------------------------------------------------- the register

-- name: HiddenProfiles :many
SELECT p.user_id, p.display_name, u.email, p.hidden_at
FROM profiles p
JOIN users u ON u.id = p.user_id
WHERE p.hidden_at IS NOT NULL
ORDER BY p.hidden_at DESC
LIMIT $1;

-- name: BannedUsers :many
SELECT id, display_name, email, role, banned_at
FROM users
WHERE banned_at IS NOT NULL
ORDER BY banned_at DESC
LIMIT $1;

-- name: ModerationLog :many
-- The newest admin actions, with the names as they are now.
SELECT l.id, l.action, l.created_at, l.report_id,
       l.admin_id, au.display_name AS admin_name,
       l.subject_id, su.display_name AS subject_name
FROM moderation_log l
LEFT JOIN users au ON au.id = l.admin_id
LEFT JOIN users su ON su.id = l.subject_id
ORDER BY l.id DESC
LIMIT $1;
