# Security audit fixes

A read-only audit of all 44 routes found seven things to fix. None leaked data. Most were about cost and abuse: ways to make the server (or the paid coach model) do a lot of work for one user. This note says what each fix is and why.

The full endpoint table is now in [docs/security/endpoints.md](../security/endpoints.md). A test keeps it in step with the code.

## 1. Save requests: refuse early

`POST /api/analyses` decoded the clip and scored it (DTW against every reference) and only then checked the daily limit. A script could make the server score clips that it would refuse anyway.

- A **per-minute limit** (6 per athlete) now runs first. It is the same fixed-window counter that `Detect` uses (`countMinute`). It answers 429 `save_limit`.
- The **daily count** is now also read before the body is decoded (one cheap query). A refused request costs one count query.
- The count under the per-athlete lock stays. It is the one that decides, so saves sent at the same time still cannot pass the limit together.

## 2. Coach: a global daily cap

One athlete is limited to 30 saves a day and 3 model runs per analysis. Many accounts together were not limited. Now the coach service takes one run from the table `coach_day_runs` (one row per UTC day) before it calls the model. One SQL upsert does this, so two requests cannot take the last run together. The table is in the database, so the cap holds over restarts and over both instances.

Past the cap the server serves the template note with the reason `daily_cap`. This reason is retryable, so a later request (the next day) replaces it with the agent's note. Set the cap with `COACH_MAX_RUNS_PER_DAY` (default 300).

## 3. `mailto:` injection

The contact email goes into a `mailto:` link. An address like `a?cc=x&body=hi@example.com` is accepted by Go's `mail.ParseAddress`. In a link, `?` starts a query, so a coach's email could add a Cc or a body to the message the athlete opens.

- The server refuses `? & % #` in an email (`validEmail`).
- The page builds the link with `mailtoHref`: `encodeURIComponent` on the part before the `@`. This also protects against an address saved before the new rule.

## 4. Google display name

The name from Google went to the database with only a length cut. It is shown to other users and it is the one user text the coach model sees. Now control characters and text-direction controls (for example U+202E, which makes text read backwards) are removed, like `profile.plainText` refuses them.

## 5. Health check cache

`GET /api/health` is public and ran a database query per call. The pool has 4 connections, so a flood of calls could use them all. The result is now kept for 5 seconds per instance. One call at a time runs the check; the other calls wait for its result. The answer has the same shape.

## 6. CI and Dependabot

- CI runs `govulncheck ./...` (pinned version) and `npm audit --audit-level=high`.
- Dependabot now covers Go modules, npm (`/web`), Docker and GitHub Actions.

Trade-off: a new advisory can fail an unrelated pull request. That is the point; the fix is to update the package.

## 7. Endpoint table

`docs/security/endpoints.md` lists every route with who may call it, what it checks and what it limits. `TestEndpointDocListsEveryRoute` fails when a route is missing from the table or the table lists a route that does not exist. The route x role test still fails when a route has no row in its own table.

## What to remember

- Put the cheap refusal first, before the expensive work.
- A limit in memory does not hold over two instances. A limit that must hold goes in the database.
- Text that is valid for one parser (an email for `mail.ParseAddress`) can still be dangerous in another place (a URL).
