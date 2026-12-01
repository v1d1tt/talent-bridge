// The motion-study plate (UI detail pass, owner's choice 2026-12-01): the
// pages are drawn as technical plates on a measuring grid. These are the
// shared parts: a title block, the phase strip (athlete over pro at every
// phase, with joint markers), the timeline of where each phase was found,
// a dashed outline figure for empty states, and the plan of the pitch with
// the two camera places. All drawing is our own SVG; no picture is loaded.
import type { JSX } from "@solidjs/web";
import { For, onSettled, Show } from "solid-js";
import { messages as m } from "../messages";
import { fitBoth, type Skeleton } from "../pose/overlay";
import { PHASE_NAMES } from "../result/sheet";
import { faultJoint, figurePaths, timelineMarks, type StripFault } from "./figure";

/** A drawing's title block: a row of labelled cells. Values are real data, never filler. */
export function TitleBlock(props: { label: string; cells: { label: string; value: JSX.Element }[] }) {
  return (
    <dl class="title-block" aria-label={props.label}>
      <For each={props.cells}>
        {(c) => (
          <div class="title-block__cell">
            <dt>{c.label}</dt>
            <dd>{c.value}</dd>
          </div>
        )}
      </For>
    </dl>
  );
}

/**
 * Draws its SVG strokes on in ink the first time it is on screen (owner's
 * choice: "ink-in once"). Same rules as the sheet's InkIn: nothing starts
 * hidden unless the script runs, reduced motion never animates.
 */
export function Draw(props: { class?: string; children?: JSX.Element }) {
  let box!: HTMLDivElement;
  onSettled(() => {
    const still = typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (still || typeof IntersectionObserver === "undefined") return;
    box.classList.add("draw-wait");
    const io = new IntersectionObserver(
      (entries) => {
        if (!entries.some((e) => e.isIntersecting)) return;
        box.classList.replace("draw-wait", "draw-go");
        io.disconnect();
      },
      { threshold: 0.3 },
    );
    io.observe(box);
    return () => io.disconnect();
  });
  return (
    <div ref={box} class={props.class}>
      {props.children}
    </div>
  );
}

const W = 220;
const H = 260;

/** One figure: the pro in grey under the athlete in ink, fitted together, with a ring on the fault's joint. */
function PhaseFigure(props: { athlete: Skeleton; pro: Skeleton; joint: number | null; label: string }) {
  const at = () => fitBoth(props.athlete, props.pro, W, H);
  const head = (s: Skeleton) => at()(s[0][0], s[0][1]);
  const headR = () => Math.abs(at()(0.22, 0)[0] - at()(0, 0)[0]);
  const ring = () => (props.joint === null ? null : at()(props.athlete[props.joint][0], props.athlete[props.joint][1]));
  return (
    <svg class="figure-svg" viewBox={`0 0 ${W} ${H}`} role="img" aria-label={props.label}>
      <g class="figure figure--pro">
        <For each={figurePaths(props.pro, at())}>{(p) => <path d={p.d} pathLength="1" />}</For>
        <circle cx={head(props.pro)[0]} cy={head(props.pro)[1]} r={headR()} pathLength="1" />
      </g>
      <g class="figure figure--you">
        <For each={figurePaths(props.athlete, at())}>
          {(p) => <path d={p.d} pathLength="1" class={p.seen ? undefined : "figure__unseen"} />}
        </For>
        <circle cx={head(props.athlete)[0]} cy={head(props.athlete)[1]} r={headR()} pathLength="1" />
      </g>
      <Show when={ring()}>
        {(c) => (
          <g class="figure__fault">
            <circle cx={c()[0]} cy={c()[1]} r="13" pathLength="1" />
            <circle class="figure__joint" cx={c()[0]} cy={c()[1]} r="3.5" />
          </g>
        )}
      </Show>
    </svg>
  );
}

export type StripPhase = { phase: string; athlete: Skeleton; pro: Skeleton; frame?: number };

/**
 * The phase strip: every phase side by side, as plates of one motion study.
 * A phase with a fault gets the red ✗ and its numbers under the figure, and
 * a ring on the joint when the plate can place it (figure.ts faultJoint).
 */
export function PhaseStrip(props: {
  phases: StripPhase[];
  faults: StripFault[];
  view: string | null;
  label: string;
  athlete: string;
  pro: string;
}) {
  const faultAt = (phase: string) => props.faults.find((f) => f.phase === phase);
  return (
    <figure class="strip">
      <Draw class="strip__cells">
        <For each={props.phases}>
          {(p) => {
            const f = () => faultAt(p.phase);
            const name = () => PHASE_NAMES[p.phase] ?? p.phase;
            return (
              <div class={f() ? "strip__cell strip__cell--fault" : "strip__cell"}>
                <PhaseFigure
                  athlete={p.athlete}
                  pro={p.pro}
                  joint={f() ? faultJoint(f()!.metric, p.athlete, props.view) : null}
                  label={m.plates.figureAlt(name(), props.athlete, props.pro, f()?.title)}
                />
                <Show when={f()}>
                  {(x) => (
                    <p class="strip__fault">
                      <span class="mark mark--fault" aria-hidden="true">
                        ✗
                      </span>{" "}
                      {x().value} <span class="strip__range">{x().range}</span>
                    </p>
                  )}
                </Show>
                <p class="strip__caption">
                  <span>{name()}</span>
                  <Show when={p.frame !== undefined}>
                    <span class="strip__frame">{m.plates.frameShort(p.frame!)}</span>
                  </Show>
                </p>
              </div>
            );
          }}
        </For>
      </Draw>
      <figcaption class="plate__legend">
        <span class="sr-only">{props.label}. </span>
        <span class="plate__key">
          <span class="swatch swatch--you" aria-hidden="true" /> {props.athlete}
        </span>
        <span class="plate__key">
          <span class="swatch swatch--pro" aria-hidden="true" /> {props.pro}
        </span>
      </figcaption>
    </figure>
  );
}

/** Where each phase was found along the clip: a frame ruler with a mark per phase (red ✗ for a fault). */
export function Timeline(props: { phases: Record<string, number>; frameCount: number; order: readonly string[]; faulty: ReadonlySet<string> }) {
  const marks = () => timelineMarks(props.phases, props.frameCount, props.order, props.faulty);
  // A label too close to the one before it drops to a second row, so close phases stay readable.
  const rows = () => {
    let last = -Infinity;
    let row = 0;
    return marks().map((k) => {
      row = x(k.at) - last < 44 ? 1 - row : 0;
      last = x(k.at);
      return row;
    });
  };
  const x = (at: number) => 12 + at * 576;
  const label = () =>
    m.plates.timelineAlt(
      marks().map((k) => `${PHASE_NAMES[k.phase] ?? k.phase} ${k.frame}`),
      props.frameCount,
    );
  return (
    <Draw class="timeline">
      <svg viewBox="0 0 600 78" role="img" aria-label={label()}>
        <line class="timeline__axis" x1="12" y1="18" x2="588" y2="18" pathLength="1" />
        <For each={[0, 0.25, 0.5, 0.75, 1]}>{(t) => <line class="timeline__tick" x1={x(t)} y1="12" x2={x(t)} y2="24" />}</For>
        <For each={marks()}>
          {(k, i) => (
            <g>
              <Show
                when={k.fault}
                fallback={<circle class="timeline__mark" cx={x(k.at)} cy="18" r="5" />}
              >
                <path class="timeline__fault" d={`M${x(k.at) - 6} 12 L${x(k.at) + 6} 24 M${x(k.at) + 6} 12 L${x(k.at) - 6} 24`} />
              </Show>
              <text x={x(k.at)} y={46 + rows()[i()] * 26} text-anchor="middle">
                {k.frame}
              </text>
            </g>
          )}
        </For>
        <text x="12" y="46">
          {m.plates.frameZero}
        </text>
        <text x="588" y="46" text-anchor="end">
          {props.frameCount - 1}
        </text>
      </svg>
    </Draw>
  );
}

/** A dashed outline figure for an empty state: the plate waiting for its first figure. */
export function GhostFigure() {
  return (
    <svg class="ghost" viewBox="0 0 220 240" aria-hidden="true">
      <g>
        <path d="M104 74 L110 130 L94 176 L72 212 L70 234" />
        <path d="M110 130 L142 180 L164 234" />
        <path d="M106 86 L134 44 L136 14" />
        <path d="M106 86 L72 118 L50 140" />
        <circle cx="101" cy="56" r="12" />
      </g>
    </svg>
  );
}

/** An empty state as a blank plate: the outline figure, what is missing, and the next step. */
export function EmptyPlate(props: { title?: string; children?: JSX.Element }) {
  return (
    <div class="empty-plate">
      <GhostFigure />
      <div class="empty-plate__text">
        <Show when={props.title}>
          <p class="empty-plate__title">{props.title}</p>
        </Show>
        {props.children}
      </div>
    </div>
  );
}

/**
 * The pitch from above, with the two camera places the app scores:
 * side-on (level with the player, at right angles to the pitch) and
 * front-on (straight down the pitch). Not to scale.
 */
export function PitchPlan(props: { class?: string }) {
  return (
    <figure class={`pitch ${props.class ?? ""}`}>
      <Draw>
        <svg viewBox="0 0 560 184" role="img" aria-label={m.plates.pitchAlt}>
          <rect class="pitch__strip" x="80" y="56" width="400" height="58" pathLength="1" />
          <line class="pitch__crease" x1="118" y1="42" x2="118" y2="128" pathLength="1" />
          <line class="pitch__crease" x1="442" y1="42" x2="442" y2="128" pathLength="1" />
          <g class="pitch__stumps">
            <circle cx="104" cy="78" r="2.6" />
            <circle cx="104" cy="85" r="2.6" />
            <circle cx="104" cy="92" r="2.6" />
            <circle cx="456" cy="78" r="2.6" />
            <circle cx="456" cy="85" r="2.6" />
            <circle cx="456" cy="92" r="2.6" />
          </g>
          <circle class="pitch__player" cx="430" cy="85" r="6" />
          <text class="pitch__note" x="430" y="150" text-anchor="middle">
            {m.plates.player}
          </text>
          {/* Side-on: level with the player, square to the pitch. */}
          <line class="pitch__sight" x1="430" y1="32" x2="430" y2="50" pathLength="1" />
          <rect class="pitch__camera" x="416" y="10" width="28" height="20" rx="2" />
          <circle class="pitch__lens" cx="430" cy="20" r="5" />
          <text class="pitch__label" x="404" y="25" text-anchor="end">
            {m.plates.sideOn}
          </text>
          {/* Front-on: straight down the pitch, in front of the player. */}
          <line class="pitch__sight" x1="50" y1="85" x2="74" y2="85" pathLength="1" />
          <rect class="pitch__camera" x="16" y="75" width="28" height="20" rx="2" />
          <circle class="pitch__lens" cx="30" cy="85" r="5" />
          <text class="pitch__label" x="8" y="150">
            {m.plates.frontOn}
          </text>
          <text class="pitch__note" x="280" y="178" text-anchor="middle">
            {m.plates.notToScale}
          </text>
        </svg>
      </Draw>
    </figure>
  );
}
