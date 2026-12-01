import { useSearchParams } from "@solidjs/router";
import type { JSX } from "@solidjs/web";
import { createMemo, createSignal, Errored, For, Loading, Match, Show, Switch } from "solid-js";
import { AnalysisError } from "../analyses";
import {
  byView,
  dayAndTime,
  getSessions,
  getShotIndex,
  getTrend,
  pick,
  type HistorySession,
  type ShotIndex,
  type ShotSummary,
  type TrendPoint,
} from "../history";
import { EmptyPlate } from "../plate/Plates";
import { messages as m } from "../messages";
import { METRIC_NAMES, PHASE_NAMES } from "../result/sheet";
import { useSession } from "../session";
import { TrendChart } from "../trend/TrendChart";

const t = m.history;

/**
 * /history: the earlier pages of the book. One ruled row per session, the
 * score trend of each shot as a plain ink line, and a pick of two sessions
 * to compare. ?shot= picks the shot; without it, the most recent shot.
 */
export function History() {
  return (
    <section aria-labelledby="history-heading">
      <h1 id="history-heading" class="page__title">
        {t.heading}
      </h1>
      <AthletesOnly>
        <Index />
      </AthletesOnly>
    </section>
  );
}

/**
 * Shows its children only to a signed-in athlete; everyone else gets a plain
 * reason, and no history request is made (so no 401 or 403 in the console).
 */
export function AthletesOnly(props: { children: JSX.Element }) {
  const session = useSession();
  return (
    <Loading fallback={<p class="summary" role="status" />}>
      <Show
        when={session.me()}
        fallback={
          <p class="intro">
            {t.signedOut} <a href="/signin">{m.nav.signIn}</a>
          </p>
        }
      >
        {(me) => (
          <Show when={me().user.role === "athlete"} fallback={<p class="intro">{t.athletesOnly}</p>}>
            {props.children}
          </Show>
        )}
      </Show>
    </Loading>
  );
}

function Index() {
  const [attempt, setAttempt] = createSignal(0);
  const index = createMemo(() => {
    attempt();
    return getShotIndex();
  });
  return (
    <Errored fallback={(err, reset) => <LoadFailed err={err()} retry={() => (setAttempt((n) => n + 1), reset())} />}>
      <Loading fallback={<p class="summary" role="status">{t.loading}</p>}>
        <Book index={index()} />
      </Loading>
    </Errored>
  );
}

function LoadFailed(props: { err: unknown; retry: () => void }) {
  const status = () => (props.err instanceof AnalysisError ? props.err.status : 0);
  return (
    <Switch
      fallback={
        <>
          <p class="summary summary--fault" role="alert">
            {t.failed}
          </p>
          <button type="button" class="action" onClick={() => props.retry()}>
            {t.retry}
          </button>
        </>
      }
    >
      <Match when={status() === 401}>
        <p class="intro">
          {t.signedOut} <a href="/signin">{m.nav.signIn}</a>
        </p>
      </Match>
      <Match when={status() === 404}>
        <p class="intro">{t.unknownShot}</p>
      </Match>
      <Match when={status() === 403}>
        <p class="intro">{t.athletesOnly}</p>
      </Match>
    </Switch>
  );
}

function Book(props: { index: ShotIndex }) {
  const [search] = useSearchParams<{ shot?: string }>();
  const shot = (): ShotSummary | undefined => props.index.shots.find((s) => s.code === search.shot) ?? props.index.shots[0];
  return (
    <>
      <Show when={shot()} fallback={<FirstInnings />}>
        {(s) => (
          <>
            <Show when={props.index.shots.length > 1}>
              <nav class="tabs" aria-label={t.shotsLabel}>
                <For each={props.index.shots}>
                  {(x) => (
                    <a class="tabs__tab" href={`/history?shot=${encodeURIComponent(x.code)}`} aria-current={x.code === s().code ? "page" : undefined}>
                      {x.name}
                    </a>
                  )}
                </For>
              </nav>
            </Show>
            <ShotPage shot={s()} />
          </>
        )}
      </Show>
      <Show when={props.index.unfiled > 0}>
        <p class="note">{t.unfiled(props.index.unfiled)}</p>
      </Show>
    </>
  );
}

/** The empty book: a new athlete's first page. */
function FirstInnings() {
  return (
    <div class="first-innings">
      <EmptyPlate>
        <h2 class="sheet__title">{t.firstInnings}</h2>
        <p>{t.empty}</p>
        <p>
          <a class="action action--link" href="/analyses/new">
            {t.startFirst}
          </a>
        </p>
      </EmptyPlate>
    </div>
  );
}

function ShotPage(props: { shot: ShotSummary }) {
  const trend = createMemo(() => getTrend(props.shot.code));
  return (
    <div class="history-book">
      <section class="history-trend" aria-labelledby="trend-heading">
        <h2 id="trend-heading" class="sheet__title">
          {t.trendTitle(props.shot.name)}
        </h2>
        <Errored fallback={(_, reset) => <LoadFailed err={null} retry={reset} />}>
          <Loading fallback={<p class="summary" role="status">{t.loading}</p>}>
            <Show when={trend().points.length > 0} fallback={<p class="note">{t.trendNone}</p>}>
              <For each={byView(trend().points)}>
                {(g) => <ViewTrend shot={props.shot.name} view={g.view} points={g.points} many={byView(trend().points).length > 1} />}
              </For>
              <Show when={trend().capped}>
                <p class="note">{t.trendCapped(trend().points.length)}</p>
              </Show>
            </Show>
          </Loading>
        </Errored>
      </section>
      <Sessions shot={props.shot} />
    </div>
  );
}

function ViewTrend(props: { shot: string; view: string; points: TrendPoint[]; many: boolean }) {
  const view = () => t.views[props.view] ?? props.view;
  return (
    <figure class="trend-figure">
      <Show when={props.many}>
        <figcaption class="trend-figure__view">{t.trendView(view())}</figcaption>
      </Show>
      <TrendChart points={props.points} label={t.tableCaption(props.shot, view())} />
      <Show when={props.points.length === 1}>
        <p class="note">{t.trendOne}</p>
      </Show>
      <details class="trend-table">
        <summary>{t.tableSummary}</summary>
        <table class="ruled">
          <caption class="sr-only">{t.tableCaption(props.shot, view())}</caption>
          <thead>
            <tr>
              <th scope="col">{t.sessionCol}</th>
              <th scope="col">{t.dateCol}</th>
              <th scope="col" class="num">
                {t.scoreCol}
              </th>
            </tr>
          </thead>
          <tbody>
            <For each={props.points}>
              {(p, i) => (
                <tr>
                  <th scope="row">{i() + 1}</th>
                  <td>
                    <a href={`/analyses/${p.id}`}>{dayAndTime(p.created_at)}</a>
                  </td>
                  <td class="num">{p.score}</td>
                </tr>
              )}
            </For>
          </tbody>
        </table>
      </details>
    </figure>
  );
}

/** The ruled rows: the first page, then older pages on request. */
function Sessions(props: { shot: ShotSummary }) {
  const first = createMemo(() => getSessions(props.shot.code));
  // Older pages, kept per shot: a new shot starts again from its first page.
  const [older, setOlder] = createSignal<{ shot: string; rows: HistorySession[]; next: string | null } | undefined>();
  const [loadingOlder, setLoadingOlder] = createSignal(false);
  const [olderFailed, setOlderFailed] = createSignal(false);
  const [picked, setPicked] = createSignal<string[]>([]);

  const extra = () => {
    const o = older();
    return o && o.shot === props.shot.code ? o : undefined;
  };
  const rows = () => [...first().sessions, ...(extra()?.rows ?? [])];
  const next = () => {
    const o = extra();
    return o ? o.next : first().next;
  };

  async function loadOlder() {
    const cursor = next();
    if (!cursor) return;
    setLoadingOlder(true);
    setOlderFailed(false);
    try {
      const page = await getSessions(props.shot.code, cursor);
      setOlder({ shot: props.shot.code, rows: [...(extra()?.rows ?? []), ...page.sessions], next: page.next });
    } catch {
      setOlderFailed(true);
    } finally {
      setLoadingOlder(false);
    }
  }

  const compareHref = () => {
    const [a, b] = picked();
    return a && b ? `/history/compare?${new URLSearchParams({ a, b })}` : undefined;
  };

  return (
    <section class="history-sessions" aria-labelledby="sessions-heading">
      <h2 id="sessions-heading" class="sheet__title">
        {t.sessionsTitle}
      </h2>
      <Errored fallback={(_, reset) => <LoadFailed err={null} retry={reset} />}>
        <Loading fallback={<p class="summary" role="status">{t.loading}</p>}>
          <div class="scroll-x" tabindex="0" role="region" aria-label={t.sessionsCaption(props.shot.name)}>
            <table class="ruled sessions">
              <caption class="sr-only">{t.sessionsCaption(props.shot.name)}</caption>
              <thead>
                <tr>
                  <th scope="col">{t.dateCol}</th>
                  <th scope="col">{t.viewCol}</th>
                  <th scope="col" class="num">
                    {t.scoreCol}
                  </th>
                  <th scope="col">{t.closestCol}</th>
                  <th scope="col">{t.faultCol}</th>
                  <th scope="col">{t.compareCol}</th>
                </tr>
              </thead>
              <tbody>
                <For each={rows()}>
                  {(s) => (
                    <SessionRow
                      s={s}
                      picked={picked().includes(s.id)}
                      onPick={() => {
                        setPicked((p) => pick(p, s.id));
                      }}
                    />
                  )}
                </For>
              </tbody>
            </table>
          </div>
          <div class="sessions__actions">
            <Show when={compareHref()} fallback={<p class="note">{t.compareHint}</p>}>
              {(href) => (
                <a class="action action--link" href={href()}>
                  {t.compareGo}
                </a>
              )}
            </Show>
            <Show when={next()}>
              <button type="button" class="action" aria-busy={loadingOlder() ? "true" : "false"} disabled={loadingOlder()} onClick={() => void loadOlder()}>
                {loadingOlder() ? t.loadingOlder : t.older}
              </button>
            </Show>
          </div>
          <Show when={olderFailed()}>
            <p class="summary summary--fault" role="alert">
              {t.olderFailed}
            </p>
          </Show>
        </Loading>
      </Errored>
    </section>
  );
}

function SessionRow(props: { s: HistorySession; picked: boolean; onPick: () => void }) {
  const s = () => props.s;
  const fault = () => s().top_fault;
  return (
    <tr>
      <th scope="row">
        <a href={`/analyses/${s().id}`}>{dayAndTime(s().created_at)}</a>
      </th>
      <td>{s().view ? (t.views[s().view ?? ""] ?? s().view) : "–"}</td>
      <td class="num">
        <Show when={s().score !== null} fallback={<span class="note">{t.noScore}</span>}>
          <strong class="sessions__score">{s().score}</strong>
        </Show>
      </td>
      <td>{s().closest?.player ?? "–"}</td>
      <td>
        <Switch fallback="–">
          <Match when={fault()}>
            {(f) => (
              <>
                <span class="mark mark--fault" aria-label="fault">
                  ✗
                </span>
                {t.faultAt(METRIC_NAMES[f().metric] ?? f().metric, (PHASE_NAMES[f().phase] ?? f().phase).toLowerCase())}
                {t.more(s().fault_count - 1)}
              </>
            )}
          </Match>
          <Match when={s().status === "scored"}>
            <span class="mark mark--ok" aria-hidden="true">
              ·
            </span>
            {t.noFaults}
          </Match>
        </Switch>
      </td>
      <td>
        <Show when={s().status === "scored"}>
          <input
            type="checkbox"
            class="sessions__pick"
            checked={props.picked}
            aria-label={t.pickToCompare(dayAndTime(s().created_at))}
            onChange={() => props.onPick()}
          />
        </Show>
      </td>
    </tr>
  );
}
