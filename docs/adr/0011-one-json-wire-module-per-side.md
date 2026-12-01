# 0011. One JSON wire module per side

- Status: accepted
- Date: 2026-12-01

## Context
Every API package wrote its own JSON helpers. Before the architecture pass the Go code had 8 copies of `writeJSON`, 4 of `writeError`, 3 of `parseUUID` and 3 of the size-capped `decode`. The web client had 5 copies of the "send JSON, read `{error, message}`, throw" code. The copies were the same today, but nothing kept them the same: a change to the error body or the `Cache-Control: no-store` header on one endpoint would not reach the others.

## Decision
1. **Go: `internal/httpjson`** owns the wire format: `Write`, `Error(code, reason, message)`, `ParseUUID` and `Decode(w, r, v, maxBytes)`. Every handler package imports it. Each package keeps its own body-size limit and its own refusal values (the domain words stay in the domain package).
2. **Web: `web/src/api.ts`** owns the CSRF header name, `refusalOf`, `fail` and `sendJSON`. Each feature module keeps its own error class (`ScoutingError`, `ProfileError`, ...) and passes the class in, so pages can still tell refusals apart with `instanceof`.
3. `httpjson` imports nothing from the app; feature packages depend on it, never the other way.

## Options considered
- **Leave the copies:** zero risk now, but the shared wire contract had no single owner and no test.
- **One generic handler framework (typed handlers returning `(T, error)`):** removes more lines, but changes every handler's shape in one pass and hides the status codes the tests read. Too big for a behaviour-preserving pass.
- **One error class on the web:** simpler, but pages and tests branch on the module error classes.

## Consequences
- The wire format has one test each side (`internal/httpjson/httpjson_test.go`, `web/src/api.test.ts`).
- `auth` keeps a 1-line `writeError` wrapper: its errors have no message field.
