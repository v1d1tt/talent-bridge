-- Slice 7: the drill catalogue (GLOSSARY: drill) and the coach agent's
-- bookkeeping on analyses. Additive only: the preview app and the live app
-- share one database.
--
-- The 15 drills were reviewed and approved by the owner on 2026-11-30.
-- internal/coach/testdata/drills.json is the same list for the tests and
-- the eval; a database test keeps the two equal. Each drill fixes fault
-- types: a metric plus a direction (low = below the pros' range, high =
-- above it). target_bowling fixes none: it closes every week of a plan.

-- +goose Up
CREATE TABLE drills (
    code        text     PRIMARY KEY CHECK (code ~ '^[a-z_]+$'),
    position    smallint NOT NULL UNIQUE,  -- catalogue order
    name        text     NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    description text     NOT NULL CHECK (char_length(description) BETWEEN 1 AND 400),
    dose        text     NOT NULL CHECK (char_length(dose) BETWEEN 1 AND 40),
    fixes       text[]   NOT NULL DEFAULT '{}'   -- fault types, for example 'front_knee.low'
);

INSERT INTO drills (position, code, name, description, dose, fixes) VALUES
    (10, 'brace_walkthrough', 'Front-leg brace walk-through',
     'Walk three steps into your delivery stride with no ball. Land on the front foot and hold the release position for two seconds with the front knee firm.',
     '3 sets of 6', ARRAY['front_knee.low']::text[]),
    (20, 'step_and_bowl', 'Step-and-bowl',
     'From a standing start, take one step into front-foot contact and bowl at a target. Think "land firm, stay tall" on the front leg.',
     '3 sets of 6 balls', ARRAY['front_knee.low', 'trunk_lean.low']::text[]),
    (30, 'single_leg_landing', 'Single-leg landing hold',
     'Step off a low box or step onto your front leg and hold for three seconds, knee over the toes and not caving in. Builds the strength to brace.',
     '3 sets of 8 per leg', ARRAY['front_knee.low']::text[]),
    (40, 'soft_landing', 'Soft-landing stride',
     'From a short run, land the front foot with a small give in the knee, then brace. Do not lock the knee straight at landing.',
     '3 sets of 6 balls', ARRAY['front_knee.high']::text[]),
    (50, 'towel_drill', 'Towel drill',
     'Bowl with a small towel held in the bowling hand, from a short run. A long, straight arm makes the towel snap forward at release.',
     '3 sets of 8', ARRAY['bowling_elbow.low']::text[]),
    (60, 'wall_arm_circles', 'Straight-arm wall circles',
     'Stand side-on, close to a wall. Swing the bowling arm in slow full circles, keeping the elbow long and the arm brushing past the ear.',
     '3 sets of 10', ARRAY['bowling_elbow.low']::text[]),
    (70, 'kneeling_bowling', 'Kneeling bowling',
     'Kneel on the back knee, front foot forward, and bowl to a partner. Only the upper body works: arm long, chest drives over the front leg.',
     '3 sets of 8', ARRAY['bowling_elbow.low', 'trunk_lean.low']::text[]),
    (80, 'chest_to_target', 'Chest-to-target follow-through',
     'From a short run, bowl and finish with the chest over the front knee and the bowling hand past the opposite hip.',
     '3 sets of 6 balls', ARRAY['trunk_lean.low']::text[]),
    (90, 'tall_gather', 'Tall gather',
     'Run in and jump into the gather with the head over the back foot. Stay tall until the front foot lands; do not dive at the crease.',
     '3 sets of 6', ARRAY['trunk_lean.high']::text[]),
    (100, 'coil_hold', 'Coil hold at back-foot contact',
     'Walk through to back-foot contact and hold: front arm high, shoulders still closed while the hips begin to open. Then bowl.',
     '3 sets of 6', ARRAY['hip_shoulder_separation.low']::text[]),
    (110, 'med_ball_side_throw', 'Medicine-ball side throws',
     'Stand side-on to a wall with a light medicine ball. Turn the hips first, then the shoulders, and throw against the wall.',
     '3 sets of 8 per side', ARRAY['hip_shoulder_separation.low']::text[]),
    (120, 'line_drill', 'Line drill',
     'Run along a straight line on the ground. Land the back foot and the front foot on the line, with hips and shoulders turning together. Ask a coach to check your action.',
     '3 sets of 6 balls', ARRAY['hip_shoulder_separation.high']::text[]),
    (130, 'stride_markers_longer', 'Stride markers (longer)',
     'Put a marker where your front foot lands now and one a shoe-length further. Bowl from a short run and land on the far marker.',
     '3 sets of 6 balls', ARRAY['stride_length.low']::text[]),
    (140, 'stride_markers_shorter', 'Stride markers (shorter)',
     'Put a marker where your front foot lands now and one a shoe-length shorter. Bowl from a short run and land on the near marker.',
     '3 sets of 6 balls', ARRAY['stride_length.high']::text[]),
    (150, 'target_bowling', 'Target bowling',
     'Bowl at a target (a cone or a shoe on a length) from your full run-up. Check your landing on each ball.',
     '6 overs', '{}'::text[]);

-- coaching (jsonb, from slice 3) holds the coach agent's result. A fallback
-- after a model error or timeout may be retried; coach_attempts caps the
-- model runs per analysis (internal/coach/service.go).
ALTER TABLE analyses
    ADD COLUMN coach_attempts smallint NOT NULL DEFAULT 0 CHECK (coach_attempts >= 0);

-- +goose Down
ALTER TABLE analyses DROP COLUMN coach_attempts;
DROP TABLE drills;
