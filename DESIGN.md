---
name: Talent-Bridge
description: Cricket technique, scored against pro players, drawn as a motion-study plate on a measuring grid.
colors:
  paper: "#fbfbf8"
  rule: "#c8d4dd"
  rule-soft: "#eaeff2"
  rule-strong: "#77838f"
  ink: "#1c2430"
  ink-muted: "#5b6573"
  ink-fault: "#b42318"
  ink-coach: "#1d3faf"
  plate-pro: "#b9c2ca"
typography:
  display:
    fontFamily: "system-ui, -apple-system, \"Segoe UI\", Roboto, \"Helvetica Neue\", Arial, sans-serif"
    fontSize: "clamp(2.25rem, 1.3rem + 3vw, 3.75rem)"
    fontWeight: 700
    lineHeight: 1
    letterSpacing: "-0.035em"
  headline:
    fontFamily: "system-ui, -apple-system, \"Segoe UI\", Roboto, \"Helvetica Neue\", Arial, sans-serif"
    fontSize: "clamp(2rem, 1.2rem + 2.6vw, 3.25rem)"
    fontWeight: 700
    lineHeight: 1.05
    letterSpacing: "-0.025em"
  total:
    fontFamily: "system-ui, -apple-system, \"Segoe UI\", Roboto, \"Helvetica Neue\", Arial, sans-serif"
    fontSize: "clamp(3.5rem, 2.5rem + 3vw, 4.75rem)"
    fontWeight: 700
    lineHeight: 0.95
    letterSpacing: "-0.04em"
    fontFeature: "\"tnum\""
  title:
    fontFamily: "system-ui, -apple-system, \"Segoe UI\", Roboto, \"Helvetica Neue\", Arial, sans-serif"
    fontSize: "1.25rem"
    fontWeight: 700
    lineHeight: 1.2
    letterSpacing: "-0.01em"
  body:
    fontFamily: "system-ui, -apple-system, \"Segoe UI\", Roboto, \"Helvetica Neue\", Arial, sans-serif"
    fontSize: "1rem"
    fontWeight: 400
    lineHeight: 1.55
  label:
    fontFamily: "system-ui, -apple-system, \"Segoe UI\", Roboto, \"Helvetica Neue\", Arial, sans-serif"
    fontSize: "0.8125rem"
    fontWeight: 400
    lineHeight: 1.3
  mono:
    fontFamily: "ui-monospace, \"SF Mono\", Menlo, Consolas, monospace"
    fontSize: "0.9em"
rounded:
  none: "0px"
  xs: "2px"
  sm: "3px"
spacing:
  space-1: "0.25rem"
  space-2: "0.5rem"
  space-3: "1rem"
  space-4: "1.5rem"
  space-5: "2.5rem"
  space-6: "4rem"
  line: "2rem"
  measure: "40rem"
  page-max: "80rem"
  gutter: "clamp(1rem, 4vw, 2.5rem)"
components:
  button-primary:
    backgroundColor: "{colors.ink}"
    textColor: "{colors.paper}"
    rounded: "{rounded.sm}"
    padding: "0.5rem 1.125rem"
    height: "2.75rem"
  button-primary-hover:
    backgroundColor: "#323d4c"
  button-primary-active:
    backgroundColor: "#0f141b"
  button-primary-disabled:
    backgroundColor: "{colors.rule-strong}"
    textColor: "{colors.paper}"
  button-secondary:
    backgroundColor: "{colors.paper}"
    textColor: "{colors.ink}"
    rounded: "{rounded.sm}"
    padding: "0.5rem 1.125rem"
    height: "2.75rem"
  button-secondary-hover:
    backgroundColor: "#f1f3f2"
  button-secondary-active:
    backgroundColor: "#e8ebea"
  button-fault:
    backgroundColor: "{colors.paper}"
    textColor: "{colors.ink-fault}"
    rounded: "{rounded.sm}"
    padding: "0.5rem 1.125rem"
    height: "2.75rem"
  input-field:
    backgroundColor: "{colors.paper}"
    textColor: "{colors.ink}"
    rounded: "{rounded.xs}"
    padding: "0.25rem 0.5rem"
    height: "2.75rem"
  nav-tab:
    textColor: "{colors.ink-muted}"
    padding: "0 0.5rem"
  nav-tab-active:
    textColor: "{colors.ink}"
  tag:
    textColor: "{colors.ink-muted}"
    rounded: "{rounded.xs}"
    padding: "0 0.25rem"
  total-box:
    backgroundColor: "{colors.paper}"
    textColor: "{colors.ink}"
    typography: "{typography.total}"
    rounded: "{rounded.none}"
    padding: "0.5rem 1rem 1rem"
  coach-note:
    textColor: "{colors.ink-coach}"
    typography: "{typography.body}"
---

# Design System: Talent-Bridge

## Overview

**Creative North Star: "The Motion-Study Plate"** (UI detail pass, 2026-12-01; before that, "The Scorer's Book")

Every page is a plate of a motion study: a fine measuring grid behind the figures, a title block of facts at the top, and the athlete's skeleton over the pro's at every phase, with joint markers and a frame ruler. The data itself keeps the scorebook's marks: hairline-ruled cells in blue-black ink, a red cross for a fault, a boxed total. The owner moved away from ruled notebook paper so this project does not look like Sports Insight Bot, which is also a "scorer's book". The product shows its mechanism (the sheet of phases and joints with the pros' ranges, the faults marked with a red cross, the athlete's skeleton over the pro's) instead of making claims about it.

The system is flat, quiet and dense where the data is dense. Colour is restrained: one paper, rules, and three inks. Each ink has one fixed meaning. Type is the device's own UI font, with tabular figures for every number. The one motion is ink going onto the page: the sheet inks in cell by cell, faults last.

The system rejects the dark, neon sports-analytics dashboard, ball-tracking broadcast graphics, cream-and-serif "editorial" pastiche, and gamified streaks and badges.

**Key Characteristics:**
- Measuring-grid ground: 0.5rem squares, every fifth line a little darker (no ruled lines, no margin rule).
- Title blocks: a row of labelled cells in a 1px ink frame, holding real facts only.
- Technical plates in SVG: the phase strip, the phase timeline, the pitch plan with the camera places, and a dashed outline figure for empty states.
- Inks with fixed meanings: blue-black for print, red for faults, ballpoint blue for a coach's words.
- Hairline-ruled tables, lists and forms; an ink rule opens each section.
- A boxed total, written large, as a scorebook writes the innings total.
- A double rule as a book's binding between two facing pages.
- System font, tabular figures, no download.

## Colors

A light paper, blue-grey rules, and three inks. Colour carries meaning, never decoration.

### Primary
- **Blue-Black Print Ink** (ink): all print and data, links, the focus ring, the solid primary button, the athlete's figure on the plate, the trend line, and "connected" or "fine" status. 15.1:1 on paper.

### Secondary
- **Scorer's Red** (ink-fault): faults only. Always paired with the ✗ mark. Also the text and border of a destructive button. 6.3:1 on paper.

### Tertiary
- **Ballpoint Blue** (ink-coach): any coach's own words only: the coach agent's "Fix first" note, a coach's contact message, and the rule beside the request form. 8.5:1 on paper.

### Neutral
- **Scorebook Paper** (paper): the page ground and the fill of every control, box and plate.
- **Faded Ink** (ink-muted): secondary text, units, pro ranges, struck cells, inactive tabs. 5.7:1 on paper.
- **Ledger Rule** (rule): hairline rules between rows and cells, plate borders. Decoration only (1.5:1).
- **Faint Page Line** (rule-soft): faint hairlines inside tables and controls. The page ground is the measuring grid (`--grid-line`, `--grid-line-major`).
- **Control Rule** (rule-strong): borders of buttons, inputs and tags, and the disabled primary button. 3.7:1 on paper.
- **Pro's Pencil** (plate-pro): the pro's figure under the athlete's on the skeleton plate, always with a legend.

### Named Rules
**The Fixed Inks Rule.** Each ink has one meaning. Blue-black is print. Red is a fault. Ballpoint blue is a coach's words. Do not use an ink for anything else.

**The Red Needs a Cross Rule.** Red never carries a fault alone. A fault value always has the ✗ mark next to it.

**The Blue Is the Coach Rule.** Links and the focus ring are in blue-black ink, not blue. A standard template note (the fallback when the coach agent does not write) is print, in blue-black ink.

**The No Green Rule.** There is no green anywhere. "Fine" and "connected" are marked in blue-black ink.

## Typography

**Display Font:** the device's UI font (system-ui, with -apple-system, Segoe UI, Roboto, Helvetica Neue, Arial)
**Body Font:** the same
**Label/Mono Font:** ui-monospace (SF Mono, Menlo, Consolas) for code in admin tables only

**Character:** Plain, solid and local. Hierarchy comes from size, weight 700 and tight tracking at large sizes, not from a second face.

### Hierarchy
- **Display** (700, clamp(2.25rem, 1.3rem + 3vw, 3.75rem), line-height 1, -0.035em): the home page headline only, max 13ch.
- **Headline** (700, clamp(2rem, 1.2rem + 2.6vw, 3.25rem), line-height 1.05, -0.025em): the page title of every other page, max 24ch.
- **Total** (700, clamp(3.5rem, 2.5rem + 3vw, 4.75rem) in the box, line-height 0.95, -0.04em, tabular): the score. "out of 100" sits on the same baseline at 1rem, weight 400, in faded ink.
- **Title** (700, 1.25rem, line-height 1.2, -0.01em): section titles ("The sheet", "Key frames"). Names (closest pro, athlete card) use 1.5rem at 700.
- **Body** (400, 1rem, line-height 1.55): all running text. Prose is capped at 40rem. The home lede is clamp(1.0625rem, 1rem + 0.3vw, 1.1875rem) at line-height 1.5.
- **Label** (400 or 700, 0.8125rem to 0.875rem): units, pro ranges, legends, notes, table column heads.

### Named Rules
**The Device Font Rule.** One family, the device's own UI font. No serif, no handwriting face, no web font download. Coach notes use the same font, in ballpoint blue.

**The Tabular Figures Rule.** Every number in a table, total, trend, date or count uses tabular figures.

## Layout

The page is a plate on a measuring grid. The html ground draws 0.5rem squares (`--grid`, `--grid-line` #edf1f3) with every fifth line in `--grid-line-major` (#dfe6eb); both are decoration only (1.1-1.2:1). Text keeps AA over a grid line: faded ink is 4.7:1 on the darker line. Boxes, plates and tables sit on paper (`background: var(--paper)`). The gutter is clamp(1rem, 4vw, 2.5rem). Pages pad 2.5rem on top and 4rem at the bottom. Content is capped at 80rem; prose and single sheets at 40rem.

Sections open with a 1px ink rule on top and separate rows with 1px hairline rules. A heavier 2px ink top rule opens a list header (scouting filters, the request book).

The spacing scale is 0.25 · 0.5 · 1 · 1.5 · 2.5 · 4rem. Row padding inside ruled lists and tables is 0.5rem.

Responsive behaviour:
- Below 64rem the masthead shows the name, the one solid action and Menu; the tabs fold into a ruled list under the masthead.
- At 64rem and up, the home page is two facing plates: two pages (0.95fr and 1.05fr) in a 1px ink frame with a double rule between them. Below that the pages stack, with the double rule on top of the second page.
- At 64rem and up, the result page has two columns (0.8fr and 1.5fr): total, closest pro and plate on the left; sheet, coach's note and key frames on the right. On a phone the order is total, the one fix and its drills, the sheet, the plate.
- Wide tables never widen the page. They scroll sideways in their own box, and below 40rem a line says that they scroll.
- Admin and coach pages (register, moderation, scouting) are laptop-first and widen to 76rem.

### Named Rules
**The Grid Ground Rule.** Every page has the measuring grid. Plates, boxes and tables sit on paper over it; they are never put on a separate shadowed card.

**The Real Facts Rule.** A title block holds only facts the page knows (shot, view, arm, frames, rate). Demo values are labelled synthetic.

**The One Solid Action Rule.** A view has one solid ink button: its main next step. Every other action is outlined.

## Elevation & Depth

The system is flat paper. There are no drop shadows, no gradients other than the page's own ruled lines, and no glass or blur. Depth comes from rules: a 1px ink rule opens a section, hairlines divide rows, a 2px ink box holds the total, and a 3px double rule binds two pages. The masthead sits on the paper with a 1px ink rule under it.

Inset box-shadows appear only as ink marks for a selected state, never as lift: a 2px ink bar under the chosen phase tab, a 3px ink bar left of the current tab in the phone menu, and a 1px inner ink line round a chosen key frame.

### Named Rules
**The Flat Paper Rule.** Nothing floats. If a thing needs weight, give it a heavier rule or a box, not a shadow.

## Shapes

Corners are square or almost square. Buttons have a 3px radius; inputs, tags and frame cells have 2px. Boxes, plates, tables, the spread and the total have square corners.

Lines are the form language. Hairlines (1px rule) for rows and cells, 1px ink for the start of a section, 2px ink for the total box and list headers, and a 3px double ink rule only as the binding between two pages. Phase tabs and key-frame stills are rows of ruled cells.

### Named Rules
**The Box Is the Total Rule.** A full 2px ink box marks the innings total. Other boxes are 1px.

**The Binding Rule.** The double rule is the book's binding. Use it only between two facing pages.

## Components

### Buttons
Outlined print, with one solid ink action.
- **Shape:** almost square (3px radius), at least 44px high, 0.9375rem at weight 600.
- **Primary:** ink fill, paper text. Hover darkens to a lighter ink grey (#323d4c), press goes darker (#0f141b). Disabled or busy: Control Rule fill, paper text.
- **Secondary:** paper fill, ink text, 1px Control Rule border. Hover: ink border and a faint grey fill (#f1f3f2); press: #e8ebea. Disabled: faded text, hairline border.
- **Destructive:** the secondary shape in Scorer's Red (text and border), with a 6% red tint on hover. The words say what it does.
- **Link button:** a button that looks like a link (sign out), underlined in Control Rule, ink on hover.
- **Transitions:** background and border colour, 120ms ease-out.
- **Focus:** the one focus mark everywhere, a 2px ink outline with a 2px offset.

### Tags
- **Style:** a small ruled label: 1px Control Rule border, 2px radius, faded ink, 0.75rem bold uppercase with 0.04em tracking. The "Synthetic example" label uses it at 0.8125rem. It labels a fact (synthetic data, profile state), never introduces a heading.

### Ruled tables and lists
- **Style:** a 1px ink rule on top, 1px hairline rows, 0.5rem cell padding, no boxes, tabular figures. Numbers align right.
- **Numbered steps:** a ruled list with the step number in a 2.5rem column, bold, tabular.

### Inputs / Fields
- **Style:** paper fill, 1px Control Rule border, 2px radius, 44px minimum height, ink text. Each field sits in a ruled row with a bold label and a faded hint.
- **Focus:** 2px ink outline, 1px offset.
- **Choices:** radios and checkboxes use the ink accent colour; a chosen role is underlined 2px.
- **Coach's message:** text in a request form is written in ballpoint blue.

### Navigation
- **Masthead:** at least 4rem high, paper, a 1px ink rule under it. The name is 1.125rem bold with the tagline under it in faded ink at 0.8125rem.
- **Tabs:** faded ink text; hover goes to ink with a hairline under it; the current page is ink, bold, with a 3px ink underline.
- **Account:** user name in bold, role in faded ink, sign out as a link button, then the one solid "New analysis" button.
- **Phone:** name, the solid action and a Menu button. The tabs open as a ruled list under the masthead; the current tab gets a 3px ink bar on its left.
- **In-page tabs:** the same 3px ink underline on a 1px ink rule.

### The boxed total (signature)
The score in a 2px ink box on paper, like a scorebook's innings total. "Score" above in bold, the number large and tabular, "out of 100" on the same baseline in faded ink. The total always shows at once; it is never held back by motion.

### The sheet (signature)
Phases as rows, joints as columns. Each cell has a mark, the value in bold and the pros' range under it in faded ink at 0.8125rem. Marks: `·` = in range, a red ✗ with a red value = fault, `–` = not read at this phase, a struck-through value = joint hidden, not measured. A legend under the sheet explains the marks.
- **Ink-in:** the first time a sheet is seen, and only once it is on screen, cells ink in left to right (opacity and a clip from the left, 300ms, cubic-bezier(0.16, 1, 0.3, 1), 85ms apart). Fault cells come last, slower (420ms, 240ms extra delay). With reduced motion, or on a later visit, every cell is simply there.

### The skeleton plate (signature)
A square-cornered box with a 1px hairline border on paper. The athlete's figure is in ink (3px); the closest pro's figure is under it in Pro's Pencil (6px). A fault joint has a red ✗. A legend with line swatches names both figures. Phase tabs above the plate are a row of ruled cells; the chosen one is ink with a 2px ink bar under it.

### The phase strip and timeline (signature)
One ink-framed row of cells, one per phase; each cell is an SVG figure (pro in Pro's Pencil 8px under the athlete in ink 3.5px), fitted together by `fitBoth`. A phase with a fault gets a red ✗ line with the value and the pros' range under the figure, and a red 13px ring with a red joint dot when the joint is certain (`plate/figure.ts faultJoint`). Captions name the phase and its frame. Under the strip, a frame ruler (0 to the last frame, quarter ticks) marks each phase with an ink dot, a fault phase with a red ✗; close labels drop to a second row.
- **Draw-on (ink-in once):** the first time a plate is on screen its strokes draw on (stroke-dashoffset with pathLength 1, 700ms, cubic-bezier(0.16, 1, 0.3, 1)): the pro first, the athlete 250ms later, the fault ring last. Labels fade in after. Reduced motion: drawn at once.

### Title block
Labelled cells (0.6875rem uppercase faded label, 0.8125rem bold ink value) in a 1px ink frame, hairline dividers; cells wrap on a phone.

### Empty plate
A 7.5rem box with a dashed outline figure in Control Rule, then a bold line saying what is missing and the next step (outlined action).

### Pitch plan
The pitch from above in ink lines (strip, popping creases, stumps), the player as an ink dot, and the two camera places (side-on: level with the player; front-on: straight down the pitch), marked "Not to scale". Its text grows to 22px on a phone so it stays readable when the plan scales down.

### The coach's note (signature)
Ballpoint blue text under a hairline: a bold title ("Fix first: ..."), the numbers in bold tabular figures, then the advice. A coach's new words write in with the same ink-in motion (700ms). The drills under a fault are print, in a small ruled list, because they are the catalogue's words, not the coach's.

### Two facing plates (home)
Two facing pages in a 1px ink frame, joined by a 3px double rule. The left page: a title block, display headline, lede, one solid and one outlined action, the 4 ruled steps, the pitch plan, a short note. The right page: a scored session with a "Synthetic example" tag, a title block, the boxed total, the phase strip and timeline, a compact sheet that inks in, and the coach's note.

## Do's and Don'ts

### Do:
- **Do** keep the measuring grid on every page, with plates, boxes and tables on paper over it.
- **Do** draw figures and plans as our own SVG; never a photo or broadcast frame.
- **Do** open each section with a 1px ink rule and divide rows with 1px hairlines.
- **Do** put a ✗ next to every red fault value, and keep red for faults and destructive actions only.
- **Do** write any coach's own words in ballpoint blue, and everything else (links, focus, template notes, drills) in blue-black ink.
- **Do** use tabular figures for every number.
- **Do** give each view one solid ink button for its main next step; make all other actions outlined.
- **Do** keep touch targets at least 44px (2.75rem) high.
- **Do** label any demo data "Synthetic example" with the ruled tag.
- **Do** let wide tables scroll in their own box, never widen the page.
- **Do** show every cell at once when the user asks for reduced motion.

### Don't:
- **Don't** use drop shadows, gradients, glass or blur. Weight comes from rules and boxes.
- **Don't** use green, or any colour, for "fine" or "connected". Use blue-black ink.
- **Don't** use blue for links or focus; blue means a coach wrote this.
- **Don't** add a serif, a handwriting face or a web font.
- **Don't** build a dark, neon sports-analytics dashboard, ball-tracking broadcast graphics, a cream-and-serif editorial look, or streaks and badges.
- **Don't** hold the total back behind motion.
- **Don't** use the double rule anywhere but the binding between two pages.
- **Don't** show pro broadcast footage; plates show skeletons only.
