import { useParams } from "@solidjs/router";
import { createEffect, createMemo, createSignal, Errored, For, Loading, Match, Show, Switch } from "solid-js";
import { AnalysisError, deleteAnalysis, getAnalysis, type Analysis as AnalysisData, type KeyFrame, type PlatePhase } from "../analyses";
import { messages as m } from "../messages";
import { useSession } from "../session";
import { drawOverlay } from "../pose/overlay";
import { Plate } from "../pose/Plate";
import { CoachNotes, useCoaching } from "../result/Coach";
import { InkIn } from "../result/InkIn";
import { stripFaults } from "../plate/figure";
import { PhaseStrip, Timeline, TitleBlock } from "../plate/Plates";
import { isStride, METRIC_NAMES, METRICS, PHASE_NAMES, PHASES, sheetRows, type Cell } from "../result/sheet";
import { Picture } from "../components/Picture";

const seconds = (frame: number, fps: number) => (frame / fps).toFixed(2);

/** /analyses/:id: one saved analysis, as a page of the scorer's book. */
export function Analysis() {
  const params = useParams<{ id: string }>();
  const [attempt, setAttempt] = createSignal(0);
  const [deleted, setDeleted] = createSignal(false);
  // An async memo: it re-runs when the id or `attempt` changes.
  const analysis = createMemo(() => {
    attempt();
    return getAnalysis(params.id ?? "");
  });

  return (
    <section aria-labelledby="analysis-heading">
      <h1 id="analysis-heading" class="page__title">
        {m.analysis.heading}
      </h1>
      <Errored
        fallback={(err, reset) => {
          const e = err();
          const status = e instanceof AnalysisError ? e.status : 0;
          return (
            <Switch fallback={<Failed retry={() => (setAttempt((n) => n + 1), reset())} />}>
              <Match when={status === 404}>
                <p class="intro">
                  {m.analysis.notFound} <a href="/history">{m.analysis.toHistory}</a>
                </p>
              </Match>
              <Match when={status === 401}>
                <p class="intro">
                  {m.analysis.signedOut} <a href="/signin">{m.nav.signIn}</a>
                </p>
              </Match>
            </Switch>
          );
        }}
      >
        <Show
          when={!deleted()}
          fallback={
            <p class="intro" role="status">
              {m.analysis.deleted} <a href="/analyses/new">{m.analysis.newAnalysis}</a>
            </p>
          }
        >
          <Loading fallback={<p class="summary" role="status">{m.analysis.loading}</p>}>
            <Result a={analysis()} />
            <div class="result__next">
              <a class="action action--primary" href="/analyses/new">
                {m.analysis.newOne}
              </a>
              <a class="action" href="/history">
                {m.analysis.toHistory}
              </a>
            </div>
            <DeleteAnalysis id={analysis().id} onDeleted={() => setDeleted(true)} />
          </Loading>
        </Show>
      </Errored>
    </section>
  );
}

/** Deleting the analysis: a second, explicit click confirms it (no modal). */
function DeleteAnalysis(props: { id: string; onDeleted: () => void }) {
  const session = useSession();
  const [step, setStep] = createSignal<"idle" | "confirm" | "busy" | { failed: string }>("idle");
  const t = m.analysis;

  async function remove() {
    const me = session.me();
    if (!me) return;
    setStep("busy");
    try {
      await deleteAnalysis(props.id, me.csrf_token);
      props.onDeleted();
    } catch (err) {
      // Deleted already (the reply to the first try was lost): that is deleted.
      if (err instanceof AnalysisError && err.status === 404) return props.onDeleted();
      setStep({ failed: err instanceof AnalysisError && err.reason ? err.reason : t.failedDelete });
    }
  }

  return (
    <section class="remove" aria-labelledby="delete-analysis-heading">
      <h2 id="delete-analysis-heading" class="sheet__title">
        {t.deleteHeading}
      </h2>
      <p class="note">{t.deleteIntro}</p>
      <Show
        when={step() === "confirm" || step() === "busy"}
        fallback={
          <button type="button" class="action" onClick={() => setStep("confirm")}>
            {t.deleteStart}
          </button>
        }
      >
        <p class="remove__sure">{t.deleteSure}</p>
        <div class="remove__actions">
          <button
            type="button"
            class="action action--fault"
            disabled={step() === "busy"}
            aria-busy={step() === "busy" ? "true" : "false"}
            onClick={() => void remove()}
          >
            {step() === "busy" ? t.deleting : t.deleteConfirm}
          </button>
          <button type="button" class="action" disabled={step() === "busy"} onClick={() => setStep("idle")}>
            {t.deleteCancel}
          </button>
        </div>
      </Show>
      <p class="summary summary--fault" role="alert">
        {(() => {
          const s = step();
          return typeof s === "object" ? s.failed : "";
        })()}
      </p>
    </section>
  );
}

function Failed(props: { retry: () => void }) {
  return (
    <>
      <p class="summary summary--fault" role="alert">
        {m.analysis.failed}
      </p>
      <button type="button" class="action" onClick={() => props.retry()}>
        {m.analysis.retry}
      </button>
    </>
  );
}

function Result(props: { a: AnalysisData }) {
  return (
    <Show when={props.a.status === "scored" && props.a} fallback={<Unscored a={props.a} />}>
      {(a) => <Scored a={a()} />}
    </Show>
  );
}

/**
 * A scored analysis as a page of the scorer's book. Signature motion: the
 * sheet inks in cell by cell, phase by phase, the fault marks last, then
 * the total is written. With reduced motion everything shows at once (the
 * global rule in styles.css stops the animation; nothing starts hidden).
 */
function Scored(props: { a: AnalysisData }) {
  // The shot's own rows and columns; a slice 5 analysis (fast bowling side-on) has none stored.
  const phases = (): readonly string[] => props.a.phase_names ?? PHASES;
  const metrics = (): readonly string[] => props.a.metric_names ?? METRICS;
  const batting = () => phases().includes("stance");
  const rows = createMemo(() => sheetRows(props.a.sheet ?? [], phases(), metrics()));
  const faults = () => props.a.faults ?? [];
  const coaching = useCoaching(() => props.a);
  const shotLine = () =>
    m.analysis.shotLine(
      props.a.shot?.name ?? "",
      m.analysis.views[props.a.view ?? ""] ?? "",
      (batting() ? m.analysis.batHands : m.analysis.hands)[props.a.handedness ?? ""] ?? "",
    );
  // Reading order is the phone's (owner's choice, 2026-12-01): the score,
  // then the one fix, then the sheet and the plate. On a laptop the grid
  // puts the sheet beside the score (styles.css .result--scored).
  return (
    <div class="result result--scored">
      <div class="result__shot">
        <TitleBlock
          label={shotLine()}
          cells={[
            { label: m.plates.tb.shot, value: props.a.shot?.name ?? "" },
            { label: m.plates.tb.view, value: m.analysis.views[props.a.view ?? ""] ?? "" },
            { label: batting() ? m.plates.tb.bat : m.plates.tb.arm, value: (batting() ? m.analysis.batHands : m.analysis.hands)[props.a.handedness ?? ""] ?? "" },
            { label: m.plates.tb.frames, value: String(props.a.frame_count) },
            { label: m.plates.tb.fps, value: m.analysis.fpsValue(props.a.fps) },
          ]}
        />
      </div>
      <div class="result__total">
        <div class="total total--box">
          <span class="total__label">{m.analysis.score}</span>
          <span class="total__value total__value--ink">
            {props.a.score}
            <span class="total__out"> {m.analysis.outOf}</span>
          </span>
        </div>
      </div>

      <div class="result__coach">
        <CoachNotes faults={faults()} state={coaching.state()} retry={coaching.retry} />
      </div>

      <div class="result__about">
        <Show when={props.a.closest}>
          {(c) => (
            <div class="closest">
              <h2 class="closest__name">
                {m.analysis.closest}: {c().player}
              </h2>
              <p class="note">{m.analysis.closestHow(c().cost)}</p>
            </div>
          )}
        </Show>
        <For each={props.a.excluded ?? []}>{(x) => <p class="note">{m.analysis.excluded(x.player, x.cost)}</p>}</For>
        <p class="note limits">{m.analysis.limits}</p>
      </div>

      <div class="result__sheet">
        <h2 class="sheet__title">{m.analysis.sheetTitle}</h2>
        <InkIn class="scroll-x" key={`analysis-${props.a.id}`} region={m.analysis.sheetTitle}>
          <table class="ruled scoresheet">
            <caption class="sr-only">{m.analysis.sheetCaption}</caption>
            <thead>
              <tr>
                <th scope="col">{m.analysis.phaseCol}</th>
                <For each={metrics()}>
                  {(metric) => (
                    <th scope="col">
                      {METRIC_NAMES[metric] ?? metric}
                      <Show when={isStride(metric)}>
                        <span class="scoresheet__unit">{m.analysis.strideUnit}</span>
                      </Show>
                    </th>
                  )}
                </For>
              </tr>
            </thead>
            <tbody>
              <For each={rows()}>
                {(row) => (
                  <tr>
                    <th scope="row">{PHASE_NAMES[row.phase] ?? row.phase}</th>
                    <For each={row.cells}>{(cell) => <SheetCell cell={cell} />}</For>
                  </tr>
                )}
              </For>
            </tbody>
          </table>
        </InkIn>
        <p class="scroll-cue">{m.analysis.swipe}</p>
        <ul class="legend">
          <li>
            <span class="mark mark--ok" aria-hidden="true">·</span> {m.analysis.legendFine}
          </li>
          <li>
            <span class="mark mark--fault" aria-hidden="true">✗</span> {m.analysis.legendFault}
          </li>
          <li>
            <span class="struck">123°</span> {m.analysis.legendUnseen}
          </li>
          <li>
            <span class="scoresheet__unused">–</span> {m.analysis.legendUnused}
          </li>
        </ul>
      </div>

      <div class="result__study">
        <Show when={props.a.plate && props.a.plate.length > 0 && props.a.plate}>
          {(plate) => (
            <section class="study" aria-labelledby="study-heading">
              <h2 id="study-heading" class="sheet__title sheet__title--next">
                {m.plates.stripTitle}
              </h2>
              <PhaseStrip
                phases={plate().map((p) => ({ ...p, frame: props.a.phases?.[p.phase] }))}
                faults={stripFaults(faults())}
                view={props.a.view}
                label={m.plates.stripTitle}
                athlete={m.analysis.plateYou}
                pro={props.a.closest?.player ?? ""}
              />
              <Show when={props.a.phases}>
                {(ph) => (
                  <Timeline
                    phases={ph()}
                    frameCount={props.a.frame_count}
                    order={phases()}
                    faulty={new Set(faults().map((f) => f.phase))}
                  />
                )}
              </Show>
            </section>
          )}
        </Show>
      </div>

      <div class="result__plate">
        <Show when={props.a.plate && props.a.plate.length > 0 && props.a.plate}>
          {(plate) => <OverlayPlate plate={plate()} player={props.a.closest?.player ?? ""} />}
        </Show>
      </div>

      <div class="result__frames">
        <KeyFrames a={props.a} />
      </div>
    </div>
  );
}

function SheetCell(props: { cell: Cell }) {
  const c = () => props.cell;
  return (
    <Switch>
      <Match when={c().kind === "unused"}>
        <td class="scoresheet__unused" aria-label={m.analysis.legendUnused}>
          –
        </td>
      </Match>
      <Match when={true}>
        <td class={`scoresheet__cell scoresheet__cell--${c().kind}`} style={{ "--i": c().order }}>
          <span class="scoresheet__value">
            <Switch>
              <Match when={c().kind === "fault"}>
                <span class="mark mark--fault" aria-label="fault">
                  ✗
                </span>
              </Match>
              <Match when={c().kind === "fine"}>
                <span class="mark mark--ok" aria-hidden="true">
                  ·
                </span>
              </Match>
            </Switch>
            <span class={c().kind === "unseen" ? "struck" : undefined}>{c().text}</span>
          </span>
          <span class="scoresheet__range">{c().range}</span>
        </td>
      </Match>
    </Switch>
  );
}

/** The athlete in ink over the closest pro in grey, one phase at a time. */
function OverlayPlate(props: { plate: PlatePhase[]; player: string }) {
  // The last phase first: release for a bowler, contact for a batter.
  const [phase, setPhase] = createSignal(props.plate[props.plate.length - 1]?.phase ?? "release");
  const [canvas, setCanvas] = createSignal<HTMLCanvasElement>();
  const shown = () => props.plate.find((p) => p.phase === phase()) ?? props.plate[props.plate.length - 1];
  createEffect(
    () => ({ c: canvas(), p: shown() }),
    ({ c, p }) => {
      const ctx = c?.getContext("2d");
      if (!c || !ctx || !p) return;
      c.width = 600;
      c.height = 720;
      const s = getComputedStyle(c);
      drawOverlay(ctx, p.athlete, p.pro, {
        athlete: s.getPropertyValue("--ink").trim() || "#1c2430",
        pro: s.getPropertyValue("--plate-pro").trim() || "#b9c2ca",
        paper: s.getPropertyValue("--paper").trim() || "#fbfbf8",
      });
    },
  );
  return (
    <figure class="plate-figure">
      <figcaption class="sheet__title">{m.analysis.plateTitle}</figcaption>
      <div class="phase-tabs" role="radiogroup" aria-label={m.analysis.platePhase}>
        <For each={props.plate}>
          {(p) => (
            <label class="phase-tab">
              <input
                type="radio"
                name="plate-phase"
                value={p.phase}
                checked={phase() === p.phase}
                onChange={() => setPhase(p.phase)}
              />
              {PHASE_NAMES[p.phase]}
            </label>
          )}
        </For>
      </div>
      <div class="plate plate--overlay">
        <canvas ref={setCanvas} role="img" aria-label={m.analysis.plateAlt(PHASE_NAMES[shown()?.phase ?? ""] ?? "", props.player)} />
      </div>
      <p class="plate__legend">
        <span class="swatch swatch--you" aria-hidden="true" /> {m.analysis.plateYou}
        <span class="swatch swatch--pro" aria-hidden="true" /> {props.player}
      </p>
    </figure>
  );
}

/** A saved analysis with no score: the shot + view is gated off, or it predates scoring. */
function Unscored(props: { a: AnalysisData }) {
  const seq = () => props.a.pose_sequence;
  const why = () =>
    props.a.shot
      ? m.analysis.notScored(props.a.shot.name, m.analysis.views[props.a.view ?? ""] ?? "")
      : m.analysis.beforeScoring;
  return (
    <div class="result">
      <div class="result__left">
        <div class="total">
          <span class="total__label">{m.analysis.score}</span>
          <span class="total__value" aria-label={why()}>
            —
          </span>
          <p class="note">{why()}</p>
        </div>
        <Plate
          seq={props.a.pose_sequence}
          start={props.a.key_frames[0]?.frame_index ?? Math.floor(props.a.pose_sequence.frames.length / 2)}
          caption={m.analysis.plate}
        />
      </div>

      <div class="result__right">
        <h2 class="sheet__title">{m.analysis.sheet}</h2>
        <table class="ruled">
          <tbody>
            <tr>
              <th scope="row">{m.analysis.frames}</th>
              <td class="num">{props.a.frame_count}</td>
            </tr>
            <tr>
              <th scope="row">{m.analysis.fps}</th>
              <td class="num">{m.analysis.fpsValue(props.a.fps)}</td>
            </tr>
            <tr>
              <th scope="row">{m.analysis.length}</th>
              <td class="num">{m.analysis.seconds(props.a.duration_s)}</td>
            </tr>
            <tr>
              <th scope="row">{m.analysis.size}</th>
              <td class="num">{m.analysis.sizeValue(seq().width, seq().height)}</td>
            </tr>
            <tr>
              <th scope="row">{m.analysis.saved}</th>
              <td class="num">
                <time datetime={props.a.created_at}>{new Date(props.a.created_at).toLocaleString("en-GB")}</time>
              </td>
            </tr>
          </tbody>
        </table>
        <KeyFrames a={props.a} />
      </div>
    </div>
  );
}

function KeyFrames(props: { a: AnalysisData }) {
  return (
    <>
      <h2 class="sheet__title sheet__title--next">{m.analysis.keyFrames}</h2>
      <Show when={props.a.key_frames_on} fallback={<p class="note">{m.analysis.keyFramesOff}</p>}>
        <ol class="stills">
          <For each={props.a.key_frames}>{(k) => <Still k={k} fps={props.a.fps} />}</For>
        </ol>
        <p class="note">{props.a.status === "scored" ? m.analysis.keyFramesPhases : m.analysis.keyFramesHow}</p>
      </Show>
    </>
  );
}

function Still(props: { k: KeyFrame; fps: number }) {
  const caption = () =>
    props.k.phase
      ? m.analysis.keyFramePhaseCaption(PHASE_NAMES[props.k.phase] ?? props.k.phase, props.k.frame_index + 1)
      : m.analysis.keyFrameCaption(props.k.frame_index + 1, seconds(props.k.frame_index, props.fps));
  return (
    <li class="still">
      <Switch>
        <Match when={props.k.url}>
          {(url) => <Picture src={url()} alt={m.analysis.keyFrameAlt(props.k.frame_index + 1)} lazy />}
        </Match>
        <Match when={props.k.state === "rejected"}>
          <p class="still__empty struck">{m.analysis.keyFrameRejected}</p>
        </Match>
        <Match when={true}>
          <p class="still__empty struck">{m.analysis.keyFramePending}</p>
        </Match>
      </Switch>
      <span class="still__caption">{caption()}</span>
    </li>
  );
}
