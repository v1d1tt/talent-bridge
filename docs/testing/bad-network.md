# Bad network: what was tested

**The pass mark:** the user always sees a clear state, keeps what they typed or did, and can try again. No blank screen, no endless spinner, no double action.

"Result before" is what the code did before this slice. It was found by running the new test against that code.

| # | Case | Applies | Result before | Fix | Test |
|---|---|---|---|---|---|
| 1 | Wi-Fi to mobile data during a request (the reply is lost) | yes | **Failed.** The read clip was thrown away and the page said "not saved", though the server had saved it. A second try read the clip again and made a second analysis. | The read clip is kept, with **Try again** and **Cancel**. Each save carries one key (`Idempotency-Key`), so sending it again stores nothing twice. | `e2e/network.spec.ts` (lost reply), `NewAnalysis.test.tsx`, `internal/analysis/repeat_test.go` |
| 2 | 3G speed | yes | **Failed.** The home page and Settings stayed blank until `/api/me` answered. | A `<Loading>` boundary around the two parts that wait for the sign-in, so the page draws at once. | `e2e/network.spec.ts` (slow link) |
| 3 | A network login page answers with 200 | yes | Reading passed (pages already showed a message). **Writes failed:** a report or a delete looked done. | Every write needs a JSON answer (or 204). The login page is an error with its own message. | `api.test.ts`, `Reports.test.tsx`, `e2e/network.spec.ts` (200 and `/api/me`) |
| 4 | The API takes 30 s | yes | **Failed.** Only the key frame upload and check had a time limit. Finding the shot could not be cancelled. | 30 s for every request, 60 s for a save and the coach. Finding the shot has Cancel. | `api.test.ts` (gives up), `NewAnalysis.test.tsx` (slow answer) |
| 5 | The AI provider is down | yes (the coach's model) | Passed: the template note is served, and the score does not need the model. | Only the 60 s limit of case 4. | `internal/coach` (model error, timeout, no model), `internal/analysis/coach_test.go`, `Analysis.test.tsx` |
| 6 | The same request is sent twice | yes | **Failed** for an analysis save (4 parallel sends made 4) and an admin reference (made 2). A repeated delete said "not deleted". | The save key, checked again inside the transaction that already holds the lock; a unique index behind it. Delete treats 404 as done. | `internal/analysis/repeat_test.go`, `internal/reference/repeat_test.go`, `References.test.tsx`, `Analysis.test.tsx` |
| 7 | The sign-in ends while a page is open | yes | **Failed.** General errors, and no way to sign in again without losing the read clip. | A banner with a sign-in link that opens in a new tab. The next write by the **same** user takes the new CSRF token. Another user's sign-in is never used. | `api.test.ts`, `App.test.tsx`, `e2e/network.spec.ts` |
| 8 | A picture never loads | yes (key frames) | **Failed.** A broken image. | `Picture`: a box of the same place with the description. | `Analysis.test.tsx`, `e2e/network.spec.ts` |
| 9 | A server error | yes | Pages with their own error boundary passed. An error outside them emptied the app. | One boundary around the page: the header stays, **Try again** reloads, and another page opens normally. | `App.boundary.test.tsx`, `e2e/network.spec.ts` |
| 10 | A link opens something deleted | yes | **Failed.** It said the analysis was not found, with no way on. | A link to the history. | `Analysis.test.tsx`, `e2e/network.spec.ts` |
| 11 | No signal right after paying | n/a | There are no payments. | | |

## Writes that were already safe when sent twice

| Write | Why |
|---|---|
| Contact request | one per coach and athlete; the second gets 409 |
| Report | one open report per target; the page treats 409 as sent |
| Accept, decline, withdraw | only a `pending` request can move; the second gets 409 and the row reloads |
| Choose a role | only while no role is set |
| Save the profile | writes the same row again |
| Run the coach | a 60 s lease on the analysis |

## Not tested

- A real mobile network, a real switch from Wi-Fi to mobile data, and real 3G speed. The browser tests copy them: a reply that is cut, a delayed API, and fixed answers.
- A clip that is still being read is lost if the user reloads the page. The clip never leaves the device, so there is no copy to go back to.
