-- Queries for the coach's scouting list and contact requests
-- (internal/scouting). The public card of each athlete comes from
-- internal/profile (CoachProfiles); no query here selects a profile's
-- contact columns, except the two marked "accepted only", which gate them
-- on the request state inside the SQL.

-- name: ScoutingPage :many
-- One page of the scouting list: discoverable, non-hidden profiles of
-- athletes who are not banned, filtered, best score first. best is the
-- athlete's best score of the filter's shot (or of any shot); -1 when
-- there is none, so those athletes come last. The cursor is the
-- (best, user_id) of the last row of the page before.
WITH candidates AS MATERIALIZED (
    SELECT p.user_id,
           coalesce((SELECT max(a.score)
                     FROM analyses a
                     WHERE a.user_id = p.user_id AND a.score IS NOT NULL
                       AND (sqlc.narg(shot_id)::smallint IS NULL OR a.shot_id = sqlc.narg(shot_id)::smallint)),
                    -1)::int AS best
    FROM profiles p
    JOIN users u ON u.id = p.user_id
    WHERE p.discoverable AND p.hidden_at IS NULL
      AND u.banned_at IS NULL AND u.role = 'athlete'
      AND (sqlc.narg(region)::text IS NULL OR p.region = sqlc.narg(region)::text)
      AND (sqlc.narg(age_band)::text IS NULL OR p.age_band = sqlc.narg(age_band)::text)
)
SELECT c.user_id, c.best
FROM candidates c
WHERE (sqlc.narg(shot_id)::smallint IS NULL OR c.best >= 0)
  AND (sqlc.narg(min_score)::int IS NULL OR c.best >= sqlc.narg(min_score)::int)
  AND (sqlc.narg(max_score)::int IS NULL OR (c.best >= 0 AND c.best <= sqlc.narg(max_score)::int))
  AND (sqlc.narg(after_best)::int IS NULL
       OR c.best < sqlc.narg(after_best)::int
       OR (c.best = sqlc.narg(after_best)::int AND c.user_id > sqlc.narg(after_id)::uuid))
ORDER BY c.best DESC, c.user_id
LIMIT sqlc.arg(row_limit);

-- name: ScoutingBestScores :many
-- The best score per shot of each athlete on a page, best first.
SELECT a.user_id, s.code, s.name, max(a.score)::smallint AS best
FROM analyses a
JOIN shots s ON s.id = a.shot_id
WHERE a.user_id = ANY (sqlc.arg(ids)::uuid[]) AND a.score IS NOT NULL
GROUP BY a.user_id, s.id, s.code, s.name
ORDER BY a.user_id, best DESC, s.code;

-- name: FindableAthlete :one
-- An athlete a coach may send a request to: in the scouting list now.
SELECT p.user_id
FROM profiles p
JOIN users u ON u.id = p.user_id
WHERE p.user_id = $1 AND p.discoverable AND p.hidden_at IS NULL
  AND u.banned_at IS NULL AND u.role = 'athlete';

-- name: LockCoachRequests :exec
-- Taken first when a coach sends a request, so two at once from one coach
-- run one after the other and the limits below count both.
SELECT pg_advisory_xact_lock(hashtextextended('contact_requests:' || sqlc.arg(coach_id)::uuid::text, 0));

-- name: CoachRequestCounts :one
SELECT count(*) FILTER (WHERE state = 'pending')::int                            AS pending,
       count(*) FILTER (WHERE created_at > now() - interval '24 hours')::int AS last_day
FROM contact_requests
WHERE coach_id = $1;

-- name: PairRequestState :one
-- The live (pending, accepted) or declined request of a coach to an athlete.
SELECT state FROM contact_requests
WHERE coach_id = $1 AND athlete_id = $2 AND state IN ('pending', 'accepted', 'declined');

-- name: CreateContactRequest :one
INSERT INTO contact_requests (coach_id, athlete_id, message, coach_email, coach_phone)
VALUES ($1, $2, $3, $4, sqlc.narg('coach_phone'))
RETURNING id, created_at;

-- name: GetRequestState :one
-- A request's state, seen by one side of it (the other side's id finds nothing).
SELECT state FROM contact_requests
WHERE id = sqlc.arg(id) AND (coach_id = sqlc.arg(user_id) OR athlete_id = sqlc.arg(user_id));

-- name: AthleteDecide :one
-- Accept or decline: only the athlete of the request, only while pending.
UPDATE contact_requests SET state = sqlc.arg(state), decided_at = now()
WHERE id = sqlc.arg(id) AND athlete_id = sqlc.arg(athlete_id) AND state = 'pending'
RETURNING id;

-- name: CoachWithdraw :one
-- Withdraw: only the coach of the request, only while pending.
UPDATE contact_requests SET state = 'withdrawn', decided_at = now()
WHERE id = sqlc.arg(id) AND coach_id = sqlc.arg(coach_id) AND state = 'pending'
RETURNING id;

-- name: CoachSentRequests :many
-- The coach's sent requests, newest first. The athlete's contact details
-- are joined only for an accepted request (accepted only): for any other
-- state the join finds no row and the columns are NULL.
-- card_visible says whether the coach may still see the athlete's public
-- card: while the athlete is in the scouting list (as FindableAthlete), or
-- after they accepted this request, unless the admin hid or banned them.
SELECT r.id, r.athlete_id, r.message, r.state, r.created_at, r.decided_at,
       shared.contact_email AS shared_email,
       shared.contact_phone AS shared_phone,
       shared.contact_note  AS shared_note,
       coalesce(p.hidden_at IS NULL AND u.banned_at IS NULL AND u.role = 'athlete'
                AND (p.discoverable OR r.state = 'accepted'), false)::bool AS card_visible
FROM contact_requests r
JOIN users u ON u.id = r.athlete_id
LEFT JOIN profiles p ON p.user_id = r.athlete_id
LEFT JOIN profiles shared ON shared.user_id = r.athlete_id AND r.state = 'accepted'
WHERE r.coach_id = $1
ORDER BY r.created_at DESC, r.id DESC
LIMIT $2;

-- name: AthleteInbox :many
-- The athlete's requests, newest first, with the coach's name. The coach's
-- contact details are joined only for an accepted request (accepted only).
SELECT r.id, u.display_name AS coach_name, r.message, r.state, r.created_at, r.decided_at,
       shared.coach_email AS shared_email,
       shared.coach_phone AS shared_phone
FROM contact_requests r
JOIN users u ON u.id = r.coach_id
LEFT JOIN contact_requests shared ON shared.id = r.id AND shared.state = 'accepted'
WHERE r.athlete_id = $1
ORDER BY r.created_at DESC, r.id DESC
LIMIT $2;

-- name: AthletePendingCount :one
SELECT count(*)::int FROM contact_requests WHERE athlete_id = $1 AND state = 'pending';
