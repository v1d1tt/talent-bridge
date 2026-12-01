# Architecture pass

## What changed
- **`internal/httpjson`** (new): the JSON wire helpers. 8 packages had their own copies of `writeJSON`, `writeError`, `parseUUID` and `decode`; now they call `httpjson.Write`, `httpjson.Error`, `httpjson.ParseUUID` and `httpjson.Decode(w, r, &v, maxBodyBytes)`. 266 lines removed, 105 added in the packages.
- **`web/src/api.ts`** (new): `sendJSON(ErrClass, method, path, csrf?, body?)`, `fail(res, ErrClass)` and `refusalOf(body)`. `profile.ts`, `scouting.ts`, `moderation.ts`, `analyses.ts`, `references.ts` and `history.ts` use it; the 6 copies of `CSRF_HEADER` became one.
- ADR 0011, `docs/architecture.md` (module map).

## How the code flows
`scouting/requests.go` handler → `httpjson.Decode` (413/400 on a bad body) → domain checks → `httpjson.Write` or `writeRefusal` → `httpjson.Error`. In the browser: `Requests.tsx` → `scouting.ts sendRequest` → `api.ts sendJSON(ScoutingError, ...)` → throws `ScoutingError` with the server's code and message.

## Left as it is, and why
- **`refusal` type and `trimLines`** are still in `profile`, `scouting` and `moderation`. They are domain values (each package's own refusal list); moving them would make a "util" package with no single owner.
- **`analysis.go` (800 lines)** holds handlers and the save flow together. Splitting it is a bigger change than this pass; its tests cover it end to end.
- **`me.ts` and `coach.ts`** keep their own fetch: `me` treats a failed call as "offline", and `coach` checks the body shape, not only the status.
- No generic handler framework (see ADR 0011).

## Tests, before and after
Go tests (`go test -race ./...`), the LOPO and detection tests, the coach eval, Vitest (16 files then 17), typecheck: all green before and after.

## Interview questions
1. *Why a shared package and not a framework?* The copies were identical, so one package removes drift with no change in behaviour. A framework would change every handler's shape.
2. *Why keep one error class per web module?* Pages check `instanceof ScoutingError` etc.; passing the class in keeps that and still has one request function.
3. *Which way do imports go?* Features depend on `httpjson`, `store`, `scoring`; the pure domain (`scoring`, `dtw`, `pose`) imports no HTTP or database code.
