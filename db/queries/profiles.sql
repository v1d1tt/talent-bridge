-- Queries for athlete profiles and guardian consent (internal/profile).
-- The coach-facing queries (CoachProfile*) select the public card only:
-- their row types have no contact or guardian columns at all.

-- name: ListAgeBands :many
SELECT * FROM age_bands ORDER BY sort_order;

-- name: ListRegions :many
SELECT * FROM regions ORDER BY sort_order;

-- name: GetOwnProfile :one
SELECT * FROM profiles WHERE user_id = $1;

-- name: LockOwnProfile :one
-- Taken first in every transaction that changes discoverable or consent, so
-- "turn on" and "withdraw consent" run one after the other, never at once.
SELECT * FROM profiles WHERE user_id = $1 FOR UPDATE;

-- name: UpsertProfile :exec
-- Saves the details. Discoverable is not touched here: it has its own route,
-- and neither is hidden_at (the admin's). A new profile starts hidden when
-- the admin's latest hide or unhide of this athlete was a hide, so deleting
-- a hidden profile and saving it again does not undo the hide (slice 11).
INSERT INTO profiles (user_id, display_name, age_band, region, handedness, bio,
                      contact_email, contact_phone, contact_note, hidden_at)
VALUES ($1, $2, sqlc.narg('age_band'), sqlc.narg('region'), sqlc.narg('handedness'), $3,
        sqlc.narg('contact_email'), sqlc.narg('contact_phone'), sqlc.narg('contact_note'),
        CASE WHEN (SELECT l.action FROM moderation_log l
                   WHERE l.subject_id = $1 AND l.action IN ('hide', 'unhide')
                   ORDER BY l.id DESC LIMIT 1) = 'hide'
             THEN now() END)
ON CONFLICT (user_id) DO UPDATE
SET display_name  = EXCLUDED.display_name,
    age_band      = EXCLUDED.age_band,
    region        = EXCLUDED.region,
    handedness    = EXCLUDED.handedness,
    bio           = EXCLUDED.bio,
    contact_email = EXCLUDED.contact_email,
    contact_phone = EXCLUDED.contact_phone,
    contact_note  = EXCLUDED.contact_note,
    updated_at    = now();

-- name: SetDiscoverable :exec
UPDATE profiles SET discoverable = $2, updated_at = now() WHERE user_id = $1;

-- name: ListOwnUploadedKeyFrames :many
-- The key frames an athlete may put on the profile: their own, uploaded.
SELECT k.id, k.object_path, k.frame_index, a.id AS analysis_id, a.created_at AS analysis_created_at
FROM key_frames k
JOIN analyses a ON a.id = k.analysis_id
WHERE a.user_id = $1 AND k.state = 'uploaded'
ORDER BY a.created_at DESC, k.frame_index
LIMIT 60;

-- name: CountOwnUploadedKeyFrames :one
-- How many of the given ids are the athlete's own uploaded key frames.
SELECT count(*)
FROM key_frames k
JOIN analyses a ON a.id = k.analysis_id
WHERE a.user_id = $1 AND k.state = 'uploaded' AND k.id = ANY(sqlc.arg('ids')::uuid[]);

-- name: ListProfileKeyFrameIDs :many
SELECT key_frame_id FROM profile_key_frames WHERE user_id = $1 ORDER BY position;

-- name: DeleteProfileKeyFrames :exec
DELETE FROM profile_key_frames WHERE user_id = $1;

-- name: AddProfileKeyFrame :exec
INSERT INTO profile_key_frames (user_id, key_frame_id, position) VALUES ($1, $2, $3);

-- name: GetGuardianConsent :one
SELECT * FROM guardian_consents WHERE user_id = $1;

-- name: UpsertGuardianConsent :one
INSERT INTO guardian_consents (user_id, guardian_email)
VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE
SET guardian_email = EXCLUDED.guardian_email, consented_at = now()
RETURNING *;

-- name: DeleteGuardianConsent :exec
DELETE FROM guardian_consents WHERE user_id = $1;

-- name: CoachProfiles :many
-- The public card only, for one or more athletes. Never add a contact_*
-- column or a guardian join here: every coach-facing response is built from
-- this row (internal/profile CoachView), and its type is pinned by a test.
SELECT p.user_id, p.display_name, p.age_band, ab.name AS age_band_name,
       p.region, r.name AS region_name, p.handedness, p.bio
FROM profiles p
LEFT JOIN age_bands ab ON ab.code = p.age_band
LEFT JOIN regions r ON r.code = p.region
WHERE p.user_id = ANY (sqlc.arg(ids)::uuid[]);

-- name: CoachProfileKeyFrames :many
-- The chosen, uploaded key frames of one or more athletes, in card order.
SELECT pk.user_id, k.object_path
FROM profile_key_frames pk
JOIN key_frames k ON k.id = pk.key_frame_id
WHERE pk.user_id = ANY (sqlc.arg(ids)::uuid[]) AND k.state = 'uploaded'
ORDER BY pk.user_id, pk.position;

-- name: DeleteOwnProfile :execrows
-- The athlete's own "delete my profile": the card, contact details, key
-- frame picks and guardian consent go (the last two by ON DELETE CASCADE).
-- The analyses and their key frames stay.
DELETE FROM profiles WHERE user_id = $1;
