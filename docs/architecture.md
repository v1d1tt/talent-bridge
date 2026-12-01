# Architecture: module map

One Go binary serves the API and the built Solid app. Imports go one way: **cmd → server → feature packages → (scoring, dtw, pose, store, blob, httpjson, database)**. No feature package imports another feature's handlers.

## Go (`internal/`)

| Layer | Package | Owns |
|---|---|---|
| Entry | `cmd/server` | config from env, logs, shutdown |
| Routing | `server` | the route table and each route's access rule, static files, security headers |
| Access | `auth` | Google sign-in, auth sessions, CSRF, the guard that puts the user on the request |
| Features (HTTP + rules) | `analysis`, `reference`, `history`, `coach`, `profile`, `scouting`, `moderation`, `health` | one area of the PRD each: its handlers, its refusals and its state tables |
| Pure domain | `scoring` (phases, metrics, faults, score, detection), `dtw`, `pose` | the maths; no database, no HTTP; tested with fixtures (LOPO test) |
| Agent | `coach` (`tools.go`, `ground.go`, `run.go`) | the ADK loop; numbers come from tools, the grounding check gates every reply |
| Adapters | `store` (sqlc, generated), `database` (pool, migrations), `blob` (Azure Blob) | talking to Postgres and storage |
| Wire | `httpjson` | JSON responses, the `{error, message}` body, UUID parse, size-capped decode (ADR 0011) |

## Web (`web/src/`)

| Part | Files | Owns |
|---|---|---|
| API client | `api.ts` | CSRF header, the one `sendJSON`, refusal parsing |
| Feature clients | `analyses.ts`, `history.ts`, `profile.ts`, `scouting.ts`, `moderation.ts`, `references.ts`, `coach.ts`, `me.ts` | typed calls and the module's error class |
| Pose | `pose/` | MediaPipe in the browser, tracking, overlay |
| Clip flow | `analyze/flow.ts` | the step table of the athlete's clip flow |
| Pages | `pages/`, `result/`, `trend/`, `report/` | Solid components; no fetch calls of their own |

## Seams with tests
- `scoring` ↔ fixtures: leave-one-pro-out and detection accuracy tests.
- `coach` ↔ Gemini: recorded cassettes replay through the real loop (eval harness).
- `auth` ↔ Google: the fake OpenID provider (ADR 0007).
- handlers ↔ Postgres: the database tests in CI.
- wire format: `httpjson_test.go`, `api.test.ts`.
