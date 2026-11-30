# State-machine pass

**What was done:** every place where a value moves through named steps was listed in [docs/state-machines.md](../state-machines.md) (10 machines). Four of them now have their states and allowed moves written down in one place, with table tests. The pass found and fixed 8 bugs and 3 gaps; each has a regression test that fails on the old code.

## 1. What a state machine is here

A state machine is a value with a fixed list of **states**, a list of **events**, and a **table** of which event moves which state to which next state. Every other move is refused.

Most code has state machines without saying so. In this app:

- A contact request is `pending`, then `accepted`, `declined` or `withdrawn`. That one was already explicit (slice 10).
- The athlete's clip page goes `idle → loading → reading → detecting → confirm → saving → …`. Before this pass, each `await` in one long function was a hidden move, and three different lists said which steps were "busy".
- The coach note of an analysis is "none", "running", "the agent's note", "a fallback we may retry", or "final". The "running" state was not stored at all, so the server could not see it.

When the states are implicit, bugs hide in the moves nobody wrote down: "what happens if the page is reloaded **while** the coach is running?", "what does the page say if the save worked but the next call failed?".

## 2. Before and after

| Machine | Before | After |
|---|---|---|
| Clip flow (`web/src/analyze/flow.ts`) | one `async` function; `busy`, "show the plate" and "show Cancel" were three separate lists | `Step` type + `moves` table; `busy`, `showsPlate`, `cancellable` read the table; `move()` throws on a move the table does not allow (in dev and tests) |
| Coach note (`internal/coach/run.go`) | the claim query's `WHERE` was the only rule; "running" was not stored | `RunState` + `RunStateOf` + `Decide(state) → run / wait / serve`; migration 00012 adds `coach_started_at` (a 60 s lease); a test checks the SQL claim and `Decide` agree in every state |
| Report (`internal/moderation/state.go`) | updates matched `state = 'open'`; nothing in the database refused a reopen | `Next(state, action)` table, used by the admin action; the `reports_guard` trigger (migration 00012) refuses any change after a report is resolved |
| Auth session in the page (`web/src/me.ts`) | `signed-out` with an `offline` flag that no page read | three states: `signed-in`, `signed-out`, `offline`; the layout shows "Server not reachable" with a retry |

## 3. The bugs, and how each was caught

| Bug | What the user saw | Root cause | Fix |
|---|---|---|---|
| B1 | "The analysis was not saved" after it was saved; a retry saved a duplicate | one `catch` for the save and for everything after it | from `saving` on, the only exit is `saved`; the page opens the result |
| B2 | "Reading frame 12 of 60" for ever; Cancel did nothing | `seek()` waited for `seeked` with no time limit and no cancel | 10 s time limit (`ClipError "stalled"`) and the abort signal |
| B3 | "Loading the pose model…" for minutes, no way out | no Cancel in `loading`; the model `await` ignored the abort | Cancel shows in `loading`; `untilAborted()` races the load with the abort |
| B4 | "Saving the key frames…" could stay | `fetch` PUT with no time limit | `AbortSignal.timeout(30 s)` per upload; the check call 20 s |
| B5 | a reload while the coach writes started a second paid model run; after 3, a false "coach limit" | the claim could not see a run in progress | a lease: the second request waits for the stored note |
| B6 | a failed coach request showed "Standard note" with no drills, no retry | `failed` drawn like the template fallback | its own state: an error line and "Try again" |
| B7 | on a cold start, a signed-in user was told to sign in | offline was folded into signed-out | its own state with automatic and manual retry |
| B8 | a user who left the role choice had no way back | nothing linked to `/welcome` after the first redirect | "Choose your role" in the header while the role is not chosen |
| G1, G3 | a request or report changed elsewhere kept buttons that could only fail | a 409/404 was shown as a generic error | the list reloads and says what changed |

B5 was proven before the fix: a Go test sends 4 requests 20 ms apart with a slow fake model; the old code made 3 model runs and answered the 4th with 429. B1 and B3 were proven the same way: the new page tests fail when run against the old `NewAnalysis.tsx`. The report trigger test fails when the trigger is disabled.

## 4. How the coach note lease works

1. `ClaimCoachRun` is one `UPDATE … SET coach_attempts = coach_attempts + 1, coach_started_at = now() WHERE …` that only matches when a run is allowed **and** no lease is live (`coach_started_at IS NULL OR older than 60 s`). Postgres row locks make it atomic: of two requests, one updates the row; the other's `WHERE` no longer matches.
2. The request that gets no row reads the facts (`GetCoachRun`, with "running" computed by the database clock) and calls `Decide`. `wait` polls every 250 ms for up to 25 s (inside the server's 30 s write timeout); `serve` answers with what is stored.
3. `SaveCoaching` clears the lease. A run that fails before the save frees it too (a deferred `ReleaseCoachRun`). A run lost with its replica frees it when the lease ages out.

Why a lease and not a lock held for the run? A transaction or advisory lock would hold a database connection for up to 25 s per run (Neon's pool is small), and it would die with the connection anyway. A lease is one timestamp column and survives restarts.

## 5. Tests added

- Go: `TestRunStateOf`, `TestDecideTable` (every state × runs left / none), `TestCoachOneRunAtATime` (B5), `TestCoachClaimAgreesWithDecide` (10 stored states: the SQL and `Decide` agree), `TestCoachLeaseEndsForADeadRun`, `TestReportTransitionTable`, `TestDatabaseGuardsTheReportStates`.
- Vitest: `analyze/flow.test.ts` (every from × to pair of the step table; `saveSession` with a failed check, a failed cut, the upload time limit), `pose/extract.test.ts` (B2), `pages/NewAnalysis.test.tsx` (B1, B3, cancel at confirm), `pages/Analysis.test.tsx` (B6), `pages/Requests.test.tsx` (G1), the offline and role-link tests in `App.test.tsx` (B7, B8), the queue test in `Reports.test.tsx` (G3).

Versions: no new library. Solid 2.0.3 (checked: a write shows only after the next microtask, so the page keeps its own copy of the current step for the table check), Go 1.27, pgx 5.13, sqlc 1.31.1, goose 3.30.

## 6. Interview questions

**Q: Two browser tabs ask the server to run the coach for the same analysis at the same moment. How do you make sure the model runs once?**
A: The claim is a single conditional `UPDATE` that takes a lease (`coach_started_at = now()`) only when no live lease exists. Postgres locks the row for the first update, so the second sees the new lease and matches no row. That request then reads the state, sees "running", and waits for the stored note. A dead run frees the lease after 60 s.

**Q: Why write the allowed moves as a table instead of `if` statements?**
A: A table can be tested exhaustively: the test walks every (state, event) pair and checks the allowed ones and that every other one is refused. With scattered `if`s you only test the paths you thought of. The table is also the single place a new developer, or an agent, reads to see what can happen next.

**Q: The save worked but uploading a picture failed. What should the user see?**
A: The result. Once the server answered 201 the analysis exists; saying "not saved" invites a retry that makes a duplicate. So the flow has no `failed` state after `saving`: a failed picture is shown as "not uploaded" on the result page, and the server's sweep settles it.
