import { useNavigate, useSearchParams } from "@solidjs/router";
import type { JSX } from "@solidjs/web";
import {
  createMemo,
  createSignal,
  Errored,
  For,
  Loading,
  Match,
  Show,
  Switch,
} from "solid-js";
import { getShots, type Shot } from "../analyses";
import type { Me } from "../me";
import { EmptyPlate } from "../plate/Plates";
import { messages as m } from "../messages";
import { ReportForm, ReportToggle } from "../report/ReportForm";
import {
  FILTER_KEYS,
  getScouting,
  ScoutingError,
  scoutingQuery,
  sendRequest,
  type Filters,
  type ScoutingPage,
  type ScoutingRow,
} from "../scouting";
import { useSession } from "../session";

const t = m.scouting;
const FRAMES_SHOWN = 3;
const MAX_MESSAGE = 500;

/**
 * /scouting: the coach's scorecard summary (docs/design/ui-direction.md).
 * One ruled row per athlete, the filters as the header row, best score
 * first. A contact request is written inline, under the athlete's row.
 */
export function Scouting() {
  return (
    <section class="scouting" aria-labelledby="scouting-heading">
      <h1 id="scouting-heading" class="page__title">
        {t.heading}
      </h1>
      <CoachOnly>{(me) => <ScoutingBook me={me} />}</CoachOnly>
    </section>
  );
}

/** Shows its children only to a coach; nobody else makes a list request. */
function CoachOnly(props: { children: (me: Me) => JSX.Element }) {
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
          <Show
            when={me().user.role === "coach"}
            fallback={<p class="intro">{t.coachesOnly}</p>}
          >
            {props.children(me())}
          </Show>
        )}
      </Show>
    </Loading>
  );
}

function ScoutingBook(props: { me: Me }) {
  const [search] = useSearchParams<Filters>();
  const filters = (): Filters => ({
    shot: search.shot ?? "",
    min: search.min ?? "",
    max: search.max ?? "",
    region: search.region ?? "",
    age_band: search.age_band ?? "",
  });
  const [attempt, setAttempt] = createSignal(0);
  const first = createMemo(() => {
    attempt();
    return getScouting(filters());
  });
  const shots = createMemo(() => getShots().catch(() => [] as Shot[]));

  return (
    <>
      <p class="intro scouting__intro">
        {t.intro} <a href="/requests">{t.sentLink}</a>
      </p>
      <Errored
        fallback={(err, reset) => (
          <LoadFailed
            err={err()}
            retry={() => (setAttempt((n) => n + 1), reset())}
          />
        )}
      >
        <Loading
          fallback={
            <p class="summary" role="status">
              {t.loading}
            </p>
          }
        >
          <List
            me={props.me}
            filters={filters()}
            first={first()}
            shots={shots()}
          />
        </Loading>
      </Errored>
    </>
  );
}

function LoadFailed(props: { err: unknown; retry: () => void }) {
  const err = () =>
    props.err instanceof ScoutingError ? props.err : undefined;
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
      <Match when={err()?.status === 422 || err()?.status === 400}>
        <p class="summary summary--fault" role="alert">
          {t.badFilter(err()?.reason ?? "")}
        </p>
        <a class="action action--link" href="/scouting">
          {t.clear}
        </a>
      </Match>
      <Match when={err()?.status === 401}>
        <p class="intro">
          {t.signedOut} <a href="/signin">{m.nav.signIn}</a>
        </p>
      </Match>
      <Match when={err()?.status === 403}>
        <p class="intro">{t.coachesOnly}</p>
      </Match>
    </Switch>
  );
}

function List(props: {
  me: Me;
  filters: Filters;
  first: ScoutingPage;
  shots: Shot[];
}) {
  // Later pages, kept for the filters they were loaded with.
  const [more, setMore] = createSignal<
    { key: string; rows: ScoutingRow[]; next: string | null } | undefined
  >();
  const [loadingMore, setLoadingMore] = createSignal(false);
  const [moreFailed, setMoreFailed] = createSignal(false);
  const [open, setOpen] = createSignal<string | undefined>(); // the athlete whose request form is open
  const [sent, setSent] = createSignal<string[]>([]); // athletes asked from this page

  const key = () => scoutingQuery(props.filters);
  const extra = () => {
    const x = more();
    return x && x.key === key() ? x : undefined;
  };
  const rows = () => [...props.first.athletes, ...(extra()?.rows ?? [])];
  const next = () => {
    const x = extra();
    return x ? x.next : props.first.next;
  };
  const filtered = () => FILTER_KEYS.some((k) => props.filters[k] !== "");

  async function loadMore() {
    const cursor = next();
    if (!cursor) return;
    setLoadingMore(true);
    setMoreFailed(false);
    try {
      const page = await getScouting(props.filters, cursor);
      setMore({
        key: key(),
        rows: [...(extra()?.rows ?? []), ...page.athletes],
        next: page.next,
      });
    } catch {
      setMoreFailed(true);
    } finally {
      setLoadingMore(false);
    }
  }

  return (
    <>
      <FilterRow
        filters={props.filters}
        shots={props.shots}
        options={props.first.options}
      />
      <Show
        when={rows().length > 0}
        fallback={
          <EmptyPlate title={filtered() ? t.empty : t.emptyAll} />
        }
      >
        <div class="scroll-x" tabindex="0" role="region" aria-label={t.caption}>
          <table class="ruled scorecard">
            <caption class="sr-only">{t.caption}</caption>
            <thead>
              <tr>
                <th scope="col">{t.athleteCol}</th>
                <th scope="col">{t.ageCol}</th>
                <th scope="col">{t.regionCol}</th>
                <th scope="col" class="num">
                  {t.bestCol}
                </th>
                <th scope="col">{t.shotsCol}</th>
                <th scope="col">{t.framesCol}</th>
                <th scope="col">
                  <span class="sr-only">{t.contactCol}</span>
                </th>
              </tr>
            </thead>
            <For each={rows()}>
              {(r) => (
                <AthleteRows
                  row={r}
                  me={props.me}
                  open={open() === r.athlete.athlete_id}
                  sent={sent().includes(r.athlete.athlete_id)}
                  onOpen={() => setOpen(r.athlete.athlete_id)}
                  onClose={() => setOpen(undefined)}
                  onSent={() => setSent((s) => [...s, r.athlete.athlete_id])}
                />
              )}
            </For>
          </table>
        </div>
      </Show>
      <Show when={next()}>
        <button
          type="button"
          class="action"
          aria-busy={loadingMore() ? "true" : "false"}
          disabled={loadingMore()}
          onClick={() => void loadMore()}
        >
          {loadingMore() ? t.loadingMore : t.more}
        </button>
      </Show>
      <Show when={moreFailed()}>
        <p class="summary summary--fault" role="alert">
          {t.moreFailed}
        </p>
      </Show>
    </>
  );
}

/** The filters as the header row of the book. Applying them changes the address. */
function FilterRow(props: {
  filters: Filters;
  shots: Shot[];
  options: ScoutingPage["options"];
}) {
  const navigate = useNavigate();
  function apply(e: SubmitEvent) {
    e.preventDefault();
    const data = new FormData(e.currentTarget as HTMLFormElement);
    const f: Partial<Filters> = {};
    for (const k of FILTER_KEYS) f[k] = String(data.get(k) ?? "");
    const q = scoutingQuery(f);
    navigate(q ? `/scouting?${q}` : "/scouting");
  }
  return (
    <form class="filters" aria-label={t.filtersLabel} onSubmit={apply}>
      <label class="filters__field">
        <span class="filters__label">{t.shot}</span>
        <select name="shot">
          <option value="">{t.anyShot}</option>
          <For each={props.shots}>
            {(s) => (
              <option value={s.code} selected={s.code === props.filters.shot}>
                {s.name}
              </option>
            )}
          </For>
        </select>
      </label>
      <div
        class="filters__field filters__range"
        role="group"
        aria-label={`${t.minScore} ${t.maxScore}`}
      >
        <label>
          <span class="filters__label">{t.minScore}</span>
          <input
            name="min"
            type="number"
            inputmode="numeric"
            min="0"
            max="100"
            step="1"
            value={props.filters.min}
            placeholder="0"
          />
        </label>
        <label>
          <span class="filters__label">{t.maxScore}</span>
          <input
            name="max"
            type="number"
            inputmode="numeric"
            min="0"
            max="100"
            step="1"
            value={props.filters.max}
            placeholder="100"
          />
        </label>
      </div>
      <label class="filters__field">
        <span class="filters__label">{t.region}</span>
        <select name="region">
          <option value="">{t.anyRegion}</option>
          <For each={props.options.regions}>
            {(x) => (
              <option value={x.code} selected={x.code === props.filters.region}>
                {x.name}
              </option>
            )}
          </For>
        </select>
      </label>
      <label class="filters__field">
        <span class="filters__label">{t.ageBand}</span>
        <select name="age_band">
          <option value="">{t.anyAge}</option>
          <For each={props.options.age_bands}>
            {(x) => (
              <option
                value={x.code}
                selected={x.code === props.filters.age_band}
              >
                {x.name}
              </option>
            )}
          </For>
        </select>
      </label>
      <div class="filters__actions">
        <button type="submit" class="action action--primary">
          {t.apply}
        </button>
        <Show when={FILTER_KEYS.some((k) => props.filters[k] !== "")}>
          <a class="filters__clear" href="/scouting">
            {t.clear}
          </a>
        </Show>
      </div>
    </form>
  );
}

/** One athlete: the ruled row, and under it the request form when open. */
function AthleteRows(props: {
  row: ScoutingRow;
  me: Me;
  open: boolean;
  sent: boolean;
  onOpen: () => void;
  onClose: () => void;
  onSent: () => void;
}) {
  const a = () => props.row.athlete;
  const frames = () => a().key_frames.slice(0, FRAMES_SHOWN);
  const formId = () => `request-${a().athlete_id}`;
  const reportId = () => `report-${a().athlete_id}`;
  const [reporting, setReporting] = createSignal(false);
  const [reported, setReported] = createSignal(false);
  return (
    <tbody
      class={{
        scorecard__athlete: true,
        "scorecard__athlete--open": props.open,
      }}
    >
      <tr>
        <th scope="row">
          <span class="scorecard__name">{a().display_name}</span>
          <Show when={a().handedness}>
            {(h) => <span class="scorecard__hand">{t.hands[h()] ?? h()}</span>}
          </Show>
        </th>
        <td data-label={t.ageCol}>{a().age_band?.name ?? "–"}</td>
        <td data-label={t.regionCol}>{a().region?.name ?? "–"}</td>
        <td class="num" data-label={t.bestCol}>
          <Show
            when={props.row.best_score !== null}
            fallback={<span class="note">{t.noScore}</span>}
          >
            <strong class="scorecard__best">{props.row.best_score}</strong>
          </Show>
        </td>
        <td data-label={t.shotsCol}>
          <Show when={props.row.shots.length > 0} fallback={t.noShots}>
            <ul class="scorecard__shots">
              <For each={props.row.shots}>
                {(s) => (
                  <li>
                    {s.name} <span class="scorecard__shot-best">{s.best}</span>
                  </li>
                )}
              </For>
            </ul>
          </Show>
        </td>
        <td data-label={t.framesCol}>
          <Show when={frames().length > 0} fallback="–">
            <span class="scorecard__frames">
              <For each={frames()}>
                {(f, i) => (
                  <img
                    class="scorecard__frame"
                    src={f.url}
                    alt={t.frameAlt(a().display_name, i() + 1)}
                    loading="lazy"
                    decoding="async"
                  />
                )}
              </For>
              <Show when={a().key_frames.length > FRAMES_SHOWN}>
                <span class="note">
                  {t.moreFrames(a().key_frames.length - FRAMES_SHOWN)}
                </span>
              </Show>
            </span>
          </Show>
        </td>
        <td class="scorecard__contact">
          <Switch>
            <Match when={props.sent}>
              <span class="scorecard__sent">
                <span class="mark mark--ok" aria-hidden="true">
                  ·
                </span>
                {t.requested}
              </span>
            </Match>
            <Match when={!props.open}>
              <button
                type="button"
                class="action"
                aria-expanded="false"
                aria-controls={formId()}
                onClick={() => props.onOpen()}
              >
                {t.request}
              </button>
            </Match>
          </Switch>
          <ReportToggle
            formId={reportId()}
            open={reporting()}
            sent={reported()}
            onOpen={() => setReporting(true)}
          />
        </td>
      </tr>
      <Show when={props.open && !props.sent}>
        <tr class="scorecard__form-row">
          <td colspan="7">
            <RequestForm
              id={formId()}
              row={props.row}
              me={props.me}
              onClose={props.onClose}
              onSent={props.onSent}
            />
          </td>
        </tr>
      </Show>
      <Show when={reporting() && !reported()}>
        <tr class="scorecard__form-row">
          <td colspan="7">
            <ReportForm
              formId={reportId()}
              kind="profile"
              id={a().athlete_id}
              name={a().display_name}
              csrf={props.me.csrf_token}
              onClose={() => setReporting(false)}
              onSent={() => setReported(true)}
            />
          </td>
        </tr>
      </Show>
    </tbody>
  );
}

function RequestForm(props: {
  id: string;
  row: ScoutingRow;
  me: Me;
  onClose: () => void;
  onSent: () => void;
}) {
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");
  const [length, setLength] = createSignal(0);
  const name = () => props.row.athlete.display_name;

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    const data = new FormData(e.currentTarget as HTMLFormElement);
    setBusy(true);
    setError("");
    try {
      await sendRequest(
        {
          athlete_id: props.row.athlete.athlete_id,
          message: String(data.get("message") ?? ""),
          email: String(data.get("email") ?? ""),
          phone: String(data.get("phone") ?? ""),
        },
        props.me.csrf_token,
      );
      props.onSent();
    } catch (err) {
      setError(
        err instanceof ScoutingError && err.reason ? err.reason : t.sendFailed,
      );
      setBusy(false);
    }
  }

  return (
    <form
      id={props.id}
      class="request-form"
      aria-labelledby={`${props.id}-title`}
      onSubmit={(e) => void submit(e)}
    >
      <h2 id={`${props.id}-title`} class="sheet__title">
        {t.formTitle(name())}
      </h2>
      <label class="entry__field request-form__message">
        <span class="entry__label">{t.message}</span>
        <span class="entry__hint" id={`${props.id}-hint`}>
          {t.messageHint}
        </span>
        <textarea
          name="message"
          rows="4"
          maxlength={MAX_MESSAGE}
          required
          aria-describedby={`${props.id}-hint ${props.id}-count`}
          onInput={(e) => setLength(e.currentTarget.value.length)}
          autofocus
        />
        <span
          class="entry__hint request-form__count"
          id={`${props.id}-count`}
          aria-live="polite"
        >
          {length()} / {MAX_MESSAGE}
        </span>
      </label>
      <label class="entry__field">
        <span class="entry__label">{t.email}</span>
        <span class="entry__hint">{t.emailHint}</span>
        <input
          name="email"
          type="email"
          autocomplete="email"
          required
          maxlength="254"
          value={props.me.user.email}
        />
      </label>
      <label class="entry__field">
        <span class="entry__label">{t.phone}</span>
        <span class="entry__hint">{t.phoneHint}</span>
        <input name="phone" type="tel" autocomplete="tel" maxlength="24" />
      </label>
      <p class="summary summary--fault" role="alert">
        {error()}
      </p>
      <div class="request-form__actions">
        <button
          type="submit"
          class="action action--primary"
          aria-busy={busy() ? "true" : "false"}
          disabled={busy()}
        >
          {busy() ? t.sending : t.send}
        </button>
        <button type="button" class="action" onClick={() => props.onClose()}>
          {t.cancel}
        </button>
      </div>
    </form>
  );
}
