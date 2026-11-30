-- Drills for every shot (after slice 7): each drill now belongs to a group
-- (fast, spin, batting), because a fault type means a different thing for a
-- batter than for a bowler. The first 15 drills are fast bowling drills.
-- 25 new drills (11 spin, 4 fast bowling front-on, 10 batting) were
-- reviewed and approved by the owner on 2026-11-30. The coach now shows up
-- to 2 drills under each fault, with no schedule (owner, 2026-11-30).
-- internal/coach/testdata/drills.json is the same list for the tests.
-- Additive: the live app keeps working while a preview runs this.

-- +goose Up
ALTER TABLE drills
    ADD COLUMN drill_group text NOT NULL DEFAULT 'fast' CHECK (drill_group IN ('fast', 'spin', 'batting'));

INSERT INTO drills (position, code, drill_group, name, description, dose, fixes) VALUES
    (160, 'spin_one_step', 'spin', 'One-step spin',
     'From a standing start, take one step into the crease and spin the ball to a target on a good length. Land on a firm front leg and finish over it.',
     '3 sets of 6 balls', ARRAY['front_knee.low', 'trunk_lean.low']::text[]),
    (170, 'spin_soft_land', 'spin', 'Soft front-foot landing',
     'From your approach, land the front foot with a small give in the knee, then brace and pivot over it. Do not land on a locked leg.',
     '3 sets of 6 balls', ARRAY['front_knee.high']::text[]),
    (180, 'spin_pivot', 'spin', 'Front-foot pivot',
     'Walk through to the front foot and pivot over it: the back hip drives through toward the target and the chest finishes facing the batter.',
     '3 sets of 8', ARRAY['trunk_lean.low', 'hip_shoulder_separation.low']::text[]),
    (190, 'spin_tall_approach', 'spin', 'Tall approach',
     'Walk in with the head upright and the eyes level, and stay tall until the front foot lands. Do not dive at the crease.',
     '3 sets of 6 balls', ARRAY['trunk_lean.high']::text[]),
    (200, 'spin_high_arm', 'spin', 'High-arm spin to a partner',
     'Stand side-on and spin the ball up to a partner with the bowling arm brushing past the ear and the elbow long.',
     '3 sets of 10', ARRAY['bowling_elbow.low', 'arm_angle.high']::text[]),
    (210, 'spin_coil', 'spin', 'Coil and unwind',
     'Walk through with the front arm high and the shoulders still closed as the front foot lands, then unwind and bowl.',
     '3 sets of 6', ARRAY['hip_shoulder_separation.low']::text[]),
    (220, 'spin_line', 'spin', 'Line drill for spinners',
     'Approach along a straight line on the ground. Land both feet on the line and let hips and shoulders turn together. Ask a coach to check your action.',
     '3 sets of 6 balls', ARRAY['hip_shoulder_separation.high']::text[]),
    (230, 'spin_stride_longer', 'spin', 'Stride markers (spin, longer)',
     'Mark where your front foot lands now and a half shoe-length further. Bowl from your approach and land on the far marker.',
     '3 sets of 6 balls', ARRAY['stride_length.low']::text[]),
    (240, 'spin_stride_shorter', 'spin', 'Stride markers (spin, shorter)',
     'Mark where your front foot lands now and a half shoe-length shorter. Bowl from your approach and land on the near marker.',
     '3 sets of 6 balls', ARRAY['stride_length.high']::text[]),
    (250, 'spin_eyes_level', 'spin', 'Eyes on the target',
     'Bowl at a target with the eyes level and the head over the front foot at release, then follow through along the line of the target.',
     '3 sets of 6 balls', ARRAY['head_position.low', 'head_position.high', 'side_lean.low', 'side_lean.high']::text[]),
    (260, 'spin_arm_path', 'spin', 'Arm-path check at a wall',
     'Stand side-on, close to a wall, and swing the bowling arm past the ear without touching the wall, then bowl three balls with the same path.',
     '3 sets of 8', ARRAY['arm_angle.low']::text[]),
    (270, 'fast_upright_tower', 'fast', 'Upright at the crease',
     'From a short run, land with the head over the front foot and the chest tall; hold the finish for two seconds without leaning to the side.',
     '3 sets of 6 balls', ARRAY['side_lean.high', 'side_lean.low']::text[]),
    (280, 'fast_head_target', 'fast', 'Head still to the target',
     'Bowl from a short run with the eyes level and fixed on the target until the ball is released.',
     '3 sets of 6 balls', ARRAY['head_position.high', 'head_position.low']::text[]),
    (290, 'fast_high_arm', 'fast', 'High arm past the ear',
     'Walk through to the release position and bowl with the bowling arm brushing past the ear, as close to vertical as is comfortable.',
     '3 sets of 6', ARRAY['arm_angle.high']::text[]),
    (300, 'fast_arm_path', 'fast', 'Arm-path check at a wall',
     'Stand side-on, close to a wall, swing the bowling arm past the ear without touching the wall, then bowl three balls with the same path.',
     '3 sets of 8', ARRAY['arm_angle.low']::text[]),
    (310, 'bat_stance_markers', 'batting', 'Stance-width markers',
     'Put two markers about shoulder-width apart, stand with a foot by each, and shadow-bat from that stance.',
     '3 sets of 10', ARRAY['stance_width.low', 'stance_width.high']::text[]),
    (320, 'bat_balanced_stance', 'batting', 'Balanced stance hold',
     'Take your stance with the weight on the balls of the feet, knees soft and the head still over your feet. Hold it while a partner counts to five, then play a shadow shot.',
     '3 sets of 8', ARRAY['trunk_lean.high', 'head_position.high']::text[]),
    (330, 'bat_head_over_knee', 'batting', 'Head over the front knee',
     'Shadow-bat the shot and hold the finish with the head over the front knee and the eyes level. Then play throw-downs the same way.',
     '3 sets of 10', ARRAY['head_position.low', 'trunk_lean.low']::text[]),
    (340, 'bat_stride_marker', 'batting', 'Stride to a marker',
     'Put a marker where your front foot should land for this shot. Play throw-downs and land the front foot on the marker.',
     '3 sets of 10 balls', ARRAY['stride_length.low']::text[]),
    (350, 'bat_short_stride', 'batting', 'Short-stride control',
     'Put a marker a little nearer than your usual stride and land the front foot on it, keeping the head over the knee.',
     '3 sets of 10 balls', ARRAY['stride_length.high']::text[]),
    (360, 'bat_knee_over_ball', 'batting', 'Front knee over the ball',
     'Play throw-downs with the front knee bent and over the ball at contact, the weight going forward.',
     '3 sets of 10 balls', ARRAY['front_knee.high']::text[]),
    (370, 'bat_firm_base', 'batting', 'Firm front leg',
     'Play throw-downs with a firm (not locked) front leg at contact, so the base stays stable through the shot.',
     '3 sets of 10 balls', ARRAY['front_knee.low']::text[]),
    (380, 'bat_top_hand', 'batting', 'Top-hand drives',
     'Hold the bat with the top hand only and play gentle throw-downs, keeping the front elbow high and the bat straight.',
     '3 sets of 10 balls', ARRAY['front_elbow.low', 'front_elbow.high']::text[]),
    (390, 'bat_side_on_shoulder', 'batting', 'Shoulder line at contact',
     'Shadow-bat in front of a mirror or a phone: at contact the front shoulder points down the pitch and the hips are a little behind it.',
     '3 sets of 10', ARRAY['hip_shoulder_separation.low', 'hip_shoulder_separation.high']::text[]),
    (400, 'bat_balance_finish', 'batting', 'Hold the finish',
     'Play throw-downs and hold the finish for two seconds, the weight under the head and no fall to either side.',
     '3 sets of 10 balls', ARRAY['side_lean.low', 'side_lean.high']::text[]);

-- +goose Down
DELETE FROM drills WHERE position >= 160;
ALTER TABLE drills DROP COLUMN drill_group;
