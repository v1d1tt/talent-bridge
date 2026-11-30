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
-- Takes one of the analysis's model runs, only when there is no coaching
-- yet or the stored one is a fallback with a retryable reason, and while
-- runs are left. No row: nothing to run.
UPDATE analyses SET coach_attempts = coach_attempts + 1
WHERE id = $1 AND user_id = $2 AND score IS NOT NULL
  AND coach_attempts < sqlc.arg(max_attempts)::smallint
  AND (coaching IS NULL OR (coaching->>'source' = 'fallback' AND coaching->>'reason' = ANY (sqlc.arg(retry_reasons)::text[])))
RETURNING coach_attempts;

-- name: SaveCoaching :execrows
-- Never replaces the agent's coaching: a late fallback from a second,
-- slower request cannot overwrite it.
UPDATE analyses SET coaching = $3
WHERE id = $1 AND user_id = $2 AND (coaching IS NULL OR coaching->>'source' = 'fallback');
