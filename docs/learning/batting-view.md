# Batting view: the down-the-pitch rule

## The problem

The app decides the view from how wide the body looks: shoulder and hip width over torso length. Under 0.6 is side-on and over 0.9 is front-on. The limits came from bowling clips (05.md).

A batter stands side-on to the bowler. Filmed square to the pitch (the filming guide's side-on), the body looks narrow. Filmed straight down the pitch (the guide's front-on), the shoulders point at the camera, so the body also looks narrow. The width rule called both "side-on". A batter filmed from in front was then compared with square-on references, and the scores meant nothing. YouTube batting clips that failed the leave-one-pro-out test in December 2026 were mostly of this kind.

## What tells them apart

I labelled 46 pro batting clips by eye (17 square to the pitch, 29 down the pitch) and measured them with all 23 bowling references:

| Sign | Square to the pitch | Down the pitch | Bowling, side-on |
|---|---|---|---|
| Stride across the picture (90th percentile ankle gap, torso lengths) | 0.5 - 2.5 | 0.14 - 1.19 | 1.22 - 2.48 |
| Ears gap (median, torso lengths) | 0.06 - 0.29 | 0.11 - 0.31 | 0.03 - 0.23 |
| Feet line out of the picture plane (world z) | 3 - 66 degrees | 4 - 86 degrees | 1 - 48 degrees |

No one sign is enough. MediaPipe's world depth is too noisy, helmets hide the ears, and back-foot shots have short strides. Two signs together work: **the stride is under 1.2 and the ears are over 0.18 apart** (the face looks at the camera; in profile the ears overlap). That makes 20 of 29 down-the-pitch clips front-on. 2 of 17 square clips (filmed at about 45 degrees) also turn front-on. No bowling reference changes, because a side-on bowling stride is 1.2 or longer.

## Where it lives

`downThePitch` in `internal/scoring/prepare.go` runs only when the width rule says side-on. With fewer than 10 frames that show both ankles and both ears, it does not apply. The view test (`TestViewOfRealClips`) has three down-the-pitch batting clips and one square one, stored as pose numbers only.

## Limits

The rule is a first value from 46 clips. A clip filmed at about 45 degrees can fall either way. The rule does not make it a good clip, and the filming guide still asks for square or straight.
