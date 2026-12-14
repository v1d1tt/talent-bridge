-- Queries for shots, pro references and shot gates (internal/reference).

-- name: GetShotByCode :one
SELECT * FROM shots WHERE code = $1;

-- name: LockShotGate :one
-- Taken first in the transaction that adds a reference, so two new
-- references of the same shot + view are counted one after the other.
SELECT shot_id FROM shot_gates WHERE shot_id = $1 AND view = $2 FOR UPDATE;

-- name: CreateReference :one
-- A second import of the same old file finds a conflict and returns no row.
INSERT INTO pro_references (shot_id, view, player, handedness, source, origin, fps, frame_count, pose_sequence, created_by, save_key)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, sqlc.narg(save_key))
ON CONFLICT (source) WHERE origin = 'legacy_csv' DO NOTHING
RETURNING id, created_at;

-- name: GetReferenceBySaveKey :one
-- The reference this save already made, when the same save is sent again.
SELECT id FROM pro_references WHERE created_by = $1 AND save_key = sqlc.arg(save_key)::uuid;

-- name: RecountShotGate :exec
-- Counts browser references only (ADR 0008: old CSV references are not comparable).
UPDATE shot_gates g
SET reference_count = (
    SELECT count(*) FROM pro_references r
    WHERE r.shot_id = g.shot_id AND r.view = g.view AND r.origin = 'browser'
)
WHERE g.shot_id = $1 AND g.view = $2;

-- name: ListReferences :many
-- The reference register: no pose sequences, those load one at a time.
SELECT r.id, s.code AS shot_code, s.name AS shot_name, s.discipline, r.view, r.player,
       r.handedness, r.source, r.origin, r.fps, r.frame_count, r.created_at
FROM pro_references r
JOIN shots s ON s.id = r.shot_id
ORDER BY s.sort_order, r.view, r.created_at;

-- name: GetReference :one
SELECT r.id, s.code AS shot_code, s.name AS shot_name, s.discipline, r.view, r.player,
       r.handedness, r.source, r.origin, r.fps, r.frame_count, r.pose_sequence, r.created_at
FROM pro_references r
JOIN shots s ON s.id = r.shot_id
WHERE r.id = $1;

-- name: ListShotGates :many
-- One row per shot + view, with the old CSV references counted apart.
SELECT s.code AS shot_code, s.name AS shot_name, s.discipline, g.view, g.reference_count,
       (SELECT count(*) FROM pro_references r
        WHERE r.shot_id = g.shot_id AND r.view = g.view AND r.origin = 'legacy_csv') AS legacy_count,
       g.lopo_passed, g.lopo_run_at, g.enabled
FROM shot_gates g
JOIN shots s ON s.id = g.shot_id
ORDER BY s.sort_order, g.view;

-- name: GetAdminIDByEmail :one
-- For the one-time import (cmd/import-legacy): the admin it records as created_by.
SELECT id FROM users WHERE lower(email) = lower($1) AND role = 'admin' AND banned_at IS NULL;

-- name: ListReferenceSet :many
-- The reference set of one shot + view: browser references only (ADR 0008),
-- with their pose sequences, for scoring and the leave-one-pro-out test.
SELECT r.id, r.player, r.handedness, r.pose_sequence
FROM pro_references r
JOIN shots s ON s.id = r.shot_id
WHERE s.code = $1 AND r.view = $2 AND r.origin = 'browser'
ORDER BY r.created_at, r.id;

-- name: GetShotGate :one
SELECT s.id AS shot_id, s.code AS shot_code, g.view, g.reference_count, g.lopo_passed, g.enabled
FROM shot_gates g
JOIN shots s ON s.id = g.shot_id
WHERE s.code = $1 AND g.view = $2;

-- name: SetShotGateResult :exec
-- The leave-one-pro-out result. The gate opens only with a pass and enough
-- references (the table's CHECK holds the same rule).
UPDATE shot_gates g
SET lopo_passed = sqlc.arg(passed)::boolean,
    lopo_run_at = now(),
    enabled     = sqlc.arg(passed)::boolean AND g.reference_count >= 3
FROM shots s
WHERE s.id = g.shot_id AND s.code = sqlc.arg(shot_code) AND g.view = sqlc.arg(view);

-- name: ListShots :many
-- The shot list for athletes, with whether each view is scored.
SELECT s.code, s.name, s.discipline,
       bool_or(g.enabled) FILTER (WHERE g.view = 'side_on')  AS side_on_scored,
       bool_or(g.enabled) FILTER (WHERE g.view = 'front_on') AS front_on_scored
FROM shots s
JOIN shot_gates g ON g.shot_id = s.id
GROUP BY s.id
ORDER BY s.sort_order;

-- name: DeleteReference :one
-- Analyses that named it as the closest pro keep their score: the link
-- becomes NULL (00005_scoring.sql, ON DELETE SET NULL).
DELETE FROM pro_references WHERE id = $1
RETURNING shot_id, view;

-- name: CloseShotGate :exec
-- Taken with a delete, before the recount: the set has changed, so the gate
-- is off until the leave-one-pro-out test passes again.
UPDATE shot_gates SET lopo_passed = false, enabled = false
WHERE shot_id = $1 AND view = $2;
