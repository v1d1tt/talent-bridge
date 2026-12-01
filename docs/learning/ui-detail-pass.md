# UI detail pass: the motion-study plate

**What was done:** the owner found the app "too empty". Most pages were one narrow column of text on a big blank page, empty states were one plain sentence, and the home page had one small stick figure. This pass adds detail that comes from the product itself: the athlete's skeleton over the pro's at every phase, where each phase was found in the clip, where the camera stands, and title blocks of real facts. It also changes the page ground, because Sports Insight Bot (project 1) is also a ruled "scorer's book" and the owner does not want the two to look built the same way. No new API, no new package, no picture files.

The owner chose from rendered HTML sketches in two rounds: first the details (book furniture, ground plans and skeleton plates, all three, with "ink-in once" motion), then the ground (the motion-study plate: a measuring grid instead of ruled lines).

## 1. What changed, screen by screen

| Screen | Before | After |
|---|---|---|
| Every page | faint ruled lines every 2rem and a margin rule (a notebook page) | a fine measuring grid (0.5rem squares, every fifth line darker), as behind a motion study |
| Home | one figure at release, the sheet, the note | left: a title block, the pitch plan with the two camera places; right: a title block, the **phase strip** (all three phases, synthetic), the **phase timeline**, the sheet, the note |
| Result | the shot as one line; a blank area under the sheet | a title block (shot, view, arm, frames, rate); the phase strip and timeline beside the closest pro; the canvas plate with phase tabs stays |
| New analysis | one column, the right two thirds blank | a "Where the camera stands" plate: the pitch from above with the side-on and front-on camera places |
| Empty states (history, requests, sent requests, reports, scouting, references, 404) | one sentence | a blank plate: a dashed outline figure, what is missing, and the next step (athletes get "Open your profile", because only a discoverable profile can get requests) |
| Sign in | heading and button | a title block: what Google gives (name and email), where the clip stays, who sees you |

## 2. How the code flows

- **Pure helpers** (`web/src/plate/figure.ts`, tested in `figure.test.ts`):
  - `figurePaths(skeleton, at)` turns the 33 landmarks into one SVG path per body segment (the same `BODY` list the canvas plate uses), marking a segment dashed when a joint was not seen.
  - `faultJoint(metric, skeleton, view)` answers "which joint do I ring in red?" only when it is certain. The server mirrors a left-armer's clip, so the bowling arm is always the right elbow (landmark 14). Side-on, the front leg is the one whose ankle is further along +x, the same rule as `frontLeg` in `internal/scoring/metrics.go`. Front-on the plate has no depth, so no knee is guessed; lean, separation and stride ring nothing. The ✗ and the numbers are always in the caption.
  - `stripFaults(faults)` keeps the first (most important) fault of each phase and writes it with the sheet's own `format` and `range`.
  - `timelineMarks(phases, frameCount, order, faulty)` places each phase from 0 to 1 along the clip.
- **Components** (`web/src/plate/Plates.tsx`): `TitleBlock` (a `<dl>` of labelled cells), `PhaseStrip` (one SVG per phase, fitted with `fitBoth` from `pose/overlay.ts`), `Timeline` (a frame ruler; a label too close to the one before drops to a second row), `EmptyPlate` and `GhostFigure`, `PitchPlan`, and `Draw`.
- **Draw-on motion** (`Draw`): same rules as the sheet's `InkIn`. In `onSettled` it checks reduced motion and `IntersectionObserver`; if both allow, it adds `draw-wait` and, when 30% is on screen, swaps to `draw-go`. Every drawn stroke has `pathLength="1"`, so one CSS rule (`stroke-dasharray: 1; stroke-dashoffset: 1 → 0`) draws any line on, whatever its real length. Without the classes everything is simply there.
- **Home** (`web/src/pages/Home.tsx`): `synth()` builds 33-landmark skeletons from hand-placed joints and mirrors x, so the synthetic run goes toward +x like a real plate and `faultJoint` finds the front knee the same way. The page still says "Synthetic example".
- **The grid** (`web/src/styles.css`, `html`): four `linear-gradient`s, two for the fine 0.5rem lines and two for every fifth line.

## 3. Why these choices

- **Show the mechanism, not decoration.** Every new drawing is something the app measured or needs (the phases, the frames, the camera place). PRODUCT.md principle 1.
- **Real facts only in title blocks.** A title block that says "Plate 2 of 4" without meaning would be filler; each cell is data the page already has.
- **SVG, not canvas, for the strip.** Small, sharp at any size, styled by CSS tokens, and each figure carries its own `role="img"` text alternative. The detailed canvas plate with tabs stays for the larger view.
- **Ring a joint only when certain.** A ring on the wrong knee would be a false claim; the caption carries the fault either way.
- **A grid, not ruled lines.** It keeps the paper, inks and marks but reads as a measurement plate, not a notebook, so the two portfolio projects look different.

## 4. Versions

SolidJS 2.0.3 (`solid-js`, `@solidjs/web`): `onSettled` (checked in the Solid 2 docs through Context7), `For`, `Show`. No new packages.

## 5. Interview questions

1. **How does one CSS rule draw lines of different lengths on at the same speed?**
   Each path, line, rect and circle has `pathLength="1"`, which tells the browser to treat its length as 1. So `stroke-dasharray: 1` and a `stroke-dashoffset` from 1 to 0 draws any shape from start to end in the same time.
2. **Why does the strip ring the bowling elbow but never the front knee in a front-on clip?**
   The server mirrors left-armers, so the bowling arm is always the right one. The front knee depends on which foot is ahead; side-on that is the larger x, but front-on "ahead" is depth, which the 2D plate does not have. The app does not guess, and the caption still shows ✗ and the numbers.
3. **How do you keep the motion accessible?**
   Nothing starts hidden unless the script runs and the user has not asked for reduced motion. The global reduced-motion rule also stops all animations. Each figure and the timeline have text alternatives that say the phase, the frame and the fault.

## 6. Follow-up: lines that never drew

The live check after the merge found the pitch outline, the creases and the timeline axis missing. Chrome ignores `pathLength` on `<line>` and `<rect>`, so `stroke-dasharray: 1` used the real length and the stroke stayed hidden. The local screenshots ran with reduced motion (no draw-on), so they did not show it. Fix: every drawn stroke is a `<path>` or `<circle>`; the dashed sight lines have no draw-on. A Vitest test (`plate/Plates.test.tsx`) fails if a `<line>` or `<rect>` carries `pathLength`. Lesson: check motion with reduced motion off as well as on.

## 7. Follow-up: History page and two weak e2e tests

- **"The scores as a table" looked like an empty heading.** It is a closed `<details>`, but its `summary` is `display: flex`, and a flex summary loses the browser's triangle. Fix: draw the disclosure mark with `::before` (pointing right when closed, down when open) and say the action: "Show the scores as a table".
- **The "Compare" column was cut off at 1440 px.** The trend took 1/2.6 of the width, so the sessions table (no wrapping, long pro names) was wider than its column and scrolled. Fix: the trend column is at most 24rem; the table gets the rest.
- **`references.spec.ts` hard-coded `localhost:8090`.** It now reads the host from `baseURL`, so the suite runs on any `E2E_PORT`.
- **The scouting paging helper waited on the wrong thing.** While a page loads, the button is renamed and busy, so a locator by the name "More athletes" vanishes mid-load. The helper now waits until more rows arrive, or until no button is busy and "More athletes" is gone after the last page. It passed twice on a local database with many athletes, where it failed before.
