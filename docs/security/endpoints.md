# Endpoint table

Every route of the server, who may call it, what it checks and what it limits. Source of truth for routes: `server.Routes` in [internal/server/server.go](../../internal/server/server.go) (one table, deny by default: the zero `auth.Access` refuses everyone, see [internal/auth/access.go](../../internal/auth/access.go)).

The route x role test `TestRouteRoleTable` in [internal/server/routes_test.go](../../internal/server/routes_test.go) fails when a route has no row there. `TestEndpointDocListsEveryRoute` in the same file fails when this table and `server.Routes` do not list the same routes. To add a route: add its row here and in `routeTable`.

Last full audit: 2026-12-09 (read-only), then the fixes in [docs/learning/sec-01-audit-fixes.md](../learning/sec-01-audit-fixes.md).

## Rules for every route

- Every route behind `Guard`, except GET, HEAD and OPTIONS, needs the `X-CSRF-Token` header (constant-time compare).
- Session cookie `__Host-tb_session`: HttpOnly, Secure, SameSite=Lax, 256-bit id, only the SHA-256 is stored, idle 7 days, absolute 30 days.
- All JSON bodies: `DisallowUnknownFields` and `MaxBytesReader` (`httpjson.Decode`, or the same code inline).
- Server timeouts: ReadHeader 5 s, Read 15 s, Write 30 s, Idle 60 s (`cmd/server/main.go`).
- "Limits" lists only limits that exist in code. "per inst." means kept in memory, per server instance (at most 2 replicas).

## The 44 routes

| # | Method + path | Who may call | Input and validation | Limits | Output fields | Notes |
|---|---|---|---|---|---|---|
| 1 | GET /api/health | anyone (public) | none | none per caller; the database check is cached for 5 s per instance, so many calls run one query | status, version (git sha), db status, latency_ms, schema_version | DB error text stays in the log. The cache keeps the public route from using the pool (MaxConns=4); the first call after 5 s runs the check (health.go) |
| 2 | GET /auth/google/start | anyone | none | 20 req/min per IP (start+callback share it), per inst. | 302 to Google with state, nonce, PKCE S256 | sets `__Host-tb_signin` cookie (10 min) |
| 3 | GET /auth/google/callback | anyone | query `state`, `code`, `error`; state in cookie, constant-time compare; nonce checked; ID token verified (sig, iss, aud, exp); admin needs email_verified | same IP limit | 303 to `/` or `/welcome`, or `/signin?error=<short reason>` | session rotated at sign-in; banned user refused. display_name from Google: control and bidi characters removed, cut to 80 runes (`displayName`, google.go) |
| 4 | POST /auth/signout | signed in (any role incl. none) + CSRF | none | none | 204 | |
| 5 | GET /api/me | anyone (optional session) | none | none | own id, email, display_name, role, csrf_token (own only) | |
| 6 | POST /api/me/role | signed in, role not yet set + CSRF | body {role}: only athlete or coach, 1 KiB | one-time (`WHERE role IS NULL`) | own user JSON | admin cannot be chosen (comes from ADMIN_EMAILS + verified email) |
| 7 | POST /api/analyses/detect | athlete + CSRF | body <= 4 MiB; pose.Validate (15-600 frames, fps 15-60, 1-10 s, 33x6 values, ranges, NaN refused); handedness; group | 10/min per athlete, per inst. | view, guess (code, name), confidence, candidates (shot, name, distance) | stores nothing |
| 8 | POST /api/analyses | athlete + CSRF | same body + shot code (must exist and gate enabled); unknown fields refused; optional `Idempotency-Key` header, a uuid (400 `bad_key`): the same key from the same athlete stores one analysis | 6 saves/min per athlete, per inst. (`save_limit`, checked first); 30 saves/24 h per athlete (`daily_limit`), read before the body is decoded and counted again under an advisory lock at save | id, key-frame upload SAS URLs (create-only, 10 min) | a refused request costs one count query, not a decode and a score |
| 9 | GET /api/analyses/{id} | athlete, owner only (404 otherwise) | path uuid (36 chars) | none | own pose sequence, score, faults, sheet, coaching view, key-frame read SAS URLs (15 min) | `WHERE id AND user_id` |
| 10 | POST /api/analyses/{id}/key-frames/check | athlete, owner + CSRF | path uuid | none (calls Blob Storage per pending frame) | same as 9 | blob accepted only 100 B-512 KiB with JPEG magic, else deleted |
| 11 | POST /api/analyses/{id}/coach | athlete, owner + CSRF | path uuid; no body read | 3 model runs per analysis, 60 s lease, 25 s timeout, 8 LLM calls/run; global cap of 300 model runs per UTC day (`COACH_MAX_RUNS_PER_DAY`, table `coach_day_runs`); past it the template note is served (reason `daily_cap`) | coaching view only (no tool trace, no tokens) | prompt: name cleaned to one word of letters, JSON data block, grounding check on all numbers/drills; the athlete-side cap is the 30 saves a day (row 8) |
| 12 | DELETE /api/analyses/{id} | athlete, owner | path uuid | none | 204 | 409 while uploads open |
| 13 | GET /api/history | athlete | none | none | own shot list with counts | user id from session only |
| 14 | GET /api/history/compare | athlete | query a, b uuids, must differ | none | two own sessions, deltas | missing and foreign id both 404 |
| 15 | GET /api/history/sessions | athlete | query shot (must exist), limit 1-MaxLimit, before (cursor, parsed and validated) | page size cap | own sessions page | |
| 16 | GET /api/history/trend | athlete | query shot | TrendCap | own scored points | |
| 17 | GET /api/shots | athlete, coach, admin | none | none | shot list, scored views | |
| 18 | GET /api/profile | athlete | none | none | own profile incl. contact, guardian email, key-frame choices with read URLs | |
| 19 | PUT /api/profile | athlete + CSRF | 16 KiB; display_name 1-40, bio <= 500, plain text (no control or bidi chars); age band and region from DB lists; email via mail.ParseAddress and no `? & % #` (they would add a subject or body to the `mailto:` link); phone 8-15 digits; note <= 200; key_frame_ids <= 6, own and uploaded only | none | own profile | `discoverable` cannot ride along (unknown field) |
| 20 | PUT /api/profile/discoverable | athlete + CSRF | {discoverable: bool} | none | own profile | needs age band + phone; under 18 needs consent row; under profile row lock |
| 21 | POST /api/profile/guardian-consent | athlete + CSRF | {agreed, guardian_email}; email rule as in row 19 | none | own profile | self-declared, not verified (ADR 0005) |
| 22 | DELETE /api/profile/guardian-consent | athlete + CSRF | none | none | own profile | turns discoverable off if under 18 |
| 23 | GET /api/profile/preview | athlete | none | none | own CoachView | |
| 24 | DELETE /api/profile | athlete + CSRF | none | none | own (empty) profile | |
| 25 | GET /api/scouting | coach | query shot, region, age_band (checked against lists), min/max 0-100, limit 1-50, after (cursor validated) | 30 pages/min per coach, per inst. | athlete CoachView cards (no contact fields; pinned by a test), best scores, key-frame read URLs | coach role is self-chosen (ADR 0005) |
| 26 | POST /api/contact-requests | coach + CSRF | 8 KiB; athlete_id uuid (must be findable); message 1-500 plain text; coach email valid (rule as in row 19); phone optional | 10 per 24 h, 30 pending, per-coach advisory lock; one request per pair, declined = final | id, state, created_at | |
| 27 | GET /api/contact-requests/sent | coach | none | newest 100 | own requests; athlete card only while visible; athlete contact only when accepted (SQL join + Go check) | |
| 28 | POST /api/contact-requests/{id}/withdraw | coach, own pending request (404 else) + CSRF | path uuid | none | id, state | |
| 29 | GET /api/contact-requests/inbox | athlete | none | newest 100 | own requests, coach_name (Google display name), message; coach contact only when accepted | |
| 30 | POST /api/contact-requests/{id}/accept | athlete, own pending request (404 else) + CSRF | path uuid | none | id, state | |
| 31 | POST /api/contact-requests/{id}/decline | athlete, own pending request (404 else) + CSRF | path uuid | none | id, state | |
| 32 | POST /api/reports | any signed-in user + CSRF | 4 KiB; target (profile, coach, contact_request), reason from fixed list, details <= 500 plain text, id uuid; reporter must be able to see the target (else 404) | 10 per 24 h, one open per target, advisory lock | id, state, created_at | |
| 33 | GET /api/admin/reports | admin | query after (uuid) | page 50 | queue incl. subject email (admin only) | |
| 34 | POST /api/admin/reports/{id}/dismiss | admin + CSRF | path uuid | none | report, action, subject | audit-logged in same tx |
| 35 | POST /api/admin/reports/{id}/hide | admin + CSRF | path uuid | none | same | |
| 36 | POST /api/admin/reports/{id}/ban | admin + CSRF | path uuid | none | same | admin cannot be banned |
| 37 | GET /api/admin/moderation | admin | none | caps 100/100/50 | hidden, banned (with email), log | |
| 38 | POST /api/admin/users/{id}/unhide | admin + CSRF | path uuid | none | action, subject | |
| 39 | POST /api/admin/users/{id}/unban | admin + CSRF | path uuid | none | action, subject | |
| 40 | POST /api/admin/references | admin + CSRF | body <= 4 MiB; pose.Validate; shot, view, player <= 80, source <= 500; optional `Idempotency-Key` header as in row 8 | none (admin) | id | |
| 41 | GET /api/admin/references | admin | none | none | register (no pose sequences) | |
| 42 | GET /api/admin/references/{id} | admin | path uuid | none | one reference with pose sequence | |
| 43 | DELETE /api/admin/references/{id} | admin + CSRF | path uuid | none | 204 | gate retested |
| 44 | GET /api/admin/shot-gates | admin | none | none | counts + LOPO result | |
| - | GET / and other paths | anyone | static files from web/dist (with robots.txt, sitemap.xml and og.png), own HTML for `/`, `/signin` and `/settings`, SPA fallback; path.Clean applied | none | files; CSP, nosniff, X-Frame-Options DENY, HSTS, referrer policy set on every response | no CORS headers at all (same-origin only) |

## Checked in the audit (no change needed)

1. **XSS:** Solid renders text; no `innerHTML`, `eval` or `dangerouslySetInnerHTML` in `web/src`. CSP `script-src 'self'`, `style-src 'self'`. The `mailto:` links are the only user value in a link with a scheme; they escape the address (`mailtoHref` in `web/src/scouting.ts`).
2. **IDOR:** every `{id}` route has the owner or the side in its `WHERE`.
3. **/admin:** the role guard is on the server and in the route table test.
4. **Keys in the browser:** the built bundle `web/dist` holds no API key, OAuth secret or database URL.
5. **Prompt injection:** the only user text the model sees is the Google name, cleaned to one word of letters inside a JSON data block. Typed tools. The server checks every number, drill and fault order in the reply.
6. **Mass assignment:** `DisallowUnknownFields` everywhere; the role can be set once, to athlete or coach.
7. **Price, payment, coupon, negative quantity:** none in this app. Number ranges of pose data are checked (`pose.Validate`).
8. **Login code guessing:** Google OAuth only; an IP limit on the sign-in routes.
9. **SQL injection:** all SQL is sqlc; no string-built SQL outside `internal/store`.
10. **Secrets in git:** no hit in any commit. `.env` is never tracked.
11. **Uploads:** video never leaves the device. Key frames go straight to Blob Storage through create-only SAS URLs. The server accepts 100 B to 512 KiB with a JPEG signature and deletes the rest. A SAS URL cannot cap the size while uploading, so an oversize blob lives until the check or the sweep (low, accepted).
12. **CORS:** none set; same origin only. **CSRF:** token plus SameSite=Lax. **Error messages:** fixed codes, no internals.
13. **Dependencies:** CI runs `govulncheck` and `npm audit --audit-level=high`; Dependabot covers Go modules, npm, Docker and GitHub Actions.
