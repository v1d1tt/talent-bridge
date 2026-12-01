# Code and security review

## What was done
A review of the whole codebase, not a diff: every route and its access rule, the sign-in flow, sessions and CSRF, every SQL query that a coach's answer comes from, uploads and signed URLs, rate limits, the coach agent, CI and deploy, the git history (for secrets), and the dependencies (`govulncheck`, `npm audit`). The full list, with severity and the reason for each "no change", is in [docs/review.md](../review.md).

The rule: **a finding counts only after a test fails on it.** Two did:

1. **R1, sent list.** A coach's sent list showed the athlete's card and fresh picture URLs forever, even after the athlete turned discoverable off or was hidden or banned.
2. **R2, daily limit.** The 30-a-day save limit counted analyses that still exist, so delete-and-save-again had no limit (and each save can start paid Gemini runs); and the count ran without a lock, so 5 of 6 saves sent at once passed a limit of 2.

## How the code flows now
- **R1:** `GET /api/contact-requests/sent` → `scouting.Service.Sent` (`internal/scouting/requests.go`) → `store.CoachSentRequests` (`db/queries/scouting.sql`) returns `card_visible` per row → `profile.Service.CoachViews` is called only with those athlete ids → the rest answer `"athlete": null` → `Requests.tsx` shows "Profile no longer shown".
- **R2:** `POST /api/analyses` → `analysis.Service.Create` (`internal/analysis/analysis.go`) → one transaction: `LockAthleteSaves` (advisory lock on the athlete id) → `DeleteOldSaves` → `CountSavesSince` → 429 if at the limit → `RecordSave` → `CreateAnalysis` → key frame rows. Table: `analysis_save_events` (migration 13).

## Why this way
- **A rule in SQL, checked again in Go.** `card_visible` sits next to the other "accepted only" joins, so the one query file says who sees what. It uses the same conditions as `FindableAthlete`, the query that decides who a coach may contact.
- **An event table, not a soft delete.** The athlete's delete must stay a real delete of the pose data and pictures (privacy). A row with only a user id and a time is enough to count saves.
- **An advisory lock, not `SERIALIZABLE`.** The project already locks per coach (requests) and per reporter (reports) with `pg_advisory_xact_lock(hashtextextended(...))`. The lock ends with the transaction, so it cannot leak.
- **Versions:** Go 1.27, pgx 5, sqlc 1.31.1, goose 3.30, `golang.org/x/crypto` 0.59.0 (bumped from 0.58.0), govulncheck 1.1.4.

## What was left, and why
- `gorilla/websocket` advisory: the code never calls it (it comes with the Gemini SDK's live API), and there is no tagged fix.
- The preview app uses the live database and secrets: an owner decision, listed in the review.
- In-memory per-minute limits are per instance: at most 2 instances, written down in the code.

## Interview questions
1. *Why did the daily limit fail even though the count was right?* Because it counted the wrong thing (rows that exist, not saves made) and ran outside a lock. A limit is a count of events under a lock; "rows that exist now" is state, and the user controls that state with delete.
2. *Why is a coach's sent list a privacy problem when the coach already saw the card in the scouting list?* Consent can change. Turning discoverable off, withdrawing guardian consent, or an admin hide must take effect for every coach-facing answer, not only the list. Signed picture URLs make it worse: each page load gave new working URLs.
3. *How did you know a finding was real?* Each one has a test that failed on the old code (`TestSentListDropsTheCardOfAnAthleteWhoLeftTheList`, `TestDailyLimitCountsDeletedAnalyses`, `TestDailyLimitHoldsForParallelSaves`) and passes now. Ideas with no failing test were not counted as findings.
