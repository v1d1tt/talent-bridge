# Glossary

The words below have one meaning everywhere in Talent-Bridge: in code, in the database, in the UI and in docs. If code needs a new domain word, add it here first.

## People and roles

| Term | Meaning |
|---|---|
| **Athlete** | A signed-in user who records clips and gets sessions. Any age from 13. |
| **Coach** | A signed-in user with the coach role. Can see the scouting list and send contact requests. |
| **Admin** | The owner. Manages references, shot gates, reports and bans. |
| **Guardian** | The parent or legal guardian of an athlete under 18. Gives guardian consent. |

## Movement and analysis

| Term | Meaning |
|---|---|
| **Clip** | A short video the athlete picks or records. It stays on the device. The server never receives it. |
| **Landmarks** | The 33 body points per frame that MediaPipe Pose Landmarker returns (normalised image x, y, plus visibility; world x, y, z in metres). |
| **Pose sequence** | The landmarks of all frames of one clip, in time order, plus the frame rate. |
| **Discipline** | `batting` or `bowling`. |
| **Shot** | One named action inside a discipline: for example `straight_drive`, `pull`, `cover_drive` (batting) or `fast_bowling`, `leg_spin` (bowling). Each shot has its own references. Shots are never mixed. |
| **View** | The camera angle of a clip: `side_on` (camera square to the pitch) or `front_on` (camera straight down the pitch). Detected from the pose: the width rule (how wide the body looks), then the **down-the-pitch rule** for narrow bodies. A clip with no clear view is rejected. |
| **Down-the-pitch rule** | A narrow body is front-on, not side-on, when the stride barely shows across the picture and the face looks at the camera. It catches batters filmed from in front, who look as narrow as a side-on clip (`internal/scoring/prepare.go`). |
| **Handedness** | `right` or `left`. Left-handed pose sequences are mirrored to the right-handed frame before comparison. |
| **Phase** | A named key moment inside a shot. Bowling: `back_foot_contact`, `front_foot_contact`, `release`. Batting: `stance`, `stride`, `contact`. Every phase is found by rules on positions inside one frame (docs/learning/05.md, 06.md). |
| **Phase rules** | The rules that find a shot's phases in a clip, per discipline and view (`internal/scoring/phases.go`). A clip where they find nothing is refused with how to film again. Every reference must pass its shot's rules. |
| **Stance** (batting) | The batter's set-up before the step: the frame before the feet gap first changes by 0.3 torso lengths. |
| **Contact** (batting) | Bat meets ball. With no bat or ball in a pose sequence, it is read from the hands: the bottom of their swing after the stride, or their furthest point toward the bowler for the pull and the hook. |
| **Depth** (`D`) | How far a landmark is ahead of the hips along the line the body faces, from MediaPipe's world z, in torso lengths. Front-on, the stride shows in depth, not in the picture. |
| **Torso length** | The distance from the shoulder midpoint to the hip midpoint (median over the clip). The unit of every distance in scoring, so near and far cameras give the same numbers. |
| **Stride** (scoring) | A run of frames where the ankles are at least 1.5 torso lengths apart. The run-up, the delivery and the follow-through all have strides. |
| **Delivery stride** | The bowling stride from back-foot contact to release: the first stride in which the bowling arm points straight up. |
| **Gather** | The last frame before front-foot contact where the feet are still together (the front knee tucked up). Back-foot contact is measured there. |
| **Not read** (sheet cell) | A metric that is not judged at that phase (for example, stride length at release). Shown as a grey dash. Different from "not measured" (a hidden joint, struck through). |
| **Joint angle** | An angle at one joint (for example front knee, bowling-arm elbow), computed from three landmarks. |
| **Metric** | A measured value used for scoring: a joint angle at a phase, or a distance such as feet gap. Definitions follow PoseForge (arXiv 2608.05971): front knee, front elbow, bowling elbow, trunk lean, side lean (trunk lean seen from the front), head position, hip-shoulder separation, stance width, stride; plus arm angle (front-on bowling: the bowling arm from the vertical). |
| **Sheet** | The phases × metrics a shot is scored on in a view: bowling side-on, bowling front-on, batting side-on, batting front-on (`internal/scoring/metrics.go`). |
| **Reference** | The pose sequence of one pro player for one shot and one view, with player name, handedness and source. Created on the admin page with the same browser pose code as an analysis. No picture of a pro clip is stored or shown. |
| **Source** (reference) | Where a pro clip came from: a URL or a short note. Shown as a link only when it is an http(s) URL. |
| **Old CSV reference** | A reference imported once from the 2026 hackathon CSVs (`origin = legacy_csv`, ADR 0008). It has 13 body points and no world positions. It is drawn, but it does not count toward a shot gate. |
| **Reference register** | The admin page (`/admin/references`) that lists every reference in ruled rows and shows the shot gates. |
| **Not measured** (landmark) | A landmark with all six values 0: the clip's source never had that point (old CSV references). Different from a landmark the model could not see (low visibility). |
| **Reference set** | All references for one shot + view. |
| **DTW** | Dynamic time warping. Aligns two pose sequences of different speed so the same moments line up. Written by hand in Go. |
| **Reference range** | For one metric at one phase: the lowest to the highest value among the references of the set. |
| **Fault** | A metric at a phase that is outside the reference range by more than its tolerance. Its size is the distance outside the range in tolerances; faults are ranked by size × weight. |
| **Score** | A number from 0 to 100 for one session, computed only on the server, on save, from the DTW distance to the closest pro and the faults (formula in `internal/scoring/score.go`). |
| **Closest pro** | The reference with the smallest DTW distance to the athlete's pose sequence. |
| **Shot group** | What the athlete says they film before detection: `batting`, `pace` (fast bowling) or `spin` (off spin, leg spin). Detection picks the shot only within the group, because the pose alone does not tell pace from spin well enough. Not the same as a drill group. |
| **Shot detection** | The server's guess of a clip's shot (`POST /api/analyses/detect`): among the offered sets of the clip's view and shot group, the set nearest to the clip, each set read with its own shot's phase rules. A set's distance is the mean DTW distance to its 2 nearest references. It stores nothing. The athlete confirms or changes it (the confirm step). |
| **Confidence** (detection) | The gap between the nearest and the second-nearest set, as a share of the second's distance: (d2 − d1) / d2, from 0 to 1 (1 when the second shot's rules refuse the clip; none when only one shot is offered in the view). Shown as "Clear" (0.3 and over), "Close call" (0.1-0.3) or "Unsure", with the number. |
| **Offered** (shot + view) | A shot + view whose shot gate is on. Only an offered shot + view takes part in detection and can be saved and scored. |
| **Shot gate** | The rule that a shot + view is offered only when its reference set has 3 or more references of different clips and passes the leave-one-pro-out test. |
| **Near-duplicate** | A reference within 2 degrees per aligned frame (DTW distance) of a clip: the clip is that reference, read again. It is left out of the clip's comparison (score, detection, leave-one-pro-out) and the result names it (ADR 0010). |
| **Leave-one-pro-out test** | For each reference, score it against the other references of the same set. Each must reach the gate threshold. Runs in CI on references exported from the database, and on the server on the live references (ADR 0009). |
| **Gate threshold** | The lowest score a reference may get in the leave-one-pro-out test: 25 for every shot + view (set from fast bowling side-on; to review per set as references arrive). |
| **Session** (analysis) | One analysed clip: pose sequence, shot, view, score, faults, key frames, coaching text. Stored in the `analyses` table. Not the same as an auth session. |
| **Save limit** | Per athlete: 30 saved sessions in any 24 hours, counted from **save events** (`analysis_save_events`: one row per save, kept when the session is deleted), under a per-athlete lock. |
| **History** | The athlete's own earlier sessions (`/history`), per shot: one ruled row per session, newest first, a page at a time. Only the athlete sees it. |
| **Score trend** | The line of an athlete's scores for one shot and view, oldest to newest, on a fixed 0-100 axis. Views are never joined in one line. |
| **Phase strip** | The figures of every phase of a scored session side by side: the athlete in ink over the closest pro in grey, at each one's own frame of that phase. A phase with a fault has the red ✗ and its numbers, and a red ring on the joint when the joint is certain (bowling elbow; front knee filmed side-on). |
| **Phase timeline** | A frame ruler under the phase strip: where in the clip each phase was found, with a red ✗ at a phase that has a fault. |
| **First innings** | The history of an athlete with no sessions yet: an empty book with a link to analyse a first clip. |
| **Compare** (sessions) | Two scored sessions of the same shot and view, cell by cell, older first. Each change is the later value minus the earlier one, marked closer to the pros, further from the pros, or no change (the distance outside each session's own reference range). |
| **Key frame** | A still JPEG at a phase (for example release or contact), cut in the browser and stored in Azure Blob Storage. 2-3 per session: the frames of the three phases the scoring found (sessions saved before slice 5: the moments of most movement). States: `pending` (upload URL given out), `uploaded` (checked: a JPEG of a sane size), `rejected` (not a valid JPEG; deleted). |
| **Pose model** | The MediaPipe Pose Landmarker model that runs in the browser: `lite` or `full`. Picked by a benchmark in slice 3. |
| **Signed URL** (SAS) | A short-lived Azure Blob Storage URL whose query string is signed by the server (a shared access signature). It allows one action on one key frame: create it (10 minutes) or read it (15 minutes). On Azure it is a user delegation SAS: signed with a key the app gets with its managed identity, so no storage account key exists. |

## Coaching

| Term | Meaning |
|---|---|
| **Coach agent** | The LLM agent (Google ADK for Go v2, a Gemini Flash model) that explains a scored session's faults and gives the drills for each one. It may use only its tools, and it never computes a number itself: every number comes from a tool. Code: `internal/coach`. |
| **Tool** (agent) | A typed Go function the coach agent can call, made with `functiontool.New`: `get_faults`, `get_history`, `compare_to_pro`, `get_drills`, and `submit_coaching` (how the agent hands in its answer). |
| **Fault code** | One fault's sheet cell, `phase.metric`, for example `release.front_knee`. Unique within a session. The agent names faults by code. |
| **Fault type** | A metric plus a direction, for example `front_knee.low` (below the pros' range) or `trunk_lean.high` (above it). Drills are linked to fault types. |
| **Drill** | A named exercise from the fixed drill catalogue (`drills` table, 40 drills approved by the owner on 2026-11-30), with how to do it, an amount (how much one practice is, not a schedule), its drill group and the fault types it fixes. |
| **Drill group** | Which kind of player a drill is for: `fast` (fast bowling), `spin` (off spin, leg spin) or `batting` (the 12 batting shots). A fault type means a different thing for a batter than for a bowler, so drills are matched within the group. |
| **Drills for a fault** | Up to 2 drills under each fault on the result page, picked by server code (`DrillsFor`) only from the drill catalogue of the shot's group. No schedule: the athlete decides when and how often to practise (owner, 2026-11-30; this replaced the 4-week drill plan). |
| **Grounding check** | The check on every coach reply before it is shown: every number in the text equals a value a tool returned in that run (with its unit), each fault's drills come only from what `get_drills` gave for that fault, faults follow the scoring's rank order, and there is one note per week. The agent gets one repair; then the template fallback is used. |
| **Eval harness** | The CI test set that runs the coach agent on fixed sessions (`internal/coach/testdata/eval`) and checks grounding, drills and fault order. In CI it replays recorded model answers (cassettes), so it needs no API key; a planted wrong number must fail it. |
| **Cassette** | A recorded coach run: every model response in order, with a hash of each request. A replay whose request differs (a changed prompt, tool or session) fails as stale. |
| **Template fallback** | Fixed coaching text built from the faults and the same drills, used when the model is off, errors, times out or fails the grounding check. Shown in print ink with the label "Standard note". It always passes the grounding check (a test proves it). |

## Scouting

| Term | Meaning |
|---|---|
| **Profile** | The athlete's public card: display name, age band, region, handedness, bio, chosen key frames (up to 6); shots and best scores come with scoring. No contact details. |
| **Age band** | The athlete's age range, chosen by the athlete: `13-15`, `16-17`, `18-22` or `23+`. A band, never a birth date. The first two are under 18. |
| **Region** | Where the athlete plays: one of the 28 states or 8 union territories of India, or "Outside India". |
| **Contact details** | The email, phone and note an athlete chooses to share. Private: a coach sees them only after the athlete accepts their contact request. A phone is needed before discoverable turns on. |
| **Coach view** | The profile as a coach sees it (`CoachView` in code): the public card only. The type has no field for contact details or the guardian's email. Every coach-facing answer (the athlete's preview, the scouting list, the coach's sent requests) uses it for the athlete's details. |
| **Discoverable** | An athlete setting. When on, coaches can find the profile in the scouting list. Off by default. |
| **Guardian consent** | A record that a guardian agreed (tick + guardian email + time) before an athlete under 18 turns on discoverable. |
| **Findable** | An athlete who is in the scouting list now: a profile with discoverable on, not hidden, and a user who is an athlete and not banned. Only a findable athlete can get a new contact request. |
| **Scouting list** | The coach-only page (`/scouting`) of findable athletes: one ruled row each, built from the coach view plus best scores, best score first, a page at a time. Filters: shot, best score range, region, age band. |
| **Best score** | An athlete's highest score of a shot, over all their scored sessions of it (any view). The scouting list shows it per shot; with a shot filter, the row's best score is that shot's, otherwise the best of any shot. |
| **Contact request** | A short message (1-500 characters) from a coach to a findable athlete, with the email (and optional phone) the coach chooses to share. States: `pending`, then once `accepted` or `declined` (by the athlete) or `withdrawn` (by the coach); no other change. On `accepted`, the coach sees the email, phone and note from the athlete's profile and the athlete sees the coach's email and phone. A decline is final for that coach and athlete; after a withdraw the coach may ask again. |
| **Request limits** | Per coach: 10 new contact requests in any 24 hours, and 30 pending at one time. |
| **Report** | A flag by a signed-in user on a target they can see: an athlete's profile (a coach, from the scouting list or a sent request), or the coach or the message of a contact request (the athlete who got it). It has a reason from the fixed list (`impersonation`, `harassment`, `inappropriate`, `minor_safety`, `spam`, `other`) and optional plain text. States: `open`, then once `actioned` (the admin hid or banned) or `dismissed`. |
| **Subject** (report) | The user a report is about: the one the admin may hide or ban. For a contact-request report it is the coach who sent it. |
| **Report limits** | Per user: 10 reports in any 24 hours, and one open report per target. |
| **Report queue** | The admin page (`/admin/reports`) of open reports, oldest first, with each one's context, the hidden profiles, the banned users and the log. |
| **Hidden** | A profile the admin removed from the scouting list (`hidden_at`). The athlete is told. Discoverable does not undo it, and a deleted and re-saved profile stays hidden; only the admin's unhide does. |
| **Banned** | A user the admin blocked (`banned_at`): all their auth sessions are deleted at once, sign-in is refused, and their pending contact requests (as a coach) are withdrawn. The admin cannot be banned. Unban lets them sign in again. |
| **Moderation log** | The audit log of admin actions (dismiss, hide, unhide, ban, unban): who, what, when, and the report. Written in the same transaction as the action; the table refuses UPDATE and DELETE. |

## Auth

| Term | Meaning |
|---|---|
| **Auth session** | A server-side sign-in record in Postgres (`auth_sessions`), pointed to by an httpOnly cookie. It ends 7 days after its last use (idle expiry) or 30 days after sign-in (absolute expiry), whichever is first. Not the same as an analysis session. |
| **CSRF token** | A per-auth-session token that every state-changing request must send in the `X-CSRF-Token` header. |
| **Role** | `athlete`, `coach` or `admin`. A new user chooses athlete or coach once, at first sign-in (role choice). Admin is never chosen: it comes from the `ADMIN_EMAILS` setting, for a Google-verified email. |
| **Access rule** | What a route needs: public, optional (anyone; the session is used if there is one), signed in, or one of some roles. A route with no rule lets nobody in (deny by default). |
| **Fake Google** | The local OpenID Connect provider (`cmd/fake-google`) that tests and local development sign in through. The server trusts it only on localhost (ADR 0007). |
