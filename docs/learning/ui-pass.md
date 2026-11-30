# UI pass: the Scorer's book on every page

**What was done:** the app had the chosen look ("the Scorer's book") on one screen only, the result page. Every other page was plain text in one narrow column, and the home page did not show the product working. This pass carries the book to every page, rebuilds the home page as an open scorebook with a scored example, puts "Fix first" in the first screen of a result on a phone, and turns links and actions into a clear system. No new feature, no new API, no new dependency.

The owner chose every direction from rendered HTML sketches, in two rounds of four questions (2026-11-30 and 2026-12-01). The critique before the pass scored the app 27/40 (Acceptable). Its main problem (P0) was that a recruiter could not see the product work without an account and a clip.

## 1. What changed, screen by screen

| Screen | Before | After |
|---|---|---|
| Every page | plain paper, one 40rem column, browser-blue links | faint ruled lines and a margin rule (a book page), pages up to 80rem wide, links and focus ring in ink |
| Header | 7 small text links, 178px tall on a phone | section tabs with the current page underlined, one solid "New analysis" button; on a phone: name, New analysis and Menu |
| Home | heading, text, 4 steps, a blue link | an open scorebook: the left page sells (headline, the next step for your role, 4 steps); the right page is a scored session with **synthetic** numbers, laid out by the real sheet code, which inks in |
| Result | phone: "Fix first" about 3 screens down, score blank during the ink-in | reading order is total → Fix first and drills → sheet → plate; on a laptop the grid keeps two columns; the ink-in plays once, when the sheet is on screen; the page ends on "Analyse another clip" |
| History | the sessions table scrolled sideways even at 1440px | the page is wide enough; on a wide screen the trend sits beside the table |
| Profile | one long column | the card form on the left; Discoverable and Delete beside it |
| Reference register | 30 identical "0 references" cells | a line "Offered to athletes: n of 30 shot and view pairs"; empty cells step back in muted ink |
| Settings | the pose benchmark link for everyone | the link shows to the admin only (it is a developer tool) |
| Scouting list | below a laptop width the table ran off the right edge | below 64rem each athlete is a ruled block: name, then labelled facts (`data-label`), then the contact action |
| Profile, hidden by an admin | the status said "Discoverable: coaches can find your profile." above the hidden notice | the status says "Hidden: coaches cannot find your profile." (hidden wins over the switch) |
| Reports | "0 reports are open." and "No open reports." | one line |
| Welcome | "You cannot change this later." in muted text | "This choice is permanent: you cannot change it later." in bold |

## 2. How the code flows

- **Tokens and the page** (`web/src/styles.css`, top): colours, the type scale (`--text-xs` … `--text-display`), spacing, `--page-max` and `--gutter`. `html` draws the ruled lines with a `repeating-linear-gradient`; `body::before` draws the margin rule. `:focus-visible` gives one focus ring everywhere.
- **The header** (`web/src/App.tsx`): `Layout` renders the skip link, the name, and `<nav aria-label="Main">`. `Links` holds the section tabs and the account line; on a phone (CSS below 64rem) they fold under the **Menu** button (`aria-expanded`, `aria-controls`). `Tab` sets `aria-current="page"` from the router's location, so the current section is underlined. A `createEffect` on the path closes the menu and sets the tab title (`pageTitle`, from `messages.titles`).
- **The home page** (`web/src/pages/Home.tsx`): `NextStep` picks the actions by role (signed out, athlete, coach, admin, no role yet). `Example` builds synthetic `Mark`s and a `Fault`, then calls the real `sheetRows` and `fixFirst` from `web/src/result/sheet.ts`. So the example is drawn by the same code as a real result; only the numbers are made up, and the page says "Synthetic example".
- **The ink-in** (`web/src/result/InkIn.tsx`): wraps a sheet in its scrollable, labelled region. In `onSettled` it checks reduced motion, `IntersectionObserver` and whether this sheet was seen before (a list in `localStorage`, read and written in `try/catch`). If it should play, it adds `ink-wait` (cells hidden), and when 35% of the sheet is on screen it swaps to `ink-go` (cells animate, faults last, delays from each cell's `--i`). If anything is missing, no class is added and every cell is simply there.
- **The result page** (`web/src/pages/Analysis.tsx`): the DOM order is the phone's reading order. CSS grid areas (`.result--scored`, ≥64rem) place the sheet beside the total on a laptop, without a second copy of any part.

## 3. Why these choices

- **System font, no download.** The owner chose this in slice 1 and kept it. The type scale and weight carry the hierarchy instead of a display face.
- **Blue means a coach wrote this.** Links used the browser's default blue, so blue meant two things. Links and focus are now ink; ballpoint blue is only for a coach's words (the agent's note or a coach's message).
- **DOM order = reading order.** CSS `order` can move boxes on screen but leaves the screen reader and Tab key in the old order (WCAG 1.3.2). The result page puts its parts in phone order in the DOM and lets the grid lay them out on a laptop.
- **The ink-in never hides content on failure.** Cells are hidden only after the code has decided to animate them, so a browser with no `IntersectionObserver`, reduced motion, or a script error shows a complete sheet.
- **Synthetic, labelled example.** PRODUCT.md forbids invented accuracy or users and pro broadcast footage. The example uses made-up numbers for the shot scored today, says so, and draws stick figures, not video.

## 4. Versions

SolidJS 2 (`solid-js`, `@solidjs/web`, `@solidjs/router`) as already in `web/package.json`; `onSettled` is Solid 2's mount-and-cleanup primitive (the Solid 1 `onMount` is gone). No new packages.

## 5. Interview questions

1. **Why put the ink-in behind an IntersectionObserver instead of a CSS animation on load?**
   On a phone the sheet is below the fold. A load-time animation played where nobody saw it, and the total waited for it. Starting when 35% of the sheet is visible makes the motion visible and keeps the score instant.
2. **How does the home page show a real result without an account or a backend call?**
   It passes synthetic marks to the same pure functions the result page uses (`sheetRows`, `fixFirst`). The layout, marks and wording are real; only the input numbers are made up, and the page labels them.
3. **How do you test the menu and role-based home without a browser?**
   Vitest with `@solidjs/testing-library` renders `App` with a memory router and a stubbed `fetch` for `/api/me`, then asserts the role's next-step link (`App.test.tsx`). The Playwright suite checks the real pages at desktop width.
