import { For, Loading, Match, Show, Switch } from "solid-js";
import { messages as m } from "../messages";
import { fixFirst, METRIC_NAMES, PHASE_NAMES, isStride, sheetRows, type Fault, type Mark } from "../result/sheet";
import { useSession } from "../session";
import { InkIn } from "../result/InkIn";
import type { Skeleton } from "../pose/overlay";
import { stripFaults } from "../plate/figure";
import { EmptyPlate, PhaseStrip, PitchPlan, Timeline, TitleBlock } from "../plate/Plates";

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
        <TitleBlock
          label={m.home.plateLabel}
          cells={[
            { label: m.plates.tb.plate, value: "1 of 2" },
            { label: m.home.tbSubject, value: m.home.tbSubjectValue },
            { label: m.home.tbAgainst, value: m.home.tbAgainstValue },
            { label: m.plates.tb.clip, value: m.plates.tb.clipValue },
          ]}
        />
        <h1 id="home-heading" class="page__title home__title">
          {m.home.heading}
        </h1>
        <p class="home__lede">{m.home.intro}</p>
        {/* Only this part waits for "who is signed in": on a slow link the page is readable at once. */}
        <Loading fallback={<div class="home__actions" />}>
          <NextStep />
        </Loading>
        <h2 class="sr-only">{m.home.stepsHeading}</h2>
        <ol class="ruled-list home__steps">
          <For each={m.home.steps}>{(step) => <li>{step}</li>}</For>
        </ol>
        <PitchPlan class="home__pitch" />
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
 * The synthetic session: fast bowling, side-on (one of the shots scored today).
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
      <TitleBlock
        label={m.home.exampleHeading}
        cells={[
          { label: m.plates.tb.plate, value: "2 of 2" },
          { label: m.plates.tb.shot, value: m.home.exampleShot },
          { label: m.plates.tb.view, value: m.analysis.views.side_on },
          { label: m.plates.tb.arm, value: m.analysis.hands.right },
          { label: m.plates.tb.frames, value: String(FRAMES) },
        ]}
      />
      <div class="example__top">
        <div class="total total--box">
          <span class="total__label">{m.analysis.score}</span>
          <span class="total__value total__value--ink">
            {SCORE}
            <span class="total__out"> {m.analysis.outOf}</span>
          </span>
        </div>
      </div>
      <div class="example__study">
        <PhaseStrip
          phases={EXAMPLE_PLATE}
          faults={stripFaults([FAULT])}
          view="side_on"
          label={m.home.plateAlt}
          athlete={m.home.plateAthlete}
          pro={m.home.platePro}
        />
        <Timeline phases={EXAMPLE_FRAMES} frameCount={FRAMES} order={PHASES} faulty={new Set([FAULT.phase])} />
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

/*
 * The synthetic figures for the example strip, drawn by hand as joint
 * points (x to the right, y down; any unit, the plate fits them). They are
 * mirrored so the run goes toward +x, as the server sends a real plate, so
 * the strip finds the front knee the same way it does for a real result.
 */
type Joints = { head: P; sh: P; elR: P; wrR: P; elL: P; wrL: P; hip: P; knF: P; anF: P; knB: P; anB: P };
type P = [number, number];
function synth(j: Joints): Skeleton {
  const s: Skeleton = Array.from({ length: 33 }, () => [0, 0, 1] as [number, number, number]);
  const put = (i: number, [x, y]: P) => (s[i] = [-x / 60, y / 60, 1]);
  put(0, j.head);
  [11, 12].forEach((i) => put(i, j.sh));
  put(14, j.elR), put(16, j.wrR), put(20, j.wrR); // the bowling arm is the right one
  put(13, j.elL), put(15, j.wrL), put(19, j.wrL);
  [23, 24].forEach((i) => put(i, j.hip));
  put(25, j.knF), put(27, j.anF), put(29, j.anF), put(31, j.anF); // the front leg is the left one here
  put(26, j.knB), put(28, j.anB), put(30, j.anB), put(32, j.anB);
  return s;
}
const EXAMPLE_FRAMES = { back_foot_contact: 41, front_foot_contact: 58, release: 76 };
const FRAMES = 97;
const EXAMPLE_PLATE = [
  {
    phase: "back_foot_contact",
    athlete: synth({ head: [97, 45], sh: [102, 68], elR: [128, 86], wrR: [148, 72], elL: [82, 46], wrL: [72, 22], hip: [108, 126], knF: [88, 168], anF: [78, 200], knB: [118, 174], anB: [120, 228] }),
    pro: synth({ head: [100, 42], sh: [104, 66], elR: [130, 82], wrR: [152, 66], elL: [84, 42], wrL: [76, 18], hip: [110, 124], knF: [92, 166], anF: [80, 198], knB: [120, 172], anB: [124, 226] }),
  },
  {
    phase: "front_foot_contact",
    athlete: synth({ head: [92, 49], sh: [98, 74], elR: [132, 100], wrR: [154, 126], elL: [68, 64], wrL: [50, 52], hip: [104, 130], knF: [78, 178], anF: [62, 230], knB: [136, 172], anB: [164, 216] }),
    pro: synth({ head: [94, 46], sh: [100, 72], elR: [134, 96], wrR: [158, 120], elL: [70, 60], wrL: [52, 46], hip: [106, 128], knF: [76, 176], anF: [58, 228], knB: [138, 170], anB: [168, 214] }),
  },
  {
    phase: "release",
    athlete: synth({ head: [101, 56], sh: [106, 86], elR: [134, 44], wrR: [136, 14], elL: [72, 118], wrL: [50, 140], hip: [110, 130], knF: [94, 176], anF: [72, 228], knB: [142, 180], anB: [164, 234] }),
    pro: synth({ head: [106, 52], sh: [110, 82], elR: [144, 40], wrR: [152, 10], elL: [76, 112], wrL: [56, 138], hip: [114, 128], knF: [88, 180], anF: [78, 232], knB: [144, 176], anB: [170, 230] }),
  },
];

export function NotFound() {
  return (
    <>
      <h1 class="page__title">{m.notFound.heading}</h1>
      <EmptyPlate title={m.notFound.empty}>
        <a class="action" href="/">
          {m.notFound.back}
        </a>
      </EmptyPlate>
    </>
  );
}
