# Shot detection: the owner's cover drive and forward defence were swapped

## The problem

The owner filmed his own batting shots one night on a phone, side-on. Detection (batting group: cover drive or forward defence) got two of them wrong:

| Clip | Real shot | Detected | Distances (cover drive, forward defence) |
|---|---|---|---|
| IMG_2304 | cover drive | cover drive | 12.2, 22.0 |
| IMG_2306 | cover drive | **forward defence** | 24.0, 19.5 |
| IMG_2313 | forward defence | **cover drive** | 17.9, 19.4 |

The leave-one-out test on the pro references was 30 of 32, so the test did not show it. The three clips are now in `internal/scoring/testdata/athletes/` (cover-drive-1 is IMG_2304, cover-drive-2 is IMG_2306, forward-defence-1 is IMG_2313).

## The causes

1. **The stride landed late on a one-frame jump.** The stride is the first frame where the change in feet gap reaches 90% of its largest change. On IMG_2306 the gap jumped for one frame near frame 60 (a tracking jump of an ankle), well after the real stride near frame 15. That jump set the largest change, so the stride came at frame 60, the contact at frame 76, and the compared window held the wrong part of the clip. Fix: smooth the change in gap with a 7-frame running median (`StrideSmooth`) before the largest change is taken, and use 80% of it (`StrideShare` 0.8 instead of 0.9). IMG_2306 now has its stride at frame 16 and contact at frame 19.
2. **The batting window ended almost at contact.** It ended `max(3, (contact - stride) / 2)` frames after contact: 3 to 4 frames on most clips. A drive and a defence look the same up to contact; they differ after it (the drive's follow-through lifts the hands, the defence holds the bat still). Fix: detection (not scoring) compares at least `DetectFollow` = 0.3 s after contact for batting.

## What was tried

| Change | Pro references | IMG_2304 | IMG_2306 | IMG_2313 |
|---|---|---|---|---|
| Before | 30/32 | right | wrong | wrong |
| + hand height as a 6th feature | 30/32 | right | wrong | wrong |
| + smoothed stride, StrideShare 0.9 | 30/32 | right | wrong | wrong |
| + StrideShare 0.8 | 30/32 | right | right | wrong |
| + 0.3 s after contact | **31/32** | right | wrong (close) | **right** |
| with 0.5 s, 0.7 s or 1.0 s after contact | 29/32 | right | wrong | right |

The hand-height feature helped nothing, so it is not kept. With the shipped change, IMG_2306 is still guessed as a forward defence, at confidence 0.08 (Unsure on the page). In that clip the owner holds the bat low for about a second after contact, like a defence, so 0.3 s after contact looks like a defence. A longer window lost a pro cover drive. The athlete picks the shot at the confirm step, which the page asks for when the guess is Unsure.

## What is left

- The forward defence set has clips of one player only (Babar Azam). More players would make the set less tight and the distances fairer.
- Three amateur clips are a small check. `TestDetectOwnBattingClips` keeps them from going wrong again: 2304 and 2313 must be right, 2306 must stay under confidence 0.1.
