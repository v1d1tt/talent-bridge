-- Queries for analyses and key frames (internal/analysis).

-- name: CreateAnalysis :one
-- The score columns are NULL when the shot + view is not scored yet (shot gate).
INSERT INTO analyses (user_id, fps, frame_count, pose_sequence, shot_id, handedness, view,
                      score, metrics, faults, phases, dtw_distance, closest_reference_id, scored_at, save_key)
VALUES ($1, $2, $3, $4, $5, $6, $7,
        sqlc.narg(score), sqlc.narg(metrics), sqlc.narg(faults), sqlc.narg(phases),
        sqlc.narg(dtw_distance), sqlc.narg(closest_reference_id),
        CASE WHEN sqlc.narg(score)::smallint IS NULL THEN NULL ELSE now() END,
        sqlc.narg(save_key))
RETURNING id, created_at;

-- name: GetAnalysisBySaveKey :one
-- The analysis this save already made, when the same save is sent again.
SELECT id FROM analyses WHERE user_id = $1 AND save_key = sqlc.arg(save_key)::uuid;

-- name: CreateKeyFrame :one
INSERT INTO key_frames (analysis_id, frame_index, object_path, phase)
VALUES ($1, $2, $3, sqlc.narg(phase))
RETURNING *;

-- name: CountAnalysesSince :one
SELECT count(*) FROM analyses WHERE user_id = $1 AND created_at > $2;

-- name: LockAthleteSaves :exec
-- Taken first when an athlete saves an analysis, so two saves at once from
-- one athlete run one after the other and the daily limit counts both.
SELECT pg_advisory_xact_lock(hashtextextended('analysis_save_events:' || sqlc.arg(user_id)::uuid::text, 0));

-- name: CountSavesSince :one
-- For the per-athlete daily limit: saves, also of analyses deleted since.
SELECT count(*) FROM analysis_save_events WHERE user_id = $1 AND saved_at > $2;

-- name: RecordSave :exec
INSERT INTO analysis_save_events (user_id) VALUES ($1);

-- name: DeleteOldSaves :exec
-- The limit looks back one day only; older rows are not needed.
DELETE FROM analysis_save_events WHERE user_id = $1 AND saved_at <= $2;

-- name: GetOwnAnalysis :one
-- Owner only: another user's id finds no row, so the API answers 404.
SELECT a.id, a.fps, a.frame_count, a.pose_sequence, a.created_at,
       s.code AS shot_code, s.name AS shot_name, a.handedness, a.view,
       a.score, a.metrics, a.faults, a.phases, a.dtw_distance,
       a.closest_reference_id, r.player AS closest_player, a.coaching
FROM analyses a
LEFT JOIN shots s ON s.id = a.shot_id
LEFT JOIN pro_references r ON r.id = a.closest_reference_id
WHERE a.id = $1 AND a.user_id = $2;

-- name: ListKeyFrames :many
SELECT * FROM key_frames WHERE analysis_id = $1 ORDER BY frame_index;

-- name: SetKeyFrameState :exec
-- Only a pending key frame changes, so a second check cannot undo a result.
UPDATE key_frames SET state = $2, byte_size = $3
WHERE id = $1 AND state = 'pending';

-- name: ListUnsettledKeyFrames :many
-- Key frames whose upload window closed before $1 and that are not final yet.
SELECT * FROM key_frames
WHERE settled_at IS NULL AND state <> 'uploaded' AND created_at < $1
ORDER BY created_at
LIMIT 200;

-- name: SettleKeyFrame :exec
UPDATE key_frames SET state = $2, byte_size = $3, settled_at = now()
WHERE id = $1 AND settled_at IS NULL;

-- name: DeleteOwnAnalysis :execrows
-- Owner only. The key frame rows and any profile picks of them go with it
-- (ON DELETE CASCADE). The pictures in Blob Storage are deleted first, by
-- the service.
DELETE FROM analyses WHERE id = $1 AND user_id = $2;
