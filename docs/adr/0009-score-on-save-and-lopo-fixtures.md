# 0009. Score on save, and run leave-one-pro-out on exported fixtures and on the server

- Status: accepted
- Date: 2026-11-29

## Context
Slice 5 adds the first score (ADR 0002): fast bowling, side-on. Two choices were open in the ticket: (1) score when the analysis is saved, or later through `POST /api/analyses/{id}/score`; (2) how CI gets the pro references for the leave-one-pro-out test, since they live in Neon, not in the repo.

While building, two facts about the inputs came up that the plan did not know:

- The cited metric source, PoseForge (arXiv 2608.05971), covers batting only. Its joint definitions carry over; the bowling phases and where each metric is read are ours.
- The three side-on references are screen recordings of broadcast slow-motion replays: frames repeated 2-6 times, played at 1.25-2.5x, one with a panning camera, one with the bowling arm hidden. Phase rules on joint *speed* do not survive that, so the rules use positions inside one frame (feet gap, foot height, wrist height above the shoulder).

## Decision
1. **Score on save.** `POST /api/analyses` takes `shot` and `handedness`, detects the view, and scores at once when the shot + view gate is open. The server then asks the browser for the key frames at the three phases. Any extra field (a score, faults) is refused with 400: the score exists only on the server.
2. **CI uses fixtures exported from the database.** `cmd/export-references` copies the stored pose sequences (TBP1 bytes, no source URLs) into `internal/scoring/testdata/refs/`. The CI step "Leave-one-pro-out" runs the test on them.
3. **The server reruns the test on the live references** at start-up and after each new reference of a scored shot + view, and stores `lopo_passed`, `lopo_run_at` and `enabled` in `shot_gates`. A reference the scoring cannot measure (wrong view, no delivery) is refused when it is added.
4. **Gate threshold 25** for fast bowling side-on (each reference must score at least 25 against the others), set just under the lowest of the three (57, 36, 26) and approved by the owner on 2026-11-29. It should rise as references are added.

## Options considered
- **A separate score endpoint:** allows rescoring later, but the phases would be known only after the browser had cut the key frames, and there would be saved-but-unscored rows to handle.
- **A CI job with a read-only database secret:** always current, but pull request jobs get no secrets (so the gate would go untested on PRs), the repo is public, and the test would depend on live data.
- **Committing the pro clips:** no rights to the footage.

## Consequences
- A stored score is not recomputed when references change.
- CI fixtures can drift from Neon; the start-up run on the live references catches it, and `cmd/export-references` refreshes the fixtures.
- With three references, pro-to-pro ranges are narrow and the threshold is low. The README and the result page state that the test proves only that pros score high.
