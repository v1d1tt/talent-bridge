# Shot detection: shot groups and the 2 nearest references

## The problem

Until December 2026 only fast bowling side-on had references in the test data, so the detection accuracy test was easy (3 of 3). When all five live sets were exported (fast bowling 12, off spin 5, leg spin 7, forward defence 4, cover drive 4: 32 references), the test found only **53%** of the held-out references as their own shot. 11 of 12 fast bowling references were guessed as leg spin.

Two causes:

1. **The mean over the whole set favours tight sets.** The leg spin set has 3 clips of Rashid Khan and 2 of Adil Rashid. Their mean distance to any bowling clip was low. The fast bowling set has 12 clips of 8 bowlers, so its mean was high, even for a fast bowling clip.
2. **The pose alone does not tell pace from spin.** Detection compares 5 joint angles that every shot shares (both knees, the arm's elbow, the arm against the body, the trunk lean). A pace and a spin delivery have the same shape of action. The run-up speed would help, but broadcast cameras pan with the bowler, so speed in the picture is not real speed.

## What was tried (accuracy on the 32 references)

| Change | Accuracy |
|---|---|
| Mean distance to the whole set (before) | 0.53 |
| Distance divided by the set's own spread | 0.56 |
| Nearest reference only | 0.69 |
| Mean of the 2 nearest references | 0.75 |
| + hip speed, stride or hand-gap features (grid search) | 0.47 - 0.81 |

The one 0.81 came from one point of the grid; its neighbours were 0.75 - 0.78. That is tuning to these 32 clips, not a better rule, so it was not used.

Bowling against batting was right 31 of 32 times. Almost every miss was pace against spin.

## What the app does now

- **The athlete says the shot group first**: batting, pace bowling or spin bowling (new analysis page, `group` in `POST /api/analyses/detect`). Detection picks the shot only among the offered sets of that group. There is no default: a wrong one would hide the right shot. The clip picker shows only after the choice.
- **A set's distance is the mean of its 2 nearest references** (`DetectNearest` in `internal/scoring/detect.go`). One odd reference cannot pull a set close, and a set's size no longer matters.
- **The accuracy test runs within groups**, as the app does. Result: **0.94** (30 of 32). The two misses: one Babar Azam cover drive found as forward defence, and one Nathan Lyon off spin found as leg spin.

## Limits

- Off spin against leg spin, and batting shots against each other, still come from the pose alone. The confirm step lets the athlete change the guess.
- The sets are small (4 - 12 references, several clips of the same player). The numbers will move as references are added; CI reruns the test on every export.
