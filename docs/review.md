# Code and security review

Date: 2026-12-01. Scope: the whole codebase on `main` at `388c797` (after the architecture pass), not a diff. Each finding was checked with a failing test or a concrete repro before a fix. Ideas that could not be shown to fail are not listed as findings.

Severity: **High** = data of one user reaches another, or money/abuse with no limit. **Medium** = a rule in the PRD or an ADR is broken in a way a user can use. **Low** = hardening. **Info** = checked, no change.

## Findings fixed

### R1. The coach's sent list kept showing an athlete who left the list (Medium, privacy)

`GET /api/contact-requests/sent` built a card (`profile.CoachView`: name, bio, age band, region and signed read URLs of up to 6 key frame pictures) for **every** athlete the coach had ever sent a request to. After the athlete turned discoverable off, withdrew guardian consent (which turns discoverable off under 18), was hidden by the admin, or was banned, the coach still got the card and fresh 15-minute picture URLs each time the page loaded. ADR 0005 says a coach sees an athlete only while the athlete is in the scouting list, and hide/ban must remove the athlete from coaches' view.

- **Repro:** `TestSentListDropsTheCardOfAnAthleteWhoLeftTheList` (`internal/scouting/scouting_test.go`). Before the fix, 4 of its 5 cases failed: pending + discoverable off, pending + hidden, pending + banned, accepted + hidden.
- **Fix:** `CoachSentRequests` returns `card_visible`: the athlete is not hidden, not banned, still an athlete, and either discoverable now or has accepted this request. `Sent` builds cards (and signs picture URLs) only for those. Others come back with `"athlete": null`, which the page already shows as a note; its text is now "Profile no longer shown". An accepted request keeps its card when the athlete only turns discoverable off, because they chose to connect with that coach; it still loses the card after a hide or ban. The shared contact details of an accepted request do not change (ADR 0005: an accept cannot be taken back in v2).

### R2. The daily analysis limit could be passed: by deleting, and by sending saves at once (Medium, cost abuse)

`POST /api/analyses` allowed 30 saves a day by counting the athlete's analyses that **still exist** in the last 24 hours, and it counted before the insert with no lock.

1. Save, ask the coach (up to 3 paid Gemini runs each), delete, save again: the count went back down, so there was no limit on saves or on model runs, and each save also signs new Blob Storage upload URLs.
2. Six saves sent at once with a limit of 2: 5 passed.

- **Repro:** `TestDailyLimitCountsDeletedAnalyses` (third save after two deletes answered 201, want 429) and `TestDailyLimitHoldsForParallelSaves` (5 of 6 passed, want 2) in `internal/analysis/analysis_test.go`.
- **Fix:** migration `00013_analysis_save_events.sql` adds `analysis_save_events` (one row per save, kept when the analysis is deleted; filled with the last day's analyses so the limit holds across the deploy). In the save transaction the server takes a per-athlete advisory lock (`LockAthleteSaves`), deletes that athlete's events older than a day, counts the rest, records the new save and inserts the analysis. The same lock pattern is already used for contact requests and reports. The migration is additive, as the preview and live apps share one database. Deleting an analysis is still a real delete of the analysis, its key frames and pictures; the event row holds only the athlete id and a time.

### R3. `golang.org/x/crypto` v0.58.0 had an advisory (Low, dependency)

`govulncheck` listed GO-2026-5932 (`x/crypto/openpgp`) in a required module. The app does not import `openpgp` (the module comes in through `azidentity` for `pkcs12`), so no code path reached it. Bumped to v0.59.0 anyway; `govulncheck` now shows no module-level finding for it.

## Checked, no change

| # | Area | What was checked | Result |
|---|---|---|---|
| C1 | Route authz | `server.Routes` is the one route table; `Access{}` denies by default; the route × role test fails on a route with no row. Every `{id}` route reads with the owner or the side in the `WHERE` (`GetOwnAnalysis`, `GetRequestState`, `AthleteDecide`, `CoachWithdraw`), so another user's id is 404. Profile and history routes take no user id. | OK |
| C2 | CSRF | Every non-GET/HEAD/OPTIONS route behind `Guard` needs `X-CSRF-Token`, compared in constant time, one token per auth session. Session cookie is also `SameSite=Lax`. | OK |
| C3 | Session cookie | `__Host-` prefix, `Secure`, `HttpOnly`, `Path=/`, no `Domain`. Only the SHA-256 of the 256-bit id is stored. Idle (7 d) and absolute (30 d) expiry. Rotated at sign-in (fixation). Ban deletes all sessions; a removed admin email drops the admin role at the next request. | OK |
| C4 | OAuth | Authorization code + PKCE S256, `state` and `nonce` in a 10-minute `__Host-` cookie, both compared in constant time; ID token signature, issuer, audience and expiry verified by `go-oidc`. A non-Google issuer is refused unless issuer and `PUBLIC_URL` are both loopback. Admin needs `email_verified`. | OK |
| C5 | SQL injection | All SQL is sqlc with parameters; no string-built SQL in Go. | OK |
| C6 | XSS | Solid renders text, no `innerHTML` anywhere in `web/src`. The one user-given link (reference source) is a link only for `http(s)` URLs. CSP: `script-src 'self' 'wasm-unsafe-eval'`, no inline script, `frame-ancestors 'none'`. Report and request text is checked as plain text on the server too. | OK |
| C7 | SSRF | The server makes outbound calls only to Google (fixed issuer), Gemini and Blob Storage (fixed account URL from config). No user-given URL is fetched. | OK |
| C8 | Uploads | The server never takes picture bytes. Upload SAS allows only `create` of one named blob for 10 minutes (no overwrite, read or delete); read SAS only `read` for 15 minutes, `Content-Type` forced to `image/jpeg`. The check and the sweep accept 100 B-512 KiB with a JPEG header and delete anything else, also a re-upload after a rejection. Blob paths hold only random ids. On Azure, SAS are user-delegation (managed identity, no account key); the Azurite key is refused for any non-loopback host. JSON bodies have `MaxBytesReader` limits (4 MiB for a pose sequence, smaller elsewhere). | OK |
| C9 | Rate limits | Sign-in 20/min per IP (last `X-Forwarded-For` entry, which the Container Apps ingress sets); detect 10/min; saves 30/day (R2); coach 3 model runs per analysis plus a 60 s lease; scouting 30 pages/min; contact requests 10/day and 30 pending; reports 10/day. The in-memory per-minute limits are per instance (at most 2); this is written in the code and accepted. | OK |
| C10 | Contact details (ADR 0005) | `CoachProfiles` has no contact or guardian column, and its row type is pinned by a test. Contact columns are joined only for `state = 'accepted'`, and the Go code checks the state again. `TestContactDetailsOnlyAfterAccept` checks every coach-facing answer for the athlete's email, phone, note, Google email and guardian email. | OK |
| C11 | Minors | Discoverable on needs an age band and phone, and under 18 a consent row, all under the profile row lock; withdrawing consent turns discoverable off in the same transaction. The `CHECK` on `profiles` backs this up. | OK (consent is self-declared: a known limit in the README) |
| C12 | Report / hide / ban | Scouting list and `FindableAthlete` filter `discoverable`, `hidden_at`, `banned_at` and role. A hide survives delete and re-save (from the moderation log). Ban signs out everywhere and withdraws a coach's pending requests; the admin cannot be banned. Reports: one open per target, 10 a day under a lock, only a target the reporter can see. | OK, plus R1 |
| C13 | Error messages | Handlers log the error and answer a fixed code (`internal`, `unavailable`); the health check never shows the database error. Sign-in failures go to `/signin?error=<short reason>`. | OK |
| C14 | Coach agent | The athlete's name is cut to one word of letters and sent as JSON data; the grounding check refuses any number, drill or order the tools did not give, so a prompt injection cannot put new facts on the page. | OK |
| C15 | Secrets | `git log --all -p` searched for Google API keys, OAuth client secrets, Postgres/Neon URLs, storage keys, GitHub tokens and private keys, and for `.env`/key files: none. The Azurite key in the repo is the public emulator key and is refused off localhost. | OK |
| C16 | Dependencies | `npm audit`: 0 vulnerabilities. `govulncheck` (v1.1.4): 0 that the code reaches. Left: GO-2026-6278 in `gorilla/websocket` v1.5.3 (weak mask PRNG, client side), pulled in by `google.golang.org/genai` for its live API, which the app does not call; no tagged fix exists. | Left as is |
| C17 | CI/CD | Workflow `permissions: contents: read`; the deploy job adds only `packages: write` and `id-token: write`, runs only on pushes (never on pull requests, so a fork PR gets no secrets or Azure token), and only in the `azure` environment, which the federated credential's subject names. No stored Azure key. Secrets reach Container Apps as `secretref:`. Actions are pinned to major tags, not SHAs. | OK; SHA pinning is optional hardening, not done |

## For the owner (not done by the agent)

- **Preview app and live app share one database and the same secrets.** A `slice/*` push deploys to `talent-bridge-preview` with the live `DATABASE_URL`, Google secret and Gemini key. Only the owner pushes branches, so this is accepted, but a Neon branch for previews would keep test data out of live data. No change made.
- **GitHub Actions are pinned to commit SHAs** (done after the review): every `uses:` in `.github/workflows/ci.yml` names the full commit SHA of the latest release in its major version, with the version in a comment. `.github/dependabot.yml` checks the `github-actions` ecosystem weekly and opens a PR when a pin is out of date. Merge those PRs when CI is green.
- Nothing needs a secret rotation: no secret was found in the repo or its history.

## How this was checked

`go test -race ./...` against Postgres 18 and Azurite, Vitest (139 tests), `tsc`, `golangci-lint` (0 issues), `gofmt`, `govulncheck`, `npm audit`, and a `git log -p` secret search. The three new tests above fail on `388c797` and pass after the fix.
