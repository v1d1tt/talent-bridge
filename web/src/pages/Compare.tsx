import { useSearchParams } from "@solidjs/router";
import { createMemo, createSignal, Errored, For, Loading, Match, Show, Switch } from "solid-js";
import { AnalysisError } from "../analyses";
import { comparePhases, dayAndTime, getComparison, signed, type CompareCell, type Comparison } from "../history";
import { messages as m } from "../messages";
import { AthletesOnly } from "./History";
import { format, METRIC_NAMES, PHASE_NAMES, range, type Mark } from "../result/sheet";

const t = m.compare;

/** /history/compare?a=&b=: two sessions of one shot and view, side by side, older first. */
export function Compare() {
  return (
    <section aria-labelledby="compare-heading">
      <h1 id="compare-heading" class="page__title">
        {t.heading}
      </h1>
      <p>
        <a href="/history">{t.back}</a>
      </p>
      <AthletesOnly>
        <Loaded />
      </AthletesOnly>
    </section>
  );
}

function Loaded() {
  const [search] = useSearchParams<{ a?: string; b?: string }>();
  const [attempt, setAttempt] = createSignal(0);
  const cmp = createMemo(() => {
    attempt();
    return getComparison(search.a ?? "", search.b ?? "");
  });
  return (
    <Errored
        fallback={(err, reset) => {
          const e = err();
          const status = e instanceof AnalysisError ? e.status : 0;
          return (
            <Switch
              fallback={
                <>
                  <p class="summary summary--fault" role="alert">
                    {t.failed}
                  </p>
                  <button type="button" class="action" onClick={() => (setAttempt((n) => n + 1), reset())}>
                    {m.history.retry}
                  </button>
                </>
              }
            >
              <Match when={status === 404}>
                <p class="intro">{t.notFound}</p>
              </Match>
              <Match when={status === 401}>
                <p class="intro">
                  {m.history.signedOut} <a href="/signin">{m.nav.signIn}</a>
                </p>
              </Match>
              <Match when={(status === 400 || status === 422) && e instanceof AnalysisError && e.reason}>
                {(reason) => <p class="intro">{reason()}</p>}
              </Match>
            </Switch>
          );
        }}
      >
        <Loading fallback={<p class="summary" role="status">{t.loading}</p>}>
          <Sheets c={cmp()} />
        </Loading>
      </Errored>
  );
}

function Sheets(props: { c: Comparison }) {
  const view = () => m.history.views[props.c.view] ?? props.c.view;
  return (
    <>
      <p class="result__shot">{t.shotLine(props.c.shot.name, view())}</p>
      <div class="compare-head">
        <Side label={t.earlier} side={props.c.a} />
        <Side label={t.later} side={props.c.b} />
        <p class="compare-head__delta">{t.scoreChange(props.c.score_delta > 0 ? `+${props.c.score_delta}` : props.c.score_delta < 0 ? `−${-props.c.score_delta}` : "0")}</p>
      </div>
      <For each={comparePhases(props.c.cells)}>
        {(phase) => (
          <div class="scroll-x" tabindex="0" role="region" aria-label={PHASE_NAMES[phase.phase] ?? phase.phase}>
            <table class="ruled compare">
              <caption class="compare__phase">{PHASE_NAMES[phase.phase] ?? phase.phase}</caption>
              <thead>
                <tr>
                  <th scope="col">{t.metricCol}</th>
                  <th scope="col">{t.earlier}</th>
                  <th scope="col">{t.later}</th>
                  <th scope="col">{t.changeCol}</th>
                </tr>
              </thead>
              <tbody>
                <For each={phase.cells}>{(cell) => <Row cell={cell} />}</For>
              </tbody>
            </table>
          </div>
        )}
      </For>
      <p class="note">{t.how}</p>
    </>
  );
}

function Side(props: { label: string; side: Comparison["a"] }) {
  return (
    <div class="compare-head__side">
      <span class="total__label">{props.label}</span>
      <a href={`/analyses/${props.side.id}`}>{dayAndTime(props.side.created_at)}</a>
      <span class="compare-head__score">
        {props.side.score}
        <span class="total__out"> {m.analysis.outOf}</span>
      </span>
      <span class="note">{t.closest(props.side.closest)}</span>
    </div>
  );
}

function Row(props: { cell: CompareCell }) {
  const c = () => props.cell;
  return (
    <tr>
      <th scope="row">{METRIC_NAMES[c().metric] ?? c().metric}</th>
      <Value metric={c().metric} mark={c().a} />
      <Value metric={c().metric} mark={c().b} />
      <td class="compare__change">
        <Show when={c().delta !== null} fallback="–">
          <strong>{signed(c().metric, c().delta ?? 0)}</strong>{" "}
          <span class="note">{c().change ? t[c().change ?? "same"] : t.noRange}</span>
        </Show>
      </td>
    </tr>
  );
}

function Value(props: { metric: string; mark: Mark | null }) {
  return (
    <td>
      <Switch>
        <Match when={!props.mark}>
          <span class="note">{t.notRead}</span>
        </Match>
        <Match when={props.mark && !props.mark.seen}>
          <span class="struck">{t.notSeen}</span>
        </Match>
        <Match when={props.mark}>
          {(mk) => (
            <>
              <span class="scoresheet__value">
                <Switch>
                  <Match when={mk().fault}>
                    <span class="mark mark--fault" aria-label="fault">
                      ✗
                    </span>
                  </Match>
                  <Match when={mk().ranged}>
                    <span class="mark mark--ok" aria-hidden="true">
                      ·
                    </span>
                  </Match>
                </Switch>
                <span>{format(props.metric, mk().value)}</span>
              </span>
              <span class="scoresheet__range">{mk().ranged ? range(props.metric, mk().lo, mk().hi) : m.history.noProRange}</span>
            </>
          )}
        </Match>
      </Switch>
    </td>
  );
}
