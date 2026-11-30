import { For, Match, Show, Switch } from "solid-js";
import { messages as m } from "../messages";
import { fixFirst, METRIC_NAMES, PHASE_NAMES, isStride, sheetRows, type Fault, type Mark } from "../result/sheet";
import { useSession } from "../session";
import { InkIn } from "../result/InkIn";

/**
 * Home page: an open scorebook (owner's choice, 2026-12-01). The left page
 * says what Talent-Bridge does and what to do next; the right page is a
 * scored session with synthetic numbers, laid out by the same code as a
 * real result, so a visitor sees the mechanism before signing in.
 */
export function Home() {
  return (
    <div class="spread">
      <section class="spread__page spread__page--pitch" aria-labelledby="home-heading">
        <h1 id="home-heading" class="page__title home__title">
          {m.home.heading}
        </h1>
        <p class="home__lede">{m.home.intro}</p>
        <NextStep />
        <h2 class="sr-only">{m.home.stepsHeading}</h2>
        <ol class="ruled-list home__steps">
          <For each={m.home.steps}>{(step) => <li>{step}</li>}</For>
        </ol>
        <p class="note home__note">{m.home.buildNote}</p>
      </section>
      <Example />
    </div>
  );
}

/** The one next step for who is here: sign in, analyse, scout or curate. */
function NextStep() {
  const session = useSession();
  const role = () => session.me()?.user.role;
  return (
    <div class="home__actions">
      <Switch
        fallback={
          <>
            <a class="action action--primary" href="/signin">
              {m.home.signInToStart}
            </a>
            <a class="action" href="#example">
              {m.home.seeExample}
            </a>
          </>
        }
      >
        <Match when={role() === "athlete"}>
          <a class="action action--primary" href="/analyses/new">
            {m.home.start}
          </a>
          <a class="action" href="/history">
            {m.home.history}
          </a>
        </Match>
        <Match when={role() === "coach"}>
          <a class="action action--primary" href="/scouting">
            {m.home.scout}
          </a>
          <a class="action" href="#example">
            {m.home.seeExample}
          </a>
        </Match>
        <Match when={role() === "admin"}>
          <a class="action action--primary" href="/admin/references">
            {m.home.register}
          </a>
          <a class="action" href="/admin/reports">
            {m.home.reports}
          </a>
        </Match>
        <Match when={session.me() && role() === null}>
          <a class="action action--primary" href="/welcome">
            {m.nav.chooseRole}
          </a>
        </Match>
      </Switch>
    </div>
  );
}

/*
 * The synthetic session: fast bowling, side-on (the shot scored today).
 * Every number is made up for this page and labelled so; the layout,
 * marks, ranges and the "Fix first" wording come from the real code.
 */
const PHASES = ["back_foot_contact", "front_foot_contact", "release"] as const;
const METRICS = ["front_knee", "bowling_elbow", "trunk_lean", "stride_length"] as const;
const mk = (phase: string, metric: string, value: number, lo: number, hi: number): Mark => ({
  phase,
  metric,
  value,
  lo,
  hi,
  seen: true,
  ranged: true,
  fault: value < lo - (isStride(metric) ? 0.1 : 6) || value > hi + (isStride(metric) ? 0.1 : 6),
});
const MARKS: Mark[] = [
  mk("back_foot_contact", "trunk_lean", -4, -5, -1),
  mk("front_foot_contact", "front_knee", 168, 165, 173),
  mk("front_foot_contact", "bowling_elbow", 169, 167, 174),
  mk("front_foot_contact", "trunk_lean", 7, 5, 9),
  mk("front_foot_contact", "stride_length", 1.8, 1.7, 2.0),
  mk("release", "front_knee", 138, 158, 170),
  mk("release", "bowling_elbow", 175, 173, 178),
  mk("release", "trunk_lean", 33, 12, 41),
];
const FAULT: Fault = { phase: "release", metric: "front_knee", value: 138, lo: 158, hi: 170, size: 20, weight: 1 };
const SCORE = 62;

function Example() {
  const rows = sheetRows(MARKS, PHASES, METRICS);
  const note = fixFirst(FAULT);
  return (
    <section id="example" class="spread__page spread__page--example" aria-labelledby="example-heading" tabindex="-1">
      <div class="example__head">
        <h2 id="example-heading" class="sheet__title">
          {m.home.exampleHeading}
        </h2>
        <span class="tag tag--synthetic">{m.home.synthetic}</span>
      </div>
      <div class="example__top">
        <div class="total total--box">
          <span class="total__label">{m.analysis.score}</span>
          <span class="total__value total__value--ink">
            {SCORE}
            <span class="total__out"> {m.analysis.outOf}</span>
          </span>
        </div>
        <figure class="example__plate">
          <ExamplePlate />
          <figcaption class="plate__legend">
            <span class="plate__key">
              <span class="swatch swatch--you" aria-hidden="true" /> {m.home.plateAthlete}
            </span>
            <span class="plate__key">
              <span class="swatch swatch--pro" aria-hidden="true" /> {m.home.platePro}
            </span>
          </figcaption>
        </figure>
      </div>
      <InkIn class="scroll-x" region={m.home.exampleSheet}>
        <table class="ruled scoresheet scoresheet--compact">
          <caption class="sr-only">{m.home.exampleSheet}</caption>
          <thead>
            <tr>
              <th scope="col">{m.analysis.phaseCol}</th>
              <For each={METRICS}>
                {(metric) => (
                  <th scope="col">
                    {METRIC_NAMES[metric]}
                    <Show when={isStride(metric)}>
                      <span class="scoresheet__unit">{m.analysis.strideUnit}</span>
                    </Show>
                  </th>
                )}
              </For>
            </tr>
          </thead>
          <tbody>
            <For each={rows}>
              {(row) => (
                <tr>
                  <th scope="row">{PHASE_NAMES[row.phase]}</th>
                  <For each={row.cells}>
                    {(c) => (
                      <Show
                        when={c.kind !== "unused"}
                        fallback={
                          <td class="scoresheet__unused" aria-label={m.analysis.legendUnused}>
                            –
                          </td>
                        }
                      >
                        <td class={`scoresheet__cell scoresheet__cell--${c.kind}`} style={{ "--i": c.order }}>
                          <span class="scoresheet__value">
                            <Show
                              when={c.kind === "fault"}
                              fallback={
                                <span class="mark mark--ok" aria-hidden="true">
                                  ·
                                </span>
                              }
                            >
                              <span class="mark mark--fault" aria-label="fault">
                                ✗
                              </span>
                            </Show>
                            {c.text}
                          </span>
                          <span class="scoresheet__range">{c.range}</span>
                        </td>
                      </Show>
                    )}
                  </For>
                </tr>
              )}
            </For>
          </tbody>
        </table>
      </InkIn>
      <p class="scroll-cue">{m.analysis.swipe}</p>
      <div class="coach-note example__note">
        <h3 class="coach-note__title">
          {m.analysis.fixFirst}: {note.title}
        </h3>
        <p class="coach-note__numbers">{note.numbers}</p>
        <p>{note.advice}</p>
      </div>
    </section>
  );
}

/** Two stick figures at release: the athlete in ink over the pro in grey (synthetic). */
function ExamplePlate() {
  return (
    <svg class="example__svg" viewBox="0 0 220 240" role="img" aria-label={m.home.plateAlt}>
      <g fill="none" stroke="var(--plate-pro)" stroke-width="9" stroke-linecap="round" stroke-linejoin="round">
        <path d="M108 70 L114 128 L88 180 L78 232" />
        <path d="M114 128 L144 176 L170 230" />
        <path d="M110 82 L144 40 L152 10" />
        <path d="M110 82 L76 112 L56 138" />
        <circle cx="106" cy="52" r="13" />
      </g>
      <g fill="none" stroke="var(--ink)" stroke-width="4" stroke-linecap="round" stroke-linejoin="round">
        <path d="M104 74 L110 130 L94 176 L72 212 L70 234" />
        <path d="M110 130 L142 180 L164 234" />
        <path d="M106 86 L134 44 L136 14" />
        <path d="M106 86 L72 118 L50 140" />
        <circle cx="101" cy="56" r="12" fill="var(--paper)" />
      </g>
      {/* The fault mark at the front knee: the sheet's ✗, drawn. */}
      <path d="M64 204 L80 220 M80 204 L64 220" stroke="var(--ink-fault)" stroke-width="3" stroke-linecap="round" />
    </svg>
  );
}

export function NotFound() {
  return (
    <>
      <h1 class="page__title">{m.notFound.heading}</h1>
      <p>
        <a href="/">{m.notFound.back}</a>
      </p>
    </>
  );
}
