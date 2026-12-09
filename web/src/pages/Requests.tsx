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
import type { Me } from "../me";
import { EmptyPlate } from "../plate/Plates";
import { messages as m } from "../messages";
import { ReportForm, ReportToggle } from "../report/ReportForm";
import {
  actOn,
  day,
  getInbox,
  getSent,
  inboxChanged,
  type InboxRequest,
  ScoutingError,
  mailtoHref,
  type RequestState,
  type SentRequest,
} from "../scouting";
import { useSession } from "../session";

const t = m.requests;

/**
 * /requests: contact requests, one ruled row each, newest first. An athlete
 * answers the requests coaches sent; a coach sees and withdraws their own.
 * Contact details appear only on an accepted request.
 */
export function Requests() {
  const session = useSession();
  return (
    <section class="requests" aria-labelledby="requests-heading">
      <Loading fallback={<p class="summary" role="status" />}>
        <Show
          when={session.me()}
          fallback={
            <>
              <h1 id="requests-heading" class="page__title">
                {t.heading}
              </h1>
              <p class="intro">
                {t.signedOut} <a href="/signin">{m.nav.signIn}</a>
              </p>
            </>
          }
        >
          {(me) => (
            <Switch
              fallback={
                <>
                  <h1 id="requests-heading" class="page__title">
                    {t.heading}
                  </h1>
                  <p class="intro">{t.adminNone}</p>
                </>
              }
            >
              <Match when={me().user.role === "athlete"}>
                <h1 id="requests-heading" class="page__title">
                  {t.heading}
                </h1>
                <p class="intro">{t.athleteIntro}</p>
                <AthleteInbox me={me()} />
              </Match>
              <Match when={me().user.role === "coach"}>
                <h1 id="requests-heading" class="page__title">
                  {t.sentHeading}
                </h1>
                <p class="intro">{t.coachIntro}</p>
                <CoachSent me={me()} />
              </Match>
            </Switch>
          )}
        </Show>
      </Loading>
    </section>
  );
}

function Failed(props: { retry: () => void }) {
  return (
    <>
      <p class="summary summary--fault" role="alert">
        {t.failed}
      </p>
      <button type="button" class="action" onClick={() => props.retry()}>
        {t.retry}
      </button>
    </>
  );
}

/** The state as a word; an accepted request is marked in ink, the rest muted. */
function StateMark(props: { state: RequestState }) {
  return (
    <span
      class={{ "request-state": true, [`request-state--${props.state}`]: true }}
    >
      {t.states[props.state] ?? props.state}
    </span>
  );
}

/**
 * A request that changed on the other side answers 409 (only a pending
 * request moves, once): the reason to show while the list reloads, so the
 * row shows its real state instead of buttons that can only fail again.
 * Any other error: undefined (the row keeps its buttons and asks to retry).
 */
function changedElsewhere(err: unknown): string | undefined {
  return err instanceof ScoutingError && err.status === 409 ? (err.reason ?? t.changed) : undefined;
}

function AthleteInbox(props: { me: Me }) {
  const [attempt, setAttempt] = createSignal(0);
  const [notice, setNotice] = createSignal("");
  const inbox = createMemo(() => {
    attempt();
    return getInbox();
  });
  const reload = (note = "") => {
    setNotice(note);
    setAttempt((n) => n + 1);
    inboxChanged();
  };
  return (
    <Errored
      fallback={(_, reset) => (
        <Failed retry={() => (setAttempt((n) => n + 1), reset())} />
      )}
    >
      <Loading
        fallback={
          <p class="summary" role="status">
            {t.loading}
          </p>
        }
      >
        <Show when={notice()}>
          <p class="summary" role="status">
            {notice()}
          </p>
        </Show>
        <Show
          when={inbox().requests.length > 0}
          fallback={
            <EmptyPlate title={t.empty}>
              <p class="note">{t.emptyHint}</p>
              <a class="action" href="/profile">
                {t.toProfile}
              </a>
            </EmptyPlate>
          }
        >
          <ol class="request-book" aria-label={t.caption}>
            <For each={inbox().requests}>
              {(r) => <InboxEntry r={r} me={props.me} onChanged={reload} />}
            </For>
          </ol>
        </Show>
      </Loading>
    </Errored>
  );
}

function InboxEntry(props: { r: InboxRequest; me: Me; onChanged: (note?: string) => void }) {
  const [busy, setBusy] = createSignal(false);
  const [failed, setFailed] = createSignal(false);
  const [reporting, setReporting] = createSignal(false);
  const [reported, setReported] = createSignal(false);
  const reportId = () => `report-${props.r.id}`;
  async function act(action: "accept" | "decline") {
    setBusy(true);
    setFailed(false);
    try {
      await actOn(props.r.id, action, props.me.csrf_token);
      props.onChanged();
    } catch (err) {
      const note = changedElsewhere(err);
      if (note) return props.onChanged(note);
      setFailed(true);
      setBusy(false);
    }
  }
  return (
    <li class="request-entry">
      <div class="request-entry__head">
        <span class="request-entry__who">{props.r.coach_name}</span>
        <time class="request-entry__date" datetime={props.r.created_at}>
          {day(props.r.created_at)}
        </time>
        <StateMark state={props.r.state} />
      </div>
      <p class="request-entry__message">{props.r.message}</p>
      <Switch>
        <Match when={props.r.state === "pending"}>
          <div class="request-entry__actions">
            <button
              type="button"
              class="action action--primary"
              disabled={busy()}
              aria-busy={busy() ? "true" : "false"}
              onClick={() => void act("accept")}
            >
              {busy() ? t.working : t.accept}
            </button>
            <button
              type="button"
              class="action"
              disabled={busy()}
              onClick={() => void act("decline")}
            >
              {t.decline}
            </button>
          </div>
        </Match>
        <Match when={props.r.contact}>
          {(c) => (
            <div class="shared">
              <p class="shared__title">{t.shared}</p>
              <dl class="shared__list">
                <dt>{t.sharedEmail}</dt>
                <dd>
                  <a href={mailtoHref(c().email)}>{c().email}</a>
                </dd>
                <Show when={c().phone}>
                  <dt>{t.sharedPhone}</dt>
                  <dd>
                    <a href={`tel:${c().phone}`}>{c().phone}</a>
                  </dd>
                </Show>
              </dl>
            </div>
          )}
        </Match>
      </Switch>
      <Show when={failed()}>
        <p class="summary summary--fault" role="alert">
          {t.actFailed}
        </p>
      </Show>
      <div class="request-entry__report">
        <ReportToggle
          formId={reportId()}
          open={reporting()}
          sent={reported()}
          onOpen={() => setReporting(true)}
        />
      </div>
      <Show when={reporting() && !reported()}>
        <ReportForm
          formId={reportId()}
          kind="request"
          id={props.r.id}
          name={props.r.coach_name}
          csrf={props.me.csrf_token}
          onClose={() => setReporting(false)}
          onSent={() => setReported(true)}
        />
      </Show>
    </li>
  );
}

function CoachSent(props: { me: Me }) {
  const [attempt, setAttempt] = createSignal(0);
  const [notice, setNotice] = createSignal("");
  const sent = createMemo(() => {
    attempt();
    return getSent();
  });
  const reload = (note = "") => {
    setNotice(note);
    setAttempt((n) => n + 1);
  };
  return (
    <Errored
      fallback={(_, reset) => (
        <Failed retry={() => (setAttempt((n) => n + 1), reset())} />
      )}
    >
      <Loading
        fallback={
          <p class="summary" role="status">
            {t.loading}
          </p>
        }
      >
        <Show when={notice()}>
          <p class="summary" role="status">
            {notice()}
          </p>
        </Show>
        <p class="note request-limits">
          {t.limits(
            sent().limits.last_day,
            sent().limits.per_day,
            sent().limits.pending,
            sent().limits.max_pending,
          )}
        </p>
        <Show
          when={sent().requests.length > 0}
          fallback={
            <EmptyPlate title={t.emptySent}>
              <a class="action" href="/scouting">
                {t.toScouting}
              </a>
            </EmptyPlate>
          }
        >
          <ol class="request-book" aria-label={t.caption}>
            <For each={sent().requests}>
              {(r) => <SentEntry r={r} me={props.me} onChanged={reload} />}
            </For>
          </ol>
        </Show>
      </Loading>
    </Errored>
  );
}

function SentEntry(props: { r: SentRequest; me: Me; onChanged: (note?: string) => void }) {
  const [busy, setBusy] = createSignal(false);
  const [failed, setFailed] = createSignal(false);
  const [reporting, setReporting] = createSignal(false);
  const [reported, setReported] = createSignal(false);
  const reportId = () => `report-${props.r.id}`;
  async function withdraw() {
    setBusy(true);
    setFailed(false);
    try {
      await actOn(props.r.id, "withdraw", props.me.csrf_token);
      props.onChanged();
    } catch (err) {
      const note = changedElsewhere(err);
      if (note) return props.onChanged(note);
      setFailed(true);
      setBusy(false);
    }
  }
  const facts = () =>
    [props.r.athlete?.age_band?.name, props.r.athlete?.region?.name]
      .filter(Boolean)
      .join(" · ");
  return (
    <li class="request-entry">
      <div class="request-entry__head">
        <span class="request-entry__who">
          {props.r.athlete?.display_name ?? (
            <span class="note">{t.removed}</span>
          )}
          <Show when={facts()}>
            <span class="request-entry__facts">{facts()}</span>
          </Show>
        </span>
        <time class="request-entry__date" datetime={props.r.created_at}>
          {day(props.r.created_at)}
        </time>
        <StateMark state={props.r.state} />
      </div>
      <p class="request-entry__message">{props.r.message}</p>
      <Switch>
        <Match when={props.r.state === "pending"}>
          <div class="request-entry__actions">
            <button
              type="button"
              class="action"
              disabled={busy()}
              aria-busy={busy() ? "true" : "false"}
              onClick={() => void withdraw()}
            >
              {busy() ? t.working : t.withdraw}
            </button>
          </div>
        </Match>
        <Match when={props.r.state === "accepted"}>
          <Show
            when={props.r.contact}
            fallback={<p class="note">{t.nothingShared}</p>}
          >
            {(c) => (
              <div class="shared">
                <p class="shared__title">{t.shared}</p>
                <dl class="shared__list">
                  <Show when={c().email}>
                    <dt>{t.sharedEmail}</dt>
                    <dd>
                      <a href={mailtoHref(c().email)}>{c().email}</a>
                    </dd>
                  </Show>
                  <Show when={c().phone}>
                    <dt>{t.sharedPhone}</dt>
                    <dd>
                      <a href={`tel:${c().phone}`}>{c().phone}</a>
                    </dd>
                  </Show>
                  <Show when={c().note}>
                    <dt>{t.sharedNote}</dt>
                    <dd>{c().note}</dd>
                  </Show>
                </dl>
              </div>
            )}
          </Show>
        </Match>
      </Switch>
      <Show when={failed()}>
        <p class="summary summary--fault" role="alert">
          {t.actFailed}
        </p>
      </Show>
      <Show when={props.r.athlete}>
        {(a) => (
          <>
            <div class="request-entry__report">
              <ReportToggle
                formId={reportId()}
                open={reporting()}
                sent={reported()}
                onOpen={() => setReporting(true)}
              />
            </div>
            <Show when={reporting() && !reported()}>
              <ReportForm
                formId={reportId()}
                kind="profile"
                id={a().athlete_id}
                name={a().display_name}
                csrf={props.me.csrf_token}
                onClose={() => setReporting(false)}
                onSent={() => setReported(true)}
              />
            </Show>
          </>
        )}
      </Show>
    </li>
  );
}
