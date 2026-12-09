-- Queries for the coach agent (internal/coach). Kept in their own file: the
-- history query here is the agent's minimal get_history, not the history API.

-- name: ListDrills :many
SELECT code, drill_group, name, description, dose, fixes FROM drills ORDER BY position;

-- name: GetCoachSession :one
-- Owner only: another user's id finds no row, so the API answers 404.
SELECT a.id, a.user_id, a.shot_id, s.code AS shot_code, s.name AS shot_name, a.score, a.faults, a.metrics,
       a.coaching, a.coach_attempts, a.created_at, u.display_name
FROM analyses a
JOIN users u ON u.id = a.user_id
LEFT JOIN shots s ON s.id = a.shot_id
WHERE a.id = $1 AND a.user_id = $2;

-- name: RecentScoredSessions :many
-- get_history: the athlete's own earlier scored sessions of the same shot,
-- newest first.
SELECT created_at, score, faults FROM analyses
WHERE user_id = $1 AND shot_id = $2 AND score IS NOT NULL AND created_at < $3
ORDER BY created_at DESC
LIMIT 10;

-- name: ClaimCoachRun :one
-- Takes one of the analysis's model runs (coach.Decide = run): only when
-- there is no coaching yet or the stored one is a fallback with a
-- retryable reason, while runs are left, and while no other run holds the
-- lease. It takes the lease. No row: nothing to run now.
UPDATE analyses SET coach_attempts = coach_attempts + 1, coach_started_at = now()
WHERE id = $1 AND user_id = $2 AND score IS NOT NULL
  AND coach_attempts < sqlc.arg(max_attempts)::smallint
  AND (coaching IS NULL OR (coaching->>'source' = 'fallback' AND coaching->>'reason' = ANY (sqlc.arg(retry_reasons)::text[])))
  AND (coach_started_at IS NULL OR coach_started_at <= now() - make_interval(secs => sqlc.arg(lease_seconds)::float8))
RETURNING coach_attempts;

-- name: GetCoachRun :one
-- The facts coach.RunStateOf reads: what is stored, the runs used, and
-- whether a claimed run still holds the lease (by the database clock).
SELECT coalesce(coaching->>'source', '')::text AS source, coalesce(coaching->>'reason', '')::text AS reason,
       coach_attempts,
       coalesce(coach_started_at > now() - make_interval(secs => sqlc.arg(lease_seconds)::float8), false)::bool AS running
FROM analyses
WHERE id = $1 AND user_id = $2;

-- name: SaveCoaching :execrows
-- Never replaces the agent's coaching: a late fallback from a second,
-- slower request cannot overwrite it. Ends the run (frees the lease).
UPDATE analyses SET coaching = $3, coach_started_at = NULL
WHERE id = $1 AND user_id = $2 AND (coaching IS NULL OR coaching->>'source' = 'fallback');

-- name: ReleaseCoachRun :exec
-- Frees the lease of a run that stored nothing (an error before the save).
UPDATE analyses SET coach_started_at = NULL WHERE id = $1 AND user_id = $2;

-- name: TakeCoachDayRun :one
-- Takes one of the day's paid model runs, over all athletes (UTC day). No
-- row: the day's cap is used up, so the caller serves the template note.
-- The upsert is one statement, so two requests at once cannot both take the
-- last run.
INSERT INTO coach_day_runs (day, runs) VALUES ((now() AT TIME ZONE 'UTC')::date, 1)
ON CONFLICT (day) DO UPDATE SET runs = coach_day_runs.runs + 1
WHERE coach_day_runs.runs < sqlc.arg(max_runs)::int
RETURNING runs;
