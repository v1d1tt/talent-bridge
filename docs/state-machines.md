# State machines in Talent-Bridge

- Status: inventory of the state-machine pass (stage 8), 2026-11-30.
- A **state machine** here is any value that moves through named states on events, where some moves are allowed and others are not. "Implicit" means the states and the allowed moves live only in scattered `if`s, `await`s and SQL `WHERE`s.
- Each machine below lists its states, its events, where the rule lives now, and the bugs or gaps found. "Fix" says what this pass changes.

## Summary

| # | Machine | Where | Persisted | Bugs or gaps | Change in this pass |
|---|---|---|---|---|---|
| 1 | Athlete clip flow | `web/src/pages/NewAnalysis.tsx`, `web/src/analyze/flow.ts` | no | 4 bugs (B1-B4) | typed step table + fixes |
| 2 | Coach note run | `internal/coach/service.go`, `db/queries/coach.sql`, `web/src/result/Coach.tsx` | yes (`analyses.coaching`, `coach_attempts`) | 2 bugs (B5, B6) | explicit run state with a lease (migration 00012) + typed decide function; retry in the page |
| 3 | Auth session in the page | `web/src/me.ts`, `web/src/session.tsx`, `web/src/App.tsx` | no (server: `auth_sessions`) | 2 bugs (B7, B8) | `offline` is its own state with a retry; a link to the role choice |
| 4 | Contact request | `internal/scouting/state.go`, trigger `contact_requests_guard` | yes | 1 gap (G1) | page reloads the row on 409 |
| 5 | Report | `internal/moderation/admin.go`, `db/queries/moderation.sql` | yes (`reports.state`) | 1 gap (G2, G3) | typed table + trigger (migration 00012); page reloads on 404 |
| 6 | Key frame | `internal/analysis/analysis.go` (`CheckKeyFrames`, `Sweep`, `Delete`), `db/queries/analyses.sql` | yes (`key_frames.state`, `settled_at`) | none found | none (already guarded in SQL; documented here) |
| 7 | Shot gate | `internal/reference/reference.go` (`RefreshGate`) | yes (`shot_gates`) | none found | none |
| 8 | Profile discoverable + guardian consent + hidden | `internal/profile/profile.go`, `CHECK` on `profiles` | yes | none found | none |
| 9 | User role + ban | `internal/auth` (`ChooseRole`, `Guard`, `Ban`) | yes (`users.role`, `banned_at`) | see B8 (page side) | see machine 3 |
| 10 | Page async steps (forms, deletes, load more) | most pages | no | none found | none (checked: every action has busy, error and retry) |

## 1. Athlete clip flow (`/analyses/new`)

**States:** `idle` → `loading` (pose model) → `reading` (n of m frames) → `detecting` → `confirm` → `saving: numbers` → `saving: pictures` → `saving: checking` → result page. Side exits: `nomatch` (no offered shot fits), `failed` (with a message), `unsent` (the detect or save request did not get through: the read clip is kept, and Try again sends it again; a save carries the same `Idempotency-Key`, so it is stored once, see [testing/bad-network.md](testing/bad-network.md)). Cancel goes back to `idle`.

**Events:** clip picked, model loaded, frame read, detection answer, confirm, cancel, save answer, upload done, check done, any error.

**Where the rule lives now:** one long `async function read()`; each `await` is a hidden transition. `busy()` lists the busy states by name in a second place, and the live plate lists them in a third place.

**Bugs found:**

- **B1. A saved analysis is reported as "not saved".** After `POST /api/analyses` answers 201, any later error (`POST .../key-frames/check` answers 5xx, or the network drops) lands in the same `catch` as a failed save. The page says "The analysis was not saved. Try again." The athlete reads the clip again and saves a **duplicate** session (it counts toward the daily limit and the history).
  Reproduce: in Playwright, `page.route("**/key-frames/check", r => r.abort())`, read and confirm a clip: the page shows the save error, but `/history` has the session.
- **B2. A stalled seek hangs the page for ever.** `seek()` waits for `seeked` with no time limit and no cancel. If the video decoder stalls (seen on phones with large clips), "Reading frame n of m" never moves, and **Cancel does nothing** (the abort is checked only between frames). After the save, `cutJpeg` uses the same `seek`, so "Saving the key frames…" can hang with no button at all.
  Reproduce (unit): a fake video that never fires `seeked`: `extractPose` never settles.
- **B3. No cancel and no time limit while the pose model loads.** The model is about 15 MB. On a slow phone link, "Loading the pose model…" can stay for minutes with no way out except a page reload.
- **B4. A key frame upload has no time limit.** `uploadKeyFrame` is a plain `fetch` PUT to Blob Storage. A stalled connection keeps "Saving the key frames…" on screen; the save itself is done.

**Fix (done):** a typed step table (`web/src/analyze/flow.ts`): every state, the states it may move to, and `busy`/`showsPlate`/`cancellable` read from the table (one place, not three). A move the table does not allow throws in development and tests. After the save, the steps (`pictures`, `checking`, `saved`) carry the analysis id and have no way to `failed`: every later error opens the result page, which already shows pictures that did not upload. `seek` has a 10 s time limit and the abort signal; each upload has a 30 s time limit and the check 20 s; Cancel works in `loading` (the model keeps loading in the background and the next clip reuses it; no time limit, because a slow phone link may need minutes).

## 2. Coach note run

**States (server, per analysis):**

| State | Stored as |
|---|---|
| `none` | `coaching IS NULL`, no run going |
| `running` | a run was claimed and has not stored a result yet (**not stored today**) |
| `agent` (final) | `coaching.source = 'agent'` |
| `fallback, retryable` | `coaching.source = 'fallback'`, reason `model_error`, `timeout`, `model_off` (with a model) or `daily_cap`, runs left |
| `fallback, final` | fallback with reason `not_grounded`, or no runs left (`coach_attempts = 3`) |

**Events:** the result page opens (POST `/coach`), the model run ends (agent or fallback stored).

**Where the rule lives now:** the `WHERE` of `ClaimCoachRun` and `SaveCoaching`, and `retryReasons()`.

**Bugs found:**

- **B5. A reload during "The coach is writing your note…" starts a second paid model run.** `ClaimCoachRun` sees `coaching IS NULL` and runs left, so it claims again while the first run (up to 25 s) is still going. Each reload or second tab is one more model run. After 3 runs the 4th request finds no runs left and no stored note, and answers **429 `coach_limit`**: the page then shows "Standard note: the coach agent could not write this one", although a note arrives seconds later.
  Reproduce (Go): a slow fake model; two `POST /coach` at once → 2 model calls (want 1).
- **B6. A failed coach request is shown as the standard note.** In the page, `failed` (network error, 429, 5xx) shows the "Standard note" label with no drills and no way to try again. The label is false (no template note was made) and the drills are missing.

**Fix (done):** migration 00012 adds `analyses.coach_started_at` (a 60 s lease). A pure function `coach.Decide(state) → run | wait | serve` holds the machine, with table tests. A claim takes the lease; a second request **waits** for the stored note instead of running the model; a run that died (replica stopped) frees the lease after 60 s. In the page, `failed` shows a plain error with **Try again**.

## 3. Auth session in the page

**States:** `loading` → `signed-in` (role `none`, `athlete`, `coach`, `admin`) | `signed-out` | `offline` (the server did not answer).

**Events:** page load, sign-in redirect, role choice, sign-out, ban (server side).

**Where the rule lives now:** `fetchMe()` returns `signed-out` with an `offline` flag that **no page reads**.

**Bugs found:**

- **B7. Cold start or a down database shows "Sign in" to a signed-in user.** When `/api/me` fails (network error, or 503 while Neon wakes up), every page shows its "Sign in to …" text and the header shows "Sign in". The athlete is signed in; there is no retry except a reload. The UI brief lists "offline / server cold start" as a state to design.
  Reproduce: Playwright `page.route("**/api/me", r => r.fulfill({ status: 503 }))` → `/history` says "Sign in to see your history."
- **B8. A user with no role has no way back to the role choice.** The server sends a new user to `/welcome` once. If they leave before choosing, every later visit shows a header with no role links and pages say "Sign in as an athlete…" although they are signed in.

**Fix (done):** `SessionState` gets a real `offline` kind. The layout shows a "Server not reachable" sheet with **Try again** (and tries again by itself a few times, for a cold start) instead of a page that thinks the user is signed out. The header shows "Choose your role" (link to `/welcome`) for a user with no role.

## 4. Contact request

**States:** `pending` → `accepted` | `declined` | `withdrawn` (end states). Already explicit: `scouting.Next` table, `WHERE state = 'pending'` updates, a `BEFORE UPDATE` trigger, `TestTransitionTable`, `TestDatabaseGuardsTheStates`.

- **G1. A stale row keeps its buttons.** If the coach withdraws while the athlete's `/requests` page is open, Accept answers 409 `not_pending`; the page says "That did not work. Reload the page and try again", and the row still shows Accept and Decline. Each try fails the same way.
  **Fix (done):** on 409 the page reloads the list, so the row shows its real state, with the server's reason.

## 5. Report

**States:** `open` → `dismissed` (the admin's dismiss) | `actioned` (a hide or a ban on the subject). End states.

**Where the rule lives now:** `ResolveReport` and `ResolveSubjectReports` update only `state = 'open'`; a `CHECK` ties `resolved_at` to the state. Unlike contact requests, there is no transition table in Go and nothing in the database refuses `actioned → open`.

- **G2. The machine is implicit.** A future query could reopen or change a resolved report, and the audit log would then disagree with the report.
- **G3. A stale queue row keeps its buttons.** When a ban on one report actions the subject's other reports, their rows stay on an open page; Dismiss answers 404 "There is no open report with this id. Reload the page."

**Fix (done):** `moderation.Next(state, action)` table with table tests; a `BEFORE UPDATE` trigger (migration 00012) refuses any change of a resolved report and any move back to `open`, tested against the database. The queue page reloads on 404.

## 6. Key frame

**States:** `pending` (upload URL given out) → `uploaded` | `rejected` (by the check), and once its upload window (10 min + 1 min) has closed, `settled` (`settled_at`) by the sweep: `pending` → `uploaded` or `rejected`; `rejected` stays `rejected` and any late blob is deleted. Delete of the analysis waits (409) while a `pending` key frame is inside its window.

Rules: `SetKeyFrameState` changes only `pending`; `SettleKeyFrame` only `settled_at IS NULL`; `ListUnsettledKeyFrames` only past the window. No bug found. No change.

## 7. Shot gate

**States:** `closed` → `open` when the set has 3+ different browser references and passes the leave-one-pro-out test; back to `closed` when a run fails. Recounted under a row lock (`LockShotGate`), rerun at start-up. No bug found. No change.

## 8. Profile: discoverable, guardian consent, hidden

**States:** discoverable `off` ↔ `on` (needs an age band and a phone: `CHECK`; under 18 needs consent: checked under the profile row lock); consent `none` ↔ `given` (withdraw turns discoverable off); `hidden` only by the admin (`hidden_at`, kept over delete and re-save from the moderation log). No bug found. No change.

## 9. User role and ban

**States:** role `none` → `athlete` | `coach` (once, `ChooseRole` updates only `role IS NULL`; 409 after); `admin` from config. Ban: `active` ↔ `banned` (`banned_at`; all auth sessions deleted; sign-in and `Guard` refuse). Server side: no bug found. Page side: see B8.

## 10. Page async steps

Checked on every page: each async action disables its button while busy (`disabled` + `aria-busy`), shows an error in a `role="alert"` line, and can be tried again; every async read sits under `<Loading>` and `<Errored>` with a retry. Solid 2 applies signal writes on the next microtask, and each user click is its own task, so a real double click sees the disabled button; the server also refuses duplicates (one live request per coach and athlete, one open report per target). No change.

## Checks added in this pass

Every changed machine has a table test of allowed and refused moves, and every bug above (B1-B8, G1-G3) has a regression test:

| Bug | Test |
|---|---|
| B1 | `web/src/pages/NewAnalysis.test.tsx` "a failed key frame check after the save opens the result"; `web/src/analyze/flow.test.ts` |
| B2 | `web/src/pose/extract.test.ts` |
| B3 | `web/src/pages/NewAnalysis.test.tsx` "Cancel works while the pose model loads" |
| B4 | `web/src/analyze/flow.test.ts` "each upload gets a time-limit signal" |
| B5 | `internal/analysis/coach_test.go` `TestCoachOneRunAtATime`, `TestCoachClaimAgreesWithDecide`, `TestCoachLeaseEndsForADeadRun`; `internal/coach/run_test.go` |
| B6 | `web/src/pages/Analysis.test.tsx`; `web/src/App.test.tsx` "when the coach request fails…" |
| B7 | `web/src/App.test.tsx` "offline: the server did not answer" |
| B8 | `web/src/App.test.tsx` "header: a user with no role yet" |
| G1 | `web/src/pages/Requests.test.tsx` |
| G2 | `internal/moderation/state_test.go`, `TestDatabaseGuardsTheReportStates` |
| G3 | `web/src/pages/Reports.test.tsx` "a report that changed meanwhile" |

B1, B3 and B5 were run against the old code first and failed there. The report trigger test fails with the trigger disabled. How it all works: [docs/learning/state-machines.md](learning/state-machines.md).
