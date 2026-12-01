import {
  createMemo,
  createSignal,
  Errored,
  For,
  Loading,
  Show,
} from "solid-js";
import type { Me, Role } from "../me";
import { EmptyPlate } from "../plate/Plates";
import { messages as m } from "../messages";
import {
  actOnReport,
  getQueue,
  getRegister,
  ModerationError,
  queueChanged,
  undoOnUser,
  type Queue,
  type QueueReport,
  type Register,
} from "../moderation";
import { day } from "../scouting";
import { AdminOnly } from "./References";

const t = m.moderation;
const tr = m.report;

/**
 * /admin/reports: the admin's report queue, then the hidden and banned
 * register and the log, as ruled pages of the book (owner's choice,
 * 2026-11-30). Report details and request messages are untrusted: they are
 * put in the page as text only.
 */
export function Reports() {
  return (
    <section class="moderation" aria-labelledby="reports-heading">
      <h1 id="reports-heading" class="page__title">
        {t.heading}
      </h1>
      <AdminOnly signedOut={t.signedOut} notAdmin={t.adminOnly}>
        {(me) => <Book me={me} />}
      </AdminOnly>
    </section>
  );
}

function Book(props: { me: Me }) {
  // Every action bumps the version, so the queue and the register load again.
  const [version, setVersion] = createSignal(0);
  const queue = createMemo(() => {
    version();
    return getQueue();
  });
  const register = createMemo(() => {
    version();
    return getRegister();
  });
  // What changed meanwhile (a 404 on an action), shown while the book reloads.
  const [notice, setNotice] = createSignal("");
  const changed = (note = "") => {
    setNotice(note);
    setVersion((n) => n + 1);
    queueChanged();
  };
  const retry = (reset: () => void) => () => (
    setVersion((n) => n + 1), reset()
  );

  return (
    <>
      <p class="intro">{t.intro}</p>
      <Show when={notice()}>
        <p class="summary" role="status">
          {notice()}
        </p>
      </Show>
      <Errored fallback={(_, reset) => <Failed retry={retry(reset)} />}>
        <Loading
          fallback={
            <p class="summary" role="status">
              {t.loading}
            </p>
          }
        >
          <QueueTable first={queue()} me={props.me} onChanged={changed} />
        </Loading>
      </Errored>

      <section aria-labelledby="register-heading">
        <h2 id="register-heading" class="sheet__title sheet__title--next">
          {t.registerHeading}
        </h2>
        <Errored fallback={(_, reset) => <Failed retry={retry(reset)} />}>
          <Loading
            fallback={
              <p class="summary" role="status">
                {t.loading}
              </p>
            }
          >
            <RegisterTables
              register={register()}
              me={props.me}
              onChanged={changed}
            />
          </Loading>
        </Errored>
      </section>
    </>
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

/**
 * A 404 on an admin action: the report is no longer open (a ban on another
 * report actioned it) or the user is no longer hidden or banned. The page
 * reloads instead of keeping buttons that can only fail again.
 */
const changedMeanwhile = (err: unknown) => err instanceof ModerationError && err.status === 404;

// ---------------------------------------------------------------- the queue

function QueueTable(props: { first: Queue; me: Me; onChanged: (note?: string) => void }) {
  // Later pages, kept for the first page they follow.
  const [more, setMore] = createSignal<
    { after: Queue; rows: QueueReport[]; next: string | null } | undefined
  >();
  const [loadingMore, setLoadingMore] = createSignal(false);
  const [moreFailed, setMoreFailed] = createSignal(false);
  const extra = () => {
    const x = more();
    return x && x.after === props.first ? x : undefined;
  };
  const rows = () => [...props.first.reports, ...(extra()?.rows ?? [])];
  const next = () => {
    const x = extra();
    return x ? x.next : props.first.next;
  };

  async function loadMore() {
    const cursor = next();
    if (!cursor) return;
    setLoadingMore(true);
    setMoreFailed(false);
    try {
      const page = await getQueue(cursor);
      setMore({
        after: props.first,
        rows: [...(extra()?.rows ?? []), ...page.reports],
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
      <Show
        when={rows().length > 0}
        fallback={<EmptyPlate title={t.empty} />}
      >
        <p class="note">{t.openCount(props.first.open)}</p>
        <div class="scroll-x" tabindex="0" role="region" aria-label={t.caption}>
          <table class="ruled register-table queue">
            <caption class="sr-only">{t.caption}</caption>
            <thead>
              <tr>
                <th scope="col">{t.dateCol}</th>
                <th scope="col">{t.aboutCol}</th>
                <th scope="col">{t.reasonCol}</th>
                <th scope="col">{t.reporterCol}</th>
                <th scope="col">{t.actionsCol}</th>
              </tr>
            </thead>
            <tbody>
              <For each={rows()}>
                {(r) => (
                  <QueueRow r={r} me={props.me} onChanged={props.onChanged} />
                )}
              </For>
            </tbody>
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

function QueueRow(props: { r: QueueReport; me: Me; onChanged: (note?: string) => void }) {
  const [busy, setBusy] = createSignal(false);
  const [failed, setFailed] = createSignal(false);
  const [confirming, setConfirming] = createSignal(false);
  const s = () => props.r.subject;
  const canHide = () =>
    props.r.target_type === "profile" && s().has_profile && !s().hidden;
  const canBan = () => !s().banned && s().role !== "admin";

  async function act(action: "dismiss" | "hide" | "ban") {
    setBusy(true);
    setFailed(false);
    try {
      await actOnReport(props.r.id, action, props.me.csrf_token);
      props.onChanged();
    } catch (err) {
      if (changedMeanwhile(err)) return props.onChanged(t.changed);
      setFailed(true);
      setBusy(false);
      setConfirming(false);
    }
  }

  return (
    <tr class="queue__row">
      <td class="queue__date">
        <time datetime={props.r.created_at}>{day(props.r.created_at)}</time>
      </td>
      <td class="queue__about">
        <span class="tag">{t.targets[props.r.target_type]}</span>
        <span class="queue__name">{s().name}</span>
        <span class="queue__facts">
          {[s().role ? m.roles[s().role as Role] : "", s().email]
            .filter(Boolean)
            .join(" · ")}
        </span>
        <Show when={s().banned}>
          <span class="queue__mark">{t.bannedMark}</span>
        </Show>
        <Show when={s().hidden}>
          <span class="queue__mark">{t.hiddenMark}</span>
        </Show>
        <Show when={t.openOnUser(s().open_reports)}>
          {(line) => <span class="note">{line()}</span>}
        </Show>
      </td>
      <td class="queue__reason">
        <strong class="queue__reason-name">
          {tr.reasons[props.r.reason] ?? props.r.reason}
        </strong>
        <Show
          when={props.r.details}
          fallback={<span class="note">{t.noDetails}</span>}
        >
          {/* Untrusted: text only. */}
          <p class="queue__details">{props.r.details}</p>
        </Show>
        <Show when={props.r.target_type !== "profile"}>
          <Show
            when={props.r.request}
            fallback={<span class="note">{t.requestGone}</span>}
          >
            {(q) => (
              <div class="queue__context">
                <span class="queue__label">
                  {t.message} · {t.requestState(q().state)}
                </span>
                <p class="request-entry__message">{q().message}</p>
              </div>
            )}
          </Show>
        </Show>
        <Show when={props.r.target_type === "profile"}>
          <Show
            when={props.r.profile}
            fallback={<span class="note">{t.noCard}</span>}
          >
            {(p) => (
              <div class="queue__context">
                <span class="queue__label">{t.card}</span>
                <span>
                  {[p().display_name, p().age_band?.name, p().region?.name]
                    .filter(Boolean)
                    .join(" · ")}
                </span>
                <Show when={p().bio}>
                  <p class="queue__details">{p().bio}</p>
                </Show>
                <Show when={p().key_frames.length > 0}>
                  <span class="scorecard__frames">
                    <For each={p().key_frames}>
                      {(f, i) => (
                        <img
                          class="scorecard__frame"
                          src={f.url}
                          alt={t.frameAlt(p().display_name, i() + 1)}
                          loading="lazy"
                          decoding="async"
                        />
                      )}
                    </For>
                  </span>
                </Show>
              </div>
            )}
          </Show>
        </Show>
      </td>
      <td class="queue__reporter">
        {props.r.reporter.name}
        <span class="queue__facts">
          {props.r.reporter.role ? m.roles[props.r.reporter.role] : ""}
        </span>
      </td>
      <td class="queue__actions">
        <Show
          when={!confirming()}
          fallback={
            <div class="queue__confirm" role="group" aria-label={t.ban}>
              <p class="queue__confirm-text">{t.confirmBan(s().name)}</p>
              <button
                type="button"
                class="action action--fault"
                aria-busy={busy() ? "true" : "false"}
                disabled={busy()}
                onClick={() => void act("ban")}
              >
                {busy() ? t.working : t.confirmYes}
              </button>
              <button
                type="button"
                class="action"
                disabled={busy()}
                onClick={() => setConfirming(false)}
              >
                {t.confirmNo}
              </button>
            </div>
          }
        >
          <button
            type="button"
            class="action"
            disabled={busy()}
            onClick={() => void act("dismiss")}
          >
            {t.dismiss}
          </button>
          <Show when={canHide()}>
            <button
              type="button"
              class="action"
              disabled={busy()}
              onClick={() => void act("hide")}
            >
              {t.hide}
            </button>
          </Show>
          <Show when={canBan()}>
            <button
              type="button"
              class="action action--fault"
              disabled={busy()}
              onClick={() => setConfirming(true)}
            >
              {t.ban}
            </button>
          </Show>
        </Show>
        <Show when={failed()}>
          <p class="summary summary--fault" role="alert">
            {t.actFailed}
          </p>
        </Show>
      </td>
    </tr>
  );
}

// ---------------------------------------------------------------- the register

function RegisterTables(props: {
  register: Register;
  me: Me;
  onChanged: (note?: string) => void;
}) {
  return (
    <>
      <h3 class="queue__subhead">{t.hiddenHeading}</h3>
      <Show
        when={props.register.hidden.length > 0}
        fallback={<p class="summary">{t.noneHidden}</p>}
      >
        <div class="scroll-x" tabindex="0" role="region" aria-label={t.hiddenHeading}>
        <table class="ruled register-table moderation-register">
          <caption class="sr-only">{t.hiddenHeading}</caption>
          <thead>
            <tr>
              <th scope="col">{t.nameCol}</th>
              <th scope="col">{t.emailCol}</th>
              <th scope="col">{t.since}</th>
              <th scope="col">
                <span class="sr-only">{t.actionsCol}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            <For each={props.register.hidden}>
              {(h) => (
                <tr>
                  <th scope="row">{h.name}</th>
                  <td>{h.email}</td>
                  <td>
                    <time datetime={h.hidden_at}>{day(h.hidden_at)}</time>
                  </td>
                  <td class="queue__actions">
                    <Undo
                      user={h.id}
                      action="unhide"
                      me={props.me}
                      onChanged={props.onChanged}
                    />
                  </td>
                </tr>
              )}
            </For>
          </tbody>
        </table>
        </div>
      </Show>

      <h3 class="queue__subhead">{t.bannedHeading}</h3>
      <Show
        when={props.register.banned.length > 0}
        fallback={<p class="summary">{t.noneBanned}</p>}
      >
        <div class="scroll-x" tabindex="0" role="region" aria-label={t.bannedHeading}>
        <table class="ruled register-table moderation-register">
          <caption class="sr-only">{t.bannedHeading}</caption>
          <thead>
            <tr>
              <th scope="col">{t.nameCol}</th>
              <th scope="col">{t.emailCol}</th>
              <th scope="col">{t.roleCol}</th>
              <th scope="col">{t.since}</th>
              <th scope="col">
                <span class="sr-only">{t.actionsCol}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            <For each={props.register.banned}>
              {(b) => (
                <tr>
                  <th scope="row">{b.name}</th>
                  <td>{b.email}</td>
                  <td>{b.role ? m.roles[b.role] : "–"}</td>
                  <td>
                    <time datetime={b.banned_at}>{day(b.banned_at)}</time>
                  </td>
                  <td class="queue__actions">
                    <Undo
                      user={b.id}
                      action="unban"
                      me={props.me}
                      onChanged={props.onChanged}
                    />
                  </td>
                </tr>
              )}
            </For>
          </tbody>
        </table>
        </div>
      </Show>

      <h2 id="log-heading" class="sheet__title sheet__title--next">
        {t.logHeading}
      </h2>
      <Show
        when={props.register.log.length > 0}
        fallback={<p class="summary">{t.logEmpty}</p>}
      >
        <div class="scroll-x" tabindex="0" role="region" aria-label={t.logCaption}>
        <table
          class="ruled register-table moderation-log"
          aria-labelledby="log-heading"
        >
          <caption class="sr-only">{t.logCaption}</caption>
          <thead>
            <tr>
              <th scope="col">{t.whenCol}</th>
              <th scope="col">{t.adminCol}</th>
              <th scope="col">{t.actionCol}</th>
              <th scope="col">{t.userCol}</th>
            </tr>
          </thead>
          <tbody>
            <For each={props.register.log}>
              {(l) => (
                <tr>
                  <td>
                    <time datetime={l.at}>{when(l.at)}</time>
                  </td>
                  <td>{l.admin.name || t.removedUser}</td>
                  <td>{t.actions[l.action] ?? l.action}</td>
                  <td>{l.subject.name || t.removedUser}</td>
                </tr>
              )}
            </For>
          </tbody>
        </table>
        </div>
      </Show>
    </>
  );
}

function Undo(props: {
  user: string;
  action: "unhide" | "unban";
  me: Me;
  onChanged: (note?: string) => void;
}) {
  const [busy, setBusy] = createSignal(false);
  const [failed, setFailed] = createSignal(false);
  async function run() {
    setBusy(true);
    setFailed(false);
    try {
      await undoOnUser(props.user, props.action, props.me.csrf_token);
      props.onChanged();
    } catch (err) {
      if (changedMeanwhile(err)) return props.onChanged(t.changed);
      setFailed(true);
      setBusy(false);
    }
  }
  return (
    <>
      <button
        type="button"
        class="action"
        aria-busy={busy() ? "true" : "false"}
        disabled={busy()}
        onClick={() => void run()}
      >
        {busy() ? t.working : props.action === "unhide" ? t.unhide : t.unban}
      </button>
      <Show when={failed()}>
        <p class="summary summary--fault" role="alert">
          {t.actFailed}
        </p>
      </Show>
    </>
  );
}

/** "30 Nov 2026, 14:05" in the reader's locale: the log needs the time too. */
function when(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}
