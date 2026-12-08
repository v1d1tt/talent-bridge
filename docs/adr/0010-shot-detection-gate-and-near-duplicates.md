# 0010. Shot detection, a shot gate on every route, and near-duplicate references

- Status: accepted
- Date: 2026-11-30

## Context
Slice 6 adds shot detection with a confirm step (ADR 0002 point 7) and opens the shot gate to all 15 shots and both views. Three questions were open:

1. How the server guesses the shot, and how sure it says it is.
2. What "offered" means once every shot has rules: can an athlete still save a clip of a shot with no references (slices 3-5 saved it without a score)?
3. A weakness found in slice 5: a clip that **is** one of the references (the owner uploaded Hardik Pandya's reference clip as an athlete) scored 100, with itself as the closest pro.

Measured while building (docs/learning/06.md):

- Two pros of one set differ by 13-16° per aligned frame; three indoor deliveries of one amateur differ by 6-12°.
- The **same video** read by the pose model in Playwright's Chromium and in the desktop app's browser came out **7.4°** apart; read twice in the same browser, **0.0°**.
- With the non-bowling arm in the detection angles, all three pros were guessed as an amateur set; without it, 2 of 3 were right.

## Decision
1. **Detection = the nearest offered set by mean DTW distance.** For each offered set of the clip's view, the clip is read with that shot's phase rules (a set whose rules refuse the clip does not match), and compared with each reference on the angles every shot shares: both knees, the right arm's elbow and its angle against the body (after mirroring), and the trunk lean. The left arm is left out (it is the far arm in most side-on clips).
2. **Confidence = (d2 − d1) / d2**, the gap to the second-nearest set as a share of its distance, 0 to 1. A second shot whose rules refuse the clip counts as infinitely far (1). With one offered set in the view there is no confidence (null). The page shows it as words (Clear ≥ 0.3, Close call ≥ 0.1, Unsure) with the number (owner's choice).
3. **The gate is enforced on every route.** `POST /api/analyses/detect` only chooses among offered sets, and `POST /api/analyses` refuses a shot + view that is not offered (422 `shot_not_offered`), so there is no more "saved without a score". The server re-runs detection on save and keeps its guess in the `metrics` column (no migration), so a later slice can measure how often athletes change it.
4. **Near-duplicates are left out, not refused.** A reference closer than **2°** to the clip is left out of the clip's comparison (score and detection) and named on the result page. The clip scores against the other pros: Hardik's own clip now scores 36, his leave-one-pro-out score, instead of 100.
5. **"3 references" means 3 different clips.** The leave-one-pro-out test leaves out copies too, and each reference must still be compared with 2 others, so copies of one video never open a gate.
6. **One gate threshold, 25, for every shot + view** until each set has its own references; the owner reviews it per set as they arrive.

## Options considered
- **Nearest single reference instead of the mean:** same accuracy on the study (5 of 6), smaller margins; the mean also follows the ticket and the PRD.
- **Refuse a near-duplicate clip** (422 "this is a pro reference"): stronger against an athlete posting a pro's clip, but it catches only the exact clip, any other pro clip passes anyway, and it would break the owner's demo of the result page with a reference clip. Leaving the reference out gives an honest number (the pro's score against the other pros).
- **A higher near-duplicate threshold (8°) to catch re-reads on other devices:** it would also catch two different deliveries of one player (6°), so it would drop real references. Not done; the limit is written in the README.
- **Keep saving gated-off shots without a score:** gives athletes a history for every shot, but the issue and the PRD say a gated-off shot cannot be chosen or posted, and an unscored session has no use for scouting.

## Consequences
- Until the owner adds 3+ pro clips for another shot + view, fast bowling side-on is the only shot an athlete can analyse.
- The rules of the other 14 shot + views are first values, tested on synthetic clips only; they must be checked frame by frame when references arrive, as the fast bowling rules were.
- Detection is only as good as the sets: an amateur set made the pros look like it. The CI accuracy check runs on every exported set and must stay at 0.8 or above.
- Near-duplicate detection catches a clip read again on the same device, not the same video read on another device.

## Update (2026-12-08): shot groups and the 2 nearest references

With five live sets exported, the mean over a whole set found only 17 of 32 held-out references (most fast bowlers were guessed as leg spin, a small set of few bowlers). The athlete now says the **shot group** first (batting, pace or spin), detection runs only among that group's sets, and a set's distance is the mean of its 2 nearest references. The accuracy test runs within groups: 30 of 32. Feature tuning reached 0.81 at one grid point only and was not used. Details: [docs/learning/detection-groups.md](../learning/detection-groups.md).
