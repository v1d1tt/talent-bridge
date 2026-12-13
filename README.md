# Talent-Bridge

An athlete records a cricket clip, and Talent-Bridge scores the technique against pro players for that exact shot and camera view. It shows the faults that matter most, with a coach's advice and drills for each. Athletes can choose to be found by coaches.

Talent-Bridge started as my first hackathon build (Feb 2026), which the team did not finish. This is the v2 rebuild.

**Status:** v2 is finished. All 11 feature slices are built and deployed, followed by a state-machine pass ([docs/state-machines.md](docs/state-machines.md)), a UI pass ([DESIGN.md](DESIGN.md)), an architecture pass ([docs/architecture.md](docs/architecture.md)) and a code and security review ([docs/review.md](docs/review.md)). Each slice has a learning note in [docs/learning/](docs/learning/).

**Live:** https://talent-bridge.livelyplant-beb9c42a.malaysiawest.azurecontainerapps.io · the Settings page ([/settings](https://talent-bridge.livelyplant-beb9c42a.malaysiawest.azurecontainerapps.io/settings)) shows the live system status. The app scales to zero, so the first visit after a quiet period can take a few seconds. While the server does not answer, pages say "Server not reachable" and try again by themselves, instead of asking a signed-in user to sign in.

## Demo video

https://github.com/user-attachments/assets/a71aa307-1303-48b8-928a-fb2179565531

My own cover drive and forward defence, and my friend Shishir's fast ball and off spin (both of us agreed to be shown), filmed on a phone one night, read in the browser and scored against the pro references, then the history, the scouting list and a contact request. Every number on screen is what the app computed.

## Screenshots

All data in these pictures is synthetic test data on a local server.

| Home (laptop) | Result (laptop) |
|---|---|
| ![Home page: an open scorebook with a synthetic scored session](docs/screenshots/ui-pass/after-anon-home-desktop.webp) | ![Result page: score, sheet with one fault, the coach's Fix first note](docs/screenshots/ui-pass/after-athlete-result-desktop.webp) |

| Result (phone) | History (laptop) |
|---|---|
| <img src="docs/screenshots/ui-pass/after-athlete-result-phone.webp" width="300" alt="Result page on a phone: score, then Fix first"> | ![History: score trend beside the sessions](docs/screenshots/ui-pass/after-athlete-history-desktop.webp) |

Before and after the UI pass: `docs/screenshots/ui-pass/` (`before-*` and `after-*`).

## How it works

1. **The clip stays on the device.** The athlete records or picks a 1-10 s clip. MediaPipe Pose Landmarker runs in the browser and turns every frame into 33 body points. Only these pose numbers and 3 small key frame pictures leave the phone; a Playwright test fails if any request carries video ([ADR 0001](docs/adr/0001-pose-extraction-in-the-browser.md)).
2. **The server guesses the shot, the athlete confirms it.** The athlete says what they film (batting, pace or spin); the server compares the clip with each offered reference set of that group and shows its guess with a confidence ([ADR 0010](docs/adr/0010-shot-detection-gate-and-near-duplicates.md)).
3. **Scoring, on the server only** ([ADR 0002](docs/adr/0002-dtw-and-phase-scoring.md)). The pose is normalised (torso lengths, hips at the centre, left-handers mirrored), the camera view is checked, and the phases are found (bowling: back-foot contact, front-foot contact, release; batting: stance, stride, contact). **Dynamic time warping** (written by hand, with a Sakoe-Chiba band) lines the action up in time with each pro reference of the same shot and view. Each joint value is compared with the pros' range, the faults are ranked by size × weight, and the result is a score from 0 to 100 and the closest pro.
4. **A shot is offered only when its references pass a test.** A shot + view needs 3 or more pro references of different clips and a passing **leave-one-pro-out (LOPO)** test: each reference, scored against the others, must reach the gate threshold. CI runs this test on every exported reference set ([ADR 0009](docs/adr/0009-score-on-save-and-lopo-fixtures.md)).
5. **The coach agent explains; it does not compute.** An agent built with Google ADK for Go and Gemini may only call typed tools that return the scoring's numbers and the server's drills. A grounding check refuses any reply with a number, drill or fault order that the tools did not give; after one repair, a template note is used. An **eval harness in CI** replays recorded Gemini answers through the real agent loop and must refuse a planted wrong number ([docs/learning/07.md](docs/learning/07.md)).
6. **Coaches find athletes, not their contact details.** Athletes opt in to a scouting list (guardian consent under 18). A coach sees a card without contact details, and sees them only after the athlete accepts a contact request ([ADR 0005](docs/adr/0005-scouting-list-and-minors.md)).

## Architecture

One Go binary serves the JSON API and the built SolidJS app, in one Docker image on Azure Container Apps, with Postgres on Neon and key frame pictures in Azure Blob Storage. Imports go one way: `cmd` → `server` (the route table with each route's access rule) → feature packages (`analysis`, `reference`, `history`, `coach`, `profile`, `scouting`, `moderation`) → pure domain code (`scoring`, `dtw`, `pose`, no database and no HTTP) and adapters (`store` generated by sqlc, `database`, `blob`). The module map and the tested seams are in [docs/architecture.md](docs/architecture.md).

## Security

- Google sign-in with OpenID Connect (PKCE, `state`, `nonce`, full ID token checks) and server-side sessions: the cookie holds a random id, the database stores only its SHA-256 hash ([ADR 0004](docs/adr/0004-own-sessions-and-google-sign-in.md)).
- A CSRF token on every state-changing request, and one access guard for every route: a route without an access rule is denied.
- Each user reads only their own data; another user's id answers 404. Coaches get a separate `CoachView` type that has no field for contact details.
- Scores are computed on the server only. Saves, detections, contact requests, reports and sign-in have rate limits.
- No storage key exists: the browser uploads key frames with short-lived, create-only signed URLs, and CI deploys to Azure with OIDC, not stored keys. GitHub Actions are pinned to commit SHAs.
- A security audit of all 44 routes ([docs/security/endpoints.md](docs/security/endpoints.md): who may call each route, what it checks, what it limits; a test fails when the table and the code differ) led to these fixes: a per-minute limit on saves that refuses before the clip is scored, a global daily cap on coach model runs (past it the template note is served), `? & % #` refused in email addresses and the address escaped in `mailto:` links, control and text-direction characters removed from the Google name, and a 5-second cache on the public health check. CI now runs `govulncheck` and `npm audit`, and Dependabot covers Go, npm, Docker and Actions.
- The code and security review found and fixed 2 bugs (a privacy leak in the coach's sent list, and a way past the daily analysis limit) and one dependency advisory. Each finding, its test and the checks that found nothing are in [docs/review.md](docs/review.md).

## Features in detail

- `GET /api/health` reports the server, the database connection, its latency and the schema (migration) version. It answers 503 when the database is down and never shows the database error to the client. The database check is reused for 5 seconds, so a flood of calls to this public route runs one query per instance in that time.
- The pages are drawn as motion-study plates on a fine measuring grid: each page has a title block of real facts (shot, view, arm, frames). The home page is two facing plates: what the app does, the next step for your role and a plan of the pitch with the two camera places on the left, and a scored session with **synthetic** numbers on the right (phase strip, phase timeline, sheet), drawn by the same code as a real result. A result shows the **phase strip** (every phase, the athlete over the closest pro, the fault's joint ringed in red) and the **phase timeline** (where each phase was found in the clip). New analysis shows where the camera stands; empty pages show a dashed outline figure and the next step. The Settings page shows the system status as a ruled sheet and has a "Check again" button.
- On start, the server applies the database migrations (goose). A Postgres advisory lock makes two instances that start together take turns.
- **Sign in with Google** (OpenID Connect, authorization code flow with PKCE, `state` and `nonce`). The server verifies the ID token: signature against Google's keys (JWKS), issuer, audience and expiry.
- **Server-side auth sessions** in Postgres. The cookie (`__Host-tb_session`: HttpOnly, Secure, SameSite=Lax) holds a random 256-bit id; the database stores only its SHA-256 hash. A new id at every sign-in, idle expiry (7 days) and absolute expiry (30 days). Sign-out deletes the row.
- **CSRF token** per auth session: every POST/PUT/PATCH/DELETE without the right `X-CSRF-Token` header gets 403.
- **Roles:** at first sign-in a user chooses athlete or coach (once). Admin comes from the `ADMIN_EMAILS` setting, never from the repo. One guard checks every route; a route without an access rule is denied. A banned user cannot sign in, and all their sessions are deleted.
- The header shows the sections for your role as tabs (the current one underlined), who is signed in, their role and Sign out; an athlete also gets a "New analysis" button. On a phone the tabs fold under Menu. Every page has a skip link and its own tab title. Sign-in requests are rate-limited per client IP.
- **Pose in the browser** (`/analyses/new`, athletes): record or choose a 1-10 s clip. MediaPipe Pose Landmarker (WebAssembly, GPU or CPU) reads every 1/30 s of it on the device and draws the stick figure live over the video. When a batter or someone else is also in the frame, it follows the person whose body moves the most. **The clip never leaves the device**; a Playwright test records every request of the flow and fails if any carries video bytes.
- **Shot detection with confirm** (`POST /api/analyses/detect`, [ADR 0010](docs/adr/0010-shot-detection-gate-and-near-duplicates.md)): the athlete says what they film (the **shot group**: batting, pace bowling or spin bowling; no default, the clip picker shows after the choice) and the hand (bowling arm, or batting side), then picks the clip; after the pose is read, the server guesses the shot: among the **offered** sets of the clip's view and group, the nearest set by the **mean DTW distance to its 2 nearest references**, each set read with its own shot's phase rules. The group is asked because the pose alone does not tell pace from spin well enough ([docs/learning/detection-groups.md](docs/learning/detection-groups.md)). The guess is written into the innings header with a **confidence** (the gap to the second-best set: "Clear" from 0.3, "Close call" from 0.1, else "Unsure", with the number). The athlete confirms it or picks another offered shot; only then is the clip saved and scored. A clip that matches no offered shot gets the reason and the list of shots offered now. Nothing is stored by detection.
- **Saved analysis:** the confirmed shot and the hand are saved with the pose sequence. The server checks the pose sequence (15-600 frames, 15-60 fps, 1-10 s, exactly 33 landmarks of 6 values, every value in range) and answers 422 with a reason otherwise. It stores the sequence compressed (fixed-point, delta-coded varints, DEFLATE) in Postgres.
- **Scoring**, on the server only, when the clip is saved ([ADR 0002](docs/adr/0002-dtw-and-phase-scoring.md), [ADR 0009](docs/adr/0009-score-on-save-and-lopo-fixtures.md)): normalise (torso lengths, hips at the centre, run direction, left-handers mirrored, hidden joints marked), **detect the view** from shoulder and hip width (an unclear angle is refused with how to film again), find the **phases** (bowling: back-foot contact, front-foot contact, release; batting: stance, stride, contact), line the action up with each pro reference by **dynamic time warping** (written by hand, with a Sakoe-Chiba band), measure the shot's sheet (10-12 joint values; definitions after PoseForge, arXiv 2608.05971) against the pros' range, rank the **faults** by size × weight, and give a **score from 0 to 100** and the **closest pro**. A request that tries to send its own score is refused.
- **Rules for every shot and view:** all 15 shots have phase rules and a sheet, side-on and front-on: bowling side-on (checked frame by frame on the fast bowling references; spinners' stride starts at 1.2 torso lengths), bowling front-on (the stride measured in depth from MediaPipe's world z), and batting (stance, stride and contact from the feet gap and the hands; contact at the bottom of the swing, or at the hands' furthest point for the pull and hook). Five shot + views have pro references (all side-on: fast bowling, off spin, leg spin, forward defence, cover drive); the other rules are table-tested on synthetic clips and are first values until references arrive.
- **Near-duplicates:** a clip within 2° per aligned frame of a reference (the clip *is* that reference) is not compared with it: it scores against the other pros, and the result page says which reference was left out. Before, a reference clip scored 100 against itself. The same rule makes copies of one video unable to open a gate.
- **Result page** (`/analyses/<id>`): the score, the closest pro, a skeleton plate (you in ink over the pro in grey, at each phase), the phase × metric sheet with the scorer's marks, the coach's "Fix first" note with drills under each fault, and the known limits next to the score. On a phone the order is score, Fix first, sheet, plate. The first time you see a score, the sheet inks in cell by cell (faults last) once it is on screen; the total shows at once, and reduced motion shows the sheet complete.
- **Coach agent** (`internal/coach`, [docs/learning/07.md](docs/learning/07.md)): the first time a scored result opens, the server runs an agent built with **Google ADK for Go v2** and Gemini 3.5 Flash-Lite (`COACH_MODEL`, picked by the eval: no ungrounded reply in 14 runs on 7 fixed sessions, 2.6 s median). It may only call five **typed tools** (`functiontool.New`): `get_faults`, `get_history` (the athlete's own earlier sessions of the shot), `compare_to_pro`, `get_drills` and `submit_coaching`. **The server computes every number and picks the drills; the agent explains.** Under each fault the page shows up to 2 drills, picked by server code from a fixed catalogue of 40 owner-approved drills in three groups (fast bowling, spin, batting), with how to do each and how much one practice is. There is no schedule: the athlete decides when to practise. Every reply goes through the **grounding check**: each number must equal a value a tool returned (with its unit), drills only from those the server gave for that fault, faults in the scoring's rank order. The agent gets one repair; then, or on a model error or a 25 s timeout, the **template fallback** writes the note, shown in print ink and labelled "Standard note". The athlete's name reaches the model only cleaned (first word, letters only) inside a data block, and the grounding check catches anything an injection could make it write. The result is stored on the analysis; a fallback after a model error is retried on a later visit, at most 3 model runs per analysis, and at most `COACH_MAX_RUNS_PER_DAY` (default 300) per UTC day over all athletes, counted in the `coach_day_runs` table; past that the template note is served and a later visit tries the model again. **One run at a time:** a run holds a 60 s lease (`coach_started_at`), so a reload or a second tab waits for the same note instead of paying for another run. If the note does not load, the page says so and offers Try again.
- **Eval harness in CI:** the agent runs on 7 fixed sessions (3 from real fast bowling scoring output; synthetic edits, one with a prompt injection in the name; a synthetic cover drive and a synthetic off spin session). CI replays recorded Gemini answers (cassettes, with a hash of each request so a changed prompt or tool fails as stale) through the real ADK loop, tools and grounding check, so it needs no API key. A planted wrong number must be refused. `cmd/coach-eval` records the cassettes and compared the five current Flash models (table in [docs/learning/07.md](docs/learning/07.md)).
- **View detection:** side-on means the camera is square to the pitch, front-on means straight down the pitch. The width rule (body under 0.6 torso lengths wide: side-on; over 0.9: front-on) is followed by the **down-the-pitch rule**: a narrow body whose stride barely shows across the picture (under 1.2 torso lengths) and whose face looks at the camera (ears over 0.18 apart) is front-on. Without it, a batter filmed from in front was called side-on and compared with square-on references. No bowling reference meets the rule ([docs/learning/batting-view.md](docs/learning/batting-view.md)).
- **Shot gate for every shot and view:** a shot + view is **offered** (detected, saved and scored) only with 3 or more references of different clips and a passing **leave-one-pro-out** test: each reference, scored against the others of its set, must reach the gate threshold (25; the three fast bowling side-on pros scored 57, 36 and 26). Detect, save and score all refuse a shot + view that is not offered (422 `shot_not_offered`). Every new reference must pass its shot's phase rules. The test runs in CI on references exported from the database and on the server at start-up and after each new reference; the admin register shows each gate's state.
- **Detection accuracy** is checked in CI by a leave-one-out over every exported reference (is each held-out reference found as its own shot, among the sets of its view and shot group?). With the five live sets (32 references) it finds 31 of 32 (0.97; the bar is 0.8). For batting, detection also compares 0.3 s after contact, where a drive's follow-through and a held defence differ, and the stride ignores a one-frame jump of the feet gap; this fixed the owner's own cover drive and forward defence being swapped ([docs/learning/detection-mixup.md](docs/learning/detection-mixup.md)). Before shot groups and the 2-nearest rule it found 17 of 32: most fast bowlers were guessed as leg spin ([docs/learning/detection-groups.md](docs/learning/detection-groups.md)). A study mixing the pros with three indoor clips of one amateur, tagged as a second bowling set, found 5 of 6 (one pro was guessed as the other set); the numbers are in [docs/learning/06.md](docs/learning/06.md).
- **Key frames:** the browser cuts 3 JPEG stills (at the three phases the scoring found) and uploads them **straight to Azure Blob Storage** with short-lived signed URLs (user delegation SAS, create-only, 10 minutes). The server checks each upload (a JPEG of 100 B-512 KiB) and a sweep deletes anything else once the upload window closes. The result page (`/analyses/<id>`, owner only) shows the stick figure plate, the clip's numbers and the key frames through 15-minute read URLs.
- **Reference register** (`/admin/references`, admin only): the admin tags a pro clip (player, shot, side-on or front-on, handedness, source) and the browser reads it with the same pose code as an athlete's clip. Only the pose sequence is saved; no picture of a pro clip is stored or shown, and the page draws only the stick figure, zoomed so the whole movement fills the plate. The **shot gate** table shows the references per shot + view with a "needs 3+" mark; each reference has its own stick-figure page and a **Delete** button (after a confirm): the delete closes the gate in the same transaction, and the leave-one-pro-out test runs again on the references left. Analyses that named a deleted reference as the closest pro keep their score. The shot list (3 bowling types, 12 batting shots) is seeded by migration 4.
- **Old CSVs imported:** the 12 pro pose CSVs of the hackathon build were imported once (`cmd/import-legacy`). They turned out to be hip-centred image coordinates with 13 points, not 33, so they are kept as **old CSV references**: drawn, but not counted toward a shot gate ([ADR 0008](docs/adr/0008-import-old-csvs-as-legacy-references.md)).
- **Athlete profile** (`/profile`, athletes, two tabs: Edit and Preview): display name, age band (13-15, 16-17, 18-22, 23+), region (Indian states and union territories, or outside India), handedness, bio and up to 6 of the athlete's own key frames. **Contact details** (email, phone, note) are private: a coach sees them only after the athlete accepts a contact request. **Discoverable** is off by default; turning it on needs an age band and a phone, and **under 18 it needs guardian consent** (a tick, the guardian's email and the time). Turning it off always works, and withdrawing consent turns it off. The Preview tab shows the card exactly as the server builds it for coaches, from a separate `CoachView` type that has no field for contact details or the guardian's email. The athlete can **delete the profile** (card, contact details, key frame picks and consent; the analyses stay), and the key frame picker asks for stills of the athlete only, not TV footage. An athlete can also **delete an analysis** from its page (each still in the picker links to its analysis): the key frame pictures are deleted from Blob Storage first, then the rows.
- **History** (`/history`, athletes, own sessions only): per shot, one ruled row per session (date, view, score, closest pro, the fault to fix first), newest first, 20 at a time with a cursor; a **score trend** per shot and view drawn as one ink line on a fixed 0-100 axis (hand-built SVG, keyboard-reachable points, and the same numbers as a table); and **compare** (`/history/compare`): tick two scored sessions of the same shot and view to see both sheets cell by cell, with each change marked closer to or further from the pros. A new athlete sees an empty "first innings" page. Every history query filters on the signed-in athlete; another athlete's session id answers 404 ([docs/learning/08.md](docs/learning/08.md)).
- **Scouting list** (`/scouting`, coaches only; athletes, admins and signed-out visitors are refused): one ruled row per discoverable athlete (not hidden, not banned) with display name, handedness, age band, region, the **best score per shot** from scored sessions and up to 3 chosen key frames. **Filters** as the header row: shot, best score from-to, region, age band. Best score first (with a shot filter: the best of that shot), 20 a page with a keyset cursor. Each row is built only from the slice 9 `CoachView` card, so no contact detail or guardian email can reach the list ([docs/learning/10.md](docs/learning/10.md)).
- **Contact requests** (`/requests`): a coach writes a short message inline under an athlete's row, with an email (and optional phone) to share. The athlete sees the coach's name and message in the inbox (the header shows how many wait) and **accepts or declines**; the coach can **withdraw** a pending one. States: `pending` → `accepted` / `declined` / `withdrawn`, nothing else (a table test, the update's `WHERE state = 'pending'` and a database trigger). **Only on accept** does the coach see the email, phone and note from the athlete's profile, and the athlete see the coach's email and phone; the queries join those columns only for an accepted request. A decline is final for that coach and athlete; after a withdraw the coach may ask again. In the coach's sent list, an athlete's card (name, bio, key frames) shows only while the athlete is in the scouting list, or after they accepted this request; an athlete who turns discoverable off, or whom the admin hides or bans, shows as "Profile no longer shown". **Limits per coach:** 10 new requests in 24 hours and 30 pending at once, counted under a per-coach lock, and 30 list pages a minute so one account cannot scrape every card at speed.
- **Reports** (any signed-in user): a quiet **Report** link opens a short form inline under the row, with a reason from a fixed list (pretends to be someone else, harassment or unwanted contact, sexual or inappropriate content, risk to a minor's safety, spam or advertising, something else) and optional text. A coach reports an athlete's profile from the scouting list or the sent list; an athlete reports the coach or the message of a request in the inbox. A target the user cannot see answers 404. **One open report** per user per target, and **10 reports in 24 hours** per user, counted under a per-user lock. Report text is untrusted: plain text only, and shown as text only.
- **Explicit state machines** ([docs/state-machines.md](docs/state-machines.md)): the athlete's clip flow is a typed step table (`web/src/analyze/flow.ts`): once the server saved the analysis, a later error (a picture that did not upload, a failed check) opens the result instead of saying "not saved"; every seek and upload has a time limit, and Cancel works while the pose model loads. The coach note (`internal/coach/run.go`) and reports (`internal/moderation/state.go`) have transition tables with table tests; a database trigger refuses any change to a resolved report. A request or report that changed elsewhere reloads its row instead of keeping buttons that can only fail.
- **Admin queue** (`/admin/reports`, admin only; the header shows how many are open): open reports oldest first as ruled rows, each with its context (the profile card, or the request's message and state), 50 a page. Actions: **dismiss**; **hide profile** (the profile leaves the scouting list at once, the athlete's profile page says so, and turning discoverable off and on, or deleting and saving the profile again, does not undo it); **ban user** (after a confirm step: the user's auth sessions are deleted so they are signed out at once, sign-in is refused, and a banned coach's pending requests are withdrawn; the admin can never be banned). Below: hidden profiles and banned users with **unhide** and **unban**, and the **log** of every admin action (who, what, when), written in the same transaction as the action into an append-only table ([docs/learning/11.md](docs/learning/11.md)).
- **Pose model benchmark** (`/lab/pose-benchmark`, linked from Settings for the admin): lite vs full on one clip, on the device. The app uses the full model; the numbers and the reason are in [docs/learning/03.md](docs/learning/03.md).

| Route | Who may call it |
|---|---|
| `GET /api/health` | anyone |
| `GET /auth/google/start`, `GET /auth/google/callback` | anyone (rate-limited) |
| `GET /api/me` | anyone: the user, role and CSRF token, or `{"user": null}` |
| `POST /api/me/role` | signed in, CSRF token, only while no role is set |
| `POST /auth/signout` | signed in, CSRF token |
| `POST /api/analyses/detect` | athlete, CSRF token; 10 per minute; needs the shot group (`batting`, `pace` or `spin`); guesses the shot among the offered sets of that group; stores nothing |
| `POST /api/analyses` | athlete, CSRF token; 6 saves per minute (`save_limit`) and 30 saves per 24 hours (a deleted analysis still counts; read before the clip is decoded, counted again under a per-athlete lock); only an offered shot + view; scores on save |
| `GET /api/shots` | any role: the shot list with the offered (scored) views |
| `GET /api/analyses/{id}` | the athlete who owns it (anyone else: 404) |
| `POST /api/analyses/{id}/key-frames/check` | the owner, CSRF token |
| `DELETE /api/analyses/{id}` | the owner, CSRF token: deletes the analysis and its key frame pictures |
| `POST /api/analyses/{id}/coach` | the owner, CSRF token; scored analyses only; returns the stored coaching, or runs the coach once |
| `GET /api/profile`, `GET /api/profile/preview` | athlete, own profile only (no route takes a user id) |
| `PUT`/`DELETE /api/profile`, `PUT /api/profile/discoverable`, `POST`/`DELETE /api/profile/guardian-consent` | athlete, own profile only, CSRF token |
| `GET /api/scouting` | coach: one filtered page of discoverable athletes (`CoachView` + best scores); 30 pages per minute |
| `POST /api/contact-requests` | coach, CSRF token; 10 per 24 hours, 30 pending; only to a discoverable athlete |
| `GET /api/contact-requests/sent`, `POST /api/contact-requests/{id}/withdraw` | coach, own requests only (withdraw: CSRF token); an athlete's card shows only while they are in the list, or after they accepted (not if hidden or banned) |
| `GET /api/contact-requests/inbox`, `POST /api/contact-requests/{id}/accept`, `.../decline` | athlete, own requests only (accept, decline: CSRF token); another user's id answers 404 |
| `POST /api/reports` | signed in, CSRF token; 10 per 24 hours; one open report per target; only a target the user can see |
| `GET /api/admin/reports`, `GET /api/admin/moderation` | admin: the open reports with context (keyset pages); hidden profiles, banned users and the log |
| `POST /api/admin/reports/{id}/dismiss`, `.../hide`, `.../ban` | admin, CSRF token; each writes one log row in the same transaction |
| `POST /api/admin/users/{id}/unhide`, `.../unban` | admin, CSRF token; logged |
| `POST /api/admin/references`, `DELETE /api/admin/references/{id}` | admin, CSRF token |
| `GET /api/admin/references`, `GET /api/admin/references/{id}`, `GET /api/admin/shot-gates` | admin |

## Known limits

- **Few references.** Five shot + views are offered, all side-on: fast bowling (12 pro clips), off spin (5), leg spin (7), forward defence (4, all Babar Azam) and cover drive (4: Kohli, Tendulkar ×2, Babar Azam). Pull has 2 and stays closed. Pro batting footage filmed square to the pitch is rare on YouTube; most is filmed down the pitch, which the app reads as front-on. Every other shot + view stays closed until the admin adds 3 or more pro clips that pass the LOPO test. With few references, the pros' ranges are narrow, and several sets lean on one or two players.
- **The score test proves only that pros score high against each other.** It does not prove that a higher score means a better player: there are no rated amateur clips to check that.
- **Front-on metrics are less exact.** The pose is 2D video plus MediaPipe's estimated depth. Seen from the front, angles along the line of the run (stride, knee bend) depend on that estimated depth. The rules for the 25 shot + views with no references are tested only on synthetic clips and the old CSV batters.
- **Guardian consent is self-declared.** The athlete ticks the box and types the guardian's email; Talent-Bridge records it with the time but does not check the email in v2 ([ADR 0005](docs/adr/0005-scouting-list-and-minors.md)).
- **The age band is self-declared** too, so it can be false; the consent rule depends on it.
- **Coach accounts are self-declared.** Any signed-in coach sees discoverable athletes' cards and key frames, minors included. Admin-verified coaches are the first safeguard to add if abuse appears. Reports, hide and ban act only after the harm.
- **Reports are checked by one person.** There is no email to the admin; the owner sees the queue when they open it. A banned user can make a new Google account.
- **The log is append-only against the app** (a trigger refuses UPDATE and DELETE), not against the database owner, who can still truncate it or drop the trigger.
- **An accepted request cannot be taken back** in v2: the details were already shown. Contact requests have no reply thread; the two sides continue by email or phone.
- **The scouting list computes each athlete's best score per request** (an index-only lookup per discoverable athlete, about 20 ms for 6 000 of them locally). Far more athletes would need a stored best-score table ([docs/learning/10.md](docs/learning/10.md)).
- **Detection can still mix up close batting shots on amateur clips.** One of the owner's cover drives holds the bat low after contact like a defence and is still guessed as a forward defence, marked Unsure; the athlete picks the right shot at the confirm step. The forward defence set has clips of one player only, and the 31-of-32 accuracy figure is measured on pro references.
- **Only exact re-reads are caught as near-duplicates.** The same video read by another browser engine came out 7.4° from the first read, and two different deliveries of one amateur were 6.1° apart, so a distance cannot tell them apart; the 2° rule catches a clip read again on the same device ([ADR 0010](docs/adr/0010-shot-detection-gate-and-near-duplicates.md)).
- **The grounding check matches numbers by value and unit, not by meaning:** a wrong number that equals another tool value of the same unit passes. A drill named only in free text (with no code) is not checked; the page always lists the server's drills, never the model's text.
- **The eval is small:** 7 fixed sessions, 2 runs each per model. It catches made-up numbers, drills and order; it does not grade how good the advice is.

## Stack

| Part | Choice | Why |
|---|---|---|
| Frontend | SolidJS 2.0.4, `@solidjs/router` 2.0.1, Vite 8.4, TypeScript 7.0 | Signals and JSX with no virtual DOM; Go serves the API, so no SSR is needed |
| Pose | MediaPipe Pose Landmarker for Web (`@mediapipe/tasks-vision` 1.2.3), served from the app's own origin under Apache 2.0 | Runs on the device, so no video is uploaded ([ADR 0001](docs/adr/0001-pose-extraction-in-the-browser.md)) |
| Styling | Plain CSS with custom properties and nesting, system UI font, hand-written SVG | The "motion-study plate" direction: a measuring grid, title blocks, skeleton figures and the scorebook's marks in two inks ([docs/design/ui-direction.md](docs/design/ui-direction.md)) |
| Backend | Go 1.27, standard library `net/http` routing | Typed, fast, one small static binary |
| Auth | Own sessions in Postgres + Google OpenID Connect: `golang.org/x/oauth2` 0.38 (PKCE), `github.com/coreos/go-oidc/v3` 3.21 (ID token checks) | Every part can be explained and tested; no hosted auth service ([ADR 0004](docs/adr/0004-own-sessions-and-google-sign-in.md)) |
| Database | Postgres on Neon (prod), Postgres 18 in Docker (local and CI) | Plain Postgres; Neon scales to zero |
| Key frames | Azure Blob Storage, user delegation SAS (`azblob` 1.8, `azidentity` 1.15); Azurite 3.38 locally and in CI | The browser uploads straight to storage; no storage key exists on Azure |
| Data access | sqlc 1.31 (type-safe Go from plain SQL), pgx 5.13, goose 3.30 (migrations) | You write SQL; the compiler checks the Go |
| Host | Docker image on Azure Container Apps (Azure for Students), min replicas 0; image on ghcr.io | One image holds the binary and the built page; scales to zero. Moved from GCP Cloud Run because GCP billing setup failed ([ADR 0006](docs/adr/0006-azure-container-apps-host.md)) |
| Coach agent | Google ADK for Go v2 (`google.golang.org/adk/v2` 2.9.0) with a Gemini Flash model through `google.golang.org/genai` 1.80 | Typed function tools inside the Go API; picked by a fresh-tech scan; the model ID is config, picked by an eval |
| Tests | `go test`, Vitest 5.1, Playwright 1.65 | One tool per layer |
| CI/CD | GitHub Actions; deploy to Azure with OIDC (no stored keys) | Every push is tested; only `main` gets traffic |

The full plan is in [docs/PRD.md](docs/PRD.md); the words are defined in [GLOSSARY.md](GLOSSARY.md); decisions are in [docs/adr/](docs/adr/).

## Run it from a fresh clone

You need Go 1.27, Node 24+, Docker, and (for `make generate` only) sqlc.

```bash
git clone https://github.com/v1d1tt/talent-bridge.git
cd talent-bridge
(cd web && npm ci && npx playwright install chromium)
make check        # lint, Go tests, Vitest and Playwright (starts Postgres and Azurite containers)
```

Run the app locally, with sign-in through a fake Google (no Google account needed):

```bash
make fake-google                          # terminal 1: fake Google sign-in on http://localhost:9999
make run-local                            # terminal 2: Postgres and Azurite in Docker + the app on http://localhost:8080
```

Open http://localhost:8080, click **Sign in**, then **Sign in with Google**. The fake shows a form: type any id, email and name. `admin@example.com` gets the admin role. The server trusts the fake only because both run on localhost; a deployed app refuses any issuer but Google ([ADR 0007](docs/adr/0007-fake-google-for-local-sign-in.md)).

A fresh local database has no pro references, so no shot is offered and the new-analysis page says so. `make test` loads the three fast bowling side-on references into it (the scoring tests add them as the admin), which opens that gate; `make e2e` opens leg spin side-on with three pose fixtures of the owner's friend. To refresh the CI fixtures from the live database (owner only, with `DATABASE_URL` in `.env`), run this once per offered shot + view (today: `fast_bowling`, `off_spin`, `leg_spin`, `forward_defence`, `cover_drive`, all `side_on`); CI then checks leave-one-pro-out and detection accuracy on every exported set:

```bash
env $(grep '^DATABASE_URL=' .env | xargs) go run ./cmd/export-references -shot fast_bowling -view side_on
```

To sign in with real Google locally, put these lines in `.env` (git-ignored) and run `make run`:

```
DATABASE_URL=postgres://postgres:postgres@localhost:54329/talent_bridge?sslmode=disable
GOOGLE_CLIENT_ID=...apps.googleusercontent.com
GOOGLE_CLIENT_SECRET=...
ADMIN_EMAILS=you@gmail.com
```

The Google OAuth client must list `http://localhost:8080/auth/google/callback` as a redirect URI. Without `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`, the app runs with sign-in off. To use Neon instead of Docker, put its direct (not pooled) connection string in `DATABASE_URL`.

For frontend work with hot reload, run the server with `PUBLIC_URL=http://localhost:5173` and `make dev` in another terminal, then open http://localhost:5173 (Vite sends `/api` and `/auth` to the Go server).

Build and run the production image:

```bash
make docker
docker run -p 8080:8080 -e DATABASE_URL='postgres://postgres:postgres@host.docker.internal:54329/talent_bridge?sslmode=disable' talent-bridge:local
```

### Settings (environment variables)

| Variable | Needed | Meaning |
|---|---|---|
| `DATABASE_URL` | yes | Postgres connection string |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | for sign-in | the Google OAuth web client |
| `PUBLIC_URL` | for sign-in | the app's origin; the Google redirect URI is `PUBLIC_URL/auth/google/callback` (default `http://localhost:8080`) |
| `ADMIN_EMAILS` | no | comma-separated emails that get the admin role (Google must say the email is verified) |
| `SIGN_IN_PER_MINUTE` | no | requests per client IP per minute to the sign-in routes (default 20); the Playwright server raises it, since it signs in many test users from one address |
| `GOOGLE_ISSUER` | local only | the fake Google's URL; refused unless it and `PUBLIC_URL` are on localhost |
| `BLOB_ACCOUNT_URL` | for key frames | `https://<account>.blob.core.windows.net` (or Azurite's `http://127.0.0.1:10000/devstoreaccount1`); without it, analyses are saved without key frames |
| `BLOB_CONTAINER` | no | default `key-frames` |
| `BLOB_IDENTITY_CLIENT_ID` | on Azure | client id of the app's user-assigned managed identity, which signs the SAS URLs |
| `GEMINI_API_KEY` | for the coach agent | a Gemini API key from Google AI Studio (secret); without it every analysis gets the template note |
| `COACH_MODEL` | for the coach agent | the Gemini model ID the eval picked (a GitHub Actions variable in production) |
| `COACH_MAX_RUNS_PER_DAY` | no | the most coach model runs per UTC day, over all athletes (default 300); past it every note is the template note until the next day |
| `BLOB_ACCOUNT_KEY` | local only | Azurite's public development key; refused unless the storage URL and `PUBLIC_URL` are on localhost |

In production these come from GitHub: `DATABASE_URL`, `GOOGLE_CLIENT_SECRET`, `ADMIN_EMAILS` and `GEMINI_API_KEY` are Actions secrets, `GOOGLE_CLIENT_ID`, `AZURE_STORAGE_ACCOUNT` and `COACH_MODEL` are Actions variables, and the deploy sets `PUBLIC_URL` from the app's own URL and `BLOB_*` from the storage account and the `talent-bridge-app` identity.

The storage account was set up once with the Azure CLI: Standard LRS in the app's region, public blob access off, **shared key access off**, a private `key-frames` container, a CORS rule that lets only the live and preview origins `PUT`, and a user-assigned identity `talent-bridge-app` with `Storage Blob Delegator` on the account and `Storage Blob Data Contributor` on the container only.

`make help` lists every command.

## Tests

`make check` runs everything CI runs (it starts Postgres and Azurite in Docker):

| Layer | Tool | What it covers |
|---|---|---|
| Lint | golangci-lint, gofmt, `sqlc diff`, `tsc` | style, generated code in sync with the SQL, types |
| Go | `go test` against Postgres 18 and Azurite | every route × role (and the endpoint table in docs/security), CSRF, bans, limits, the pose format, scoring with phase rules, DTW, state tables |
| Scoring fixtures | `go test` on exported references | leave-one-pro-out per offered shot + view, and detection accuracy |
| Coach eval | `go test` with recorded Gemini answers | grounding check on 7 fixed sessions, a planted wrong number, a prompt injection in the name |
| Web unit | Vitest | the API client, the clip flow's step table, pose tracking, page logic |
| End to end | Playwright | the real Go server and the fake Google: sign-in, a real clip read by the real pose model, history, profile, scouting, reports |

## Project layout

```
cmd/server/          main: config from env, JSON logs, clean shutdown
cmd/fake-google/     fake Google sign-in for local development and Playwright
cmd/dev-blob/        prepares Azurite (container + CORS) for local runs and Playwright
internal/server/     the route table (every route with its access rule), static files, security headers
internal/auth/       Google sign-in (OIDC + PKCE), auth sessions, CSRF, the access guard
internal/auth/fakegoogle/  the fake OpenID Connect provider (tests and local only)
internal/health/     GET /api/health
internal/pose/       the pose sequence: shape and range checks, the compact stored format
internal/analysis/   shot detection, POST/GET analyses (offered shots only, scored on save), the key frame check and sweep
internal/scoring/    normalise, view, the shot list's phase rules and sheets, metrics, faults, score, near-duplicates, shot detection, leave-one-pro-out (pure Go, no database)
internal/dtw/        dynamic time warping with a Sakoe-Chiba band, and its benchmark
internal/reference/  the admin's references, shot gates and the gate test on live references; the shot list
cmd/export-references/  copies a reference set from the database into test fixtures for CI
internal/history/    the athlete's own history: sessions per shot (cursor paging), the score trend, compare two sessions
internal/coach/      the coach agent: ADK loop, typed tools, drills per fault, grounding check, template fallback, eval harness; the note's run states (run.go)
cmd/coach-eval/      records the coach eval with a live Gemini model and picks the model
internal/profile/    the athlete's own profile, discoverable, guardian consent, and CoachView (the coach-facing card)
internal/scouting/   the coach's scouting list (filters, keyset paging) and contact requests (state machine, per-coach limits)
internal/moderation/ reports (who may report what, limits, the state table), the admin queue, hide, ban, unhide, unban and the audit log
internal/legacy/     converts the 2026 hackathon pose CSVs (ADR 0008)
cmd/import-legacy/   the one-time import of those CSVs (already run)
internal/blob/       Azure Blob Storage: signed upload and read URLs, inspect, delete
internal/httpjson/   the JSON wire format every handler uses: write, error body, UUID parse, size-capped decode (ADR 0011)
internal/database/   pgx pool, goose migrations with an advisory lock
internal/store/      Go code generated by sqlc (do not edit)
db/migrations/       goose SQL migrations (embedded in the binary)
db/queries/          SQL queries, input for sqlc
web/                 SolidJS app (src/; src/api.ts the one JSON client; src/pose/ reads clips; src/analyze/ the clip flow's step table), Vitest tests, Playwright tests (e2e/)
web/scripts/         copies the MediaPipe files and models into the build (with their Apache 2.0 notice)
Dockerfile           three stages: Node build, Go build, distroless runtime
.github/workflows/   CI and deploy (actions pinned to commit SHAs)
.github/dependabot.yml  weekly update PRs for Go modules, npm packages, Docker images and the pinned actions
.github/workflows/dependabot-auto-merge.yml  auto-merges Dependabot patch and minor PRs, then deploys
docs/learning/       one learning note per slice, and per pass
docs/demo/           the demo video and its poster
docs/architecture.md  the module map: what each package owns and which way the imports go
docs/state-machines.md  every state machine in the app: states, moves, bugs found
docs/security/endpoints.md  the endpoint table: every route, who may call it, its checks and limits (a test keeps it in step with the code)
docs/review.md       the code and security review: each finding, its severity, the fix or why it stays
```

## CI and deploy

[.github/workflows/ci.yml](.github/workflows/ci.yml) runs on every push and pull request:

1. **Lint and test** (required on `main`): golangci-lint, gofmt, `sqlc diff`, Go tests against a Postgres service container and Azurite (including the route × role table, CSRF, ban, 422, owner and scoring tests), the **leave-one-pro-out and detection accuracy** step (prints each pro's score and each held-out reference's guess), the **coach agent eval** (replays the recorded Gemini answers; prints the model table), `govulncheck`, `npm audit`, TypeScript type check, Vitest, then Playwright against the real Go server, which signs in through the fake Google and reads a real clip with the real pose model.
2. **Deploy to Azure Container Apps** (pushes only, after tests pass): builds the image, pushes it to GitHub Container Registry (`ghcr.io`) and deploys a new revision. A push to `main` updates the live app. A push to a `slice/*` branch deploys the same image to a separate preview app (`talent-bridge-preview`) with its own URL, so a slice is checked live before merge. The preview app has its own Neon branch (`preview`, a copy of the live database made once, with no auto-delete) and reads it from the `PREVIEW_DATABASE_URL` secret, so test data never reaches the live database; without that secret a preview deploy fails instead of using the live one. Azure trusts GitHub through OIDC (a managed identity with a federated credential), so no key is stored anywhere. The database URLs, the Google client secret and the admin emails and the Gemini API key are GitHub Actions secrets that the deploy copies into Container Apps secrets. After a deploy, CI checks that `/api/health` is up and that `/auth/google/start` sends the browser to Google with PKCE, a state and a nonce.

Every action in the workflow is pinned to a full commit SHA, with its version in a comment (`actions/checkout@<sha> # v7.0.1`), so a moved tag cannot change what runs. [.github/dependabot.yml](.github/dependabot.yml) checks the actions, the Go modules, the npm packages and the Docker images weekly and opens a PR when a newer release exists. [.github/workflows/dependabot-auto-merge.yml](.github/workflows/dependabot-auto-merge.yml) turns on auto-merge for patch and minor updates, so one merges by itself once CI passes; a failing one, or a major update, waits for the owner. A merge made with the workflow token starts no push workflow, so the same job then starts CI on `main` by hand (`workflow_dispatch`), and that run deploys. CI also runs `govulncheck ./...` and `npm audit --audit-level=high`; a known vulnerability in code the app calls, or a high advisory in the web packages, fails the check.

How CI, Docker and Azure Container Apps fit together is explained for beginners in [docs/learning/01.md](docs/learning/01.md). How sign-in works, file by file, is in [docs/learning/02.md](docs/learning/02.md). How a clip becomes a saved analysis, the lite vs full benchmark, the stored format and SAS vs proxy are in [docs/learning/03.md](docs/learning/03.md). The reference register, the shot-gate count under a row lock and how the old CSVs were measured are in [docs/learning/04.md](docs/learning/04.md). DTW as dynamic programming, the phase rules and how they were checked frame by frame, the score formula and the leave-one-pro-out test with its limit are in [docs/learning/05.md](docs/learning/05.md). Shot detection, the confirm step, the rules for every shot and view, the near-duplicate rule and the accuracy test are in [docs/learning/06.md](docs/learning/06.md); why detection now asks the shot group is in [docs/learning/detection-groups.md](docs/learning/detection-groups.md), and the down-the-pitch view rule in [docs/learning/batting-view.md](docs/learning/batting-view.md). The coach agent loop file by file, the typed tools, the grounding check, the eval design and the model choice are in [docs/learning/07.md](docs/learning/07.md). What a state machine is here, the bugs the pass found and the coach run lease are in [docs/learning/state-machines.md](docs/learning/state-machines.md).

## Third-party files

The app serves MediaPipe's WebAssembly runtime and the Pose Landmarker models (lite and full, float16 v1) unchanged under the Apache License 2.0; the licence and a notice are served with them at `/mediapipe/LICENSE` and `/mediapipe/NOTICE` ([web/third_party/mediapipe/](web/third_party/mediapipe/)). The Playwright test clip (`web/e2e/fixtures/side-on.webm`) is a 2 s cut of a bowling clip the owner filmed, used with the bowler's consent; the same bowler's two clips are also stored as pose numbers in `internal/scoring/testdata/athletes/`, next to three of the owner's own batting clips, and all three as pose JSON in `web/e2e/fixtures/refs/` (the e2e tests use them as a test reference set). The scoring fixtures in `internal/scoring/testdata/refs/` and `testdata/view/` are pose numbers only (no picture or video of any pro clip).

## License

The code in this repository is under the [MIT License](LICENSE), copyright 2026 Vidit Arora. The licence covers this project's own code only. Third-party parts keep their own terms:

- **MediaPipe** (the Tasks Vision WebAssembly runtime and the Pose Landmarker lite and full models): Apache License 2.0, served unchanged with its licence and notice ([web/third_party/mediapipe/](web/third_party/mediapipe/)).
- **Gemini:** the coach agent calls the Google Gemini API with the deployer's own key, through Google ADK for Go and the `genai` SDK (both Apache License 2.0). Use of the API and its output follows the Gemini API terms of service. No key or model file is in this repository.
- **PoseForge:** the joint metric definitions follow the paper by S. S. Dash and A. Narechania, *PoseForge: Editable Pose Analytics for AI-Assisted Sports Coaching*, arXiv 2608.05971 (2026), Table 2. Only the published definitions are used. The PoseForge code has no licence, so none of it is copied.
- **Demo video** (`docs/demo/`): shows the owner and his friend Shishir, with their consent. The MIT License gives no right to reuse their likeness.
- **Test clip and athlete pose files** (`web/e2e/fixtures/`, `internal/scoring/testdata/athletes/`): filmed by the owner, used with the bowler's consent for this project's tests. The MIT License gives no right to reuse that person's likeness; ask before you reuse them.
- **Pro pose numbers** (in test data and in the git history): joint positions measured from broadcast clips. The clips are not in the repository, and this licence gives no rights to them.
- Go modules and npm packages keep their own licences (see `go.mod` and `web/package.json`).

## Old code

The 2026 hackathon code (Python, OpenCV, an LSTM, Gemini) was removed in slice 1; the pro broadcast clips and model files were also removed from the git history. The 12 pro cricket pose CSVs were imported into the database in slice 4 as old CSV references (ADR 0008) and then removed from the repo, together with 2 out-of-scope badminton CSVs. They are still in the git history (`git show dffc74e:reference_data/cricket/Bumrah.csv`); a few real rows are kept as test data in `internal/legacy/testdata/`.
