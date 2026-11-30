-- Queries for the athlete's own history page (internal/history).
-- Every query takes the signed-in user's id, so it reads that athlete's
-- sessions only. The coach agent's get_history tool (slice 7) reads the
-- same rows for its own use; see docs/learning/08.md.

-- name: HistoryShots :many
-- The shots the athlete has sessions of, most recent first.
SELECT s.code, s.name, count(*) AS sessions, count(a.score) AS scored,
       max(a.created_at)::timestamptz AS last_at
FROM analyses a
JOIN shots s ON s.id = a.shot_id
WHERE a.user_id = $1
GROUP BY s.id, s.code, s.name
ORDER BY max(a.created_at) DESC;

-- name: HistoryUnfiled :one
-- Sessions saved before slice 5, when a session had no shot.
SELECT count(*) FROM analyses WHERE user_id = $1 AND shot_id IS NULL;

-- name: HistorySessions :many
-- One page of the athlete's sessions of one shot, newest first. The cursor
-- is the (created_at, id) of the last row of the page before; with no
-- cursor the page starts at the newest session. The index
-- analyses (user_id, created_at) finds the athlete's rows; an index on
-- (user_id, shot_id, created_at, id) would serve this in order and is
-- planned for slice 10 (docs/learning/08.md).
SELECT a.id, a.created_at, a.view, a.score, a.closest_reference_id,
       r.player AS closest_player,
       (a.faults -> 0)::jsonb AS top_fault,
       coalesce(jsonb_array_length(a.faults), 0)::int AS fault_count
FROM analyses a
LEFT JOIN pro_references r ON r.id = a.closest_reference_id
WHERE a.user_id = sqlc.arg(user_id) AND a.shot_id = sqlc.arg(shot_id)
  AND (sqlc.narg(before_at)::timestamptz IS NULL
       OR (a.created_at, a.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(row_limit);

-- name: HistoryTrend :many
-- The scored sessions of one shot, newest first (the page reverses them).
SELECT a.id, a.created_at, a.view, a.score::smallint AS score
FROM analyses a
WHERE a.user_id = $1 AND a.shot_id = $2 AND a.score IS NOT NULL
ORDER BY a.created_at DESC, a.id DESC
LIMIT $3;

-- name: HistoryCompare :many
-- Two (or fewer, when an id is not the athlete's) sessions to compare.
SELECT a.id, a.created_at, a.view, a.score, a.metrics,
       s.code AS shot_code, s.name AS shot_name,
       a.closest_reference_id, r.player AS closest_player
FROM analyses a
LEFT JOIN shots s ON s.id = a.shot_id
LEFT JOIN pro_references r ON r.id = a.closest_reference_id
WHERE a.user_id = sqlc.arg(user_id) AND a.id = ANY (sqlc.arg(ids)::uuid[]);
