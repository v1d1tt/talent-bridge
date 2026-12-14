import { createRouter, useLocation, useNavigate, type RouterHistory } from "@solidjs/router";
import type { JSX } from "@solidjs/web";
import { createEffect, createMemo, createSignal, Errored, Loading, onCleanup, Show, untrack } from "solid-js";
import { signInEnded } from "./api";
import { signOut, type Me } from "./me";
import { getQueue, queueVersion } from "./moderation";
import { getInbox, inboxVersion } from "./scouting";
import { messages as m } from "./messages";
import { Analysis } from "./pages/Analysis";
import { Compare } from "./pages/Compare";
import { History } from "./pages/History";
import { Home, NotFound } from "./pages/Home";
import { NewAnalysis } from "./pages/NewAnalysis";
import { PoseBench } from "./pages/PoseBench";
import { Profile } from "./pages/Profile";
import { ReferenceView } from "./pages/ReferenceView";
import { Requests } from "./pages/Requests";
import { Scouting } from "./pages/Scouting";
import { References } from "./pages/References";
import { Reports } from "./pages/Reports";
import { Settings } from "./pages/Settings";
import { SignIn } from "./pages/SignIn";
import { Welcome } from "./pages/Welcome";
import { SessionProvider, useSession } from "./session";

const routes = [
  { path: "/", component: Home },
  { path: "/settings", component: Settings },
  { path: "/signin", component: SignIn },
  { path: "/welcome", component: Welcome },
  { path: "/analyses/new", component: NewAnalysis },
  { path: "/analyses/:id", component: Analysis },
  { path: "/history", component: History },
  { path: "/history/compare", component: Compare },
  { path: "/profile", component: Profile },
  { path: "/scouting", component: Scouting },
  { path: "/requests", component: Requests },
  { path: "/admin/references", component: References },
  { path: "/admin/references/:id", component: ReferenceView },
  { path: "/admin/reports", component: Reports },
  { path: "/lab/pose-benchmark", component: PoseBench },
  { path: "*404", component: NotFound },
] as const;

/** Builds the router. Tests pass a memory history; the browser uses the default. */
export function makeRouter(history?: RouterHistory) {
  return createRouter({ routes, history });
}

const BrowserRouter = makeRouter();

export function App(props: { router?: ReturnType<typeof makeRouter> }) {
  const Router = props.router ?? BrowserRouter;
  return (
    <SessionProvider>
      <Router>{(route) => <Layout>{route.children}</Layout>}</Router>
    </SessionProvider>
  );
}

/** Pages that work without knowing who is signed in: they still show while offline. */
const OPEN_WHEN_OFFLINE = ["/", "/settings"];

function Layout(props: { children?: JSX.Element }) {
  const session = useSession();
  const location = useLocation();
  const [menu, setMenu] = createSignal(false);
  // A new page closes the phone menu, and names itself in the tab title.
  createEffect(
    () => location.pathname,
    (path) => {
      setMenu(false);
      document.title = pageTitle(path);
    },
  );
  return (
    <>
      <a class="skip-link" href="#main">
        {m.nav.skip}
      </a>
      <header class={{ masthead: true, "masthead--open": menu() }}>
        <a class="masthead__name" href="/">
          {m.appName}
          <span class="masthead__tagline">{m.tagline}</span>
        </a>
        <nav class="masthead__nav" aria-label={m.nav.label}>
          <Loading fallback={<Links><Tab href="/settings">{m.nav.settings}</Tab></Links>}>
            <Show
              when={session.me()}
              fallback={
                <Links
                  account={
                    <Show when={!session.offline()}>
                      <a href="/signin">{m.nav.signIn}</a>
                    </Show>
                  }
                >
                  <Tab href="/settings">{m.nav.settings}</Tab>
                </Links>
              }
            >
              {(me) => <SignedInNav me={me()} />}
            </Show>
          </Loading>
          <button
            type="button"
            class="action masthead__menu"
            aria-expanded={menu() ? "true" : "false"}
            aria-controls="masthead-links"
            onClick={() => setMenu((v) => !v)}
          >
            {menu() ? m.nav.menuClose : m.nav.menu}
          </button>
        </nav>
      </header>
      <main id="main" class="page" tabindex="-1">
        <Show when={session.offline()}>
          <Offline />
        </Show>
        {/* The page under it stays as it is: what was typed is not lost. */}
        <Show when={signInEnded()}>
          <p class="summary summary--fault" role="alert">
            {m.signInEnded.body}{" "}
            <a href="/signin" target="_blank">
              {m.signInEnded.again}
            </a>
          </p>
        </Show>
        <Show when={!session.offline() || OPEN_WHEN_OFFLINE.includes(location.pathname)}>
          <Errored fallback={(_, reset) => <PageFailed retry={reset} />}>{props.children}</Errored>
        </Show>
      </main>
    </>
  );
}

/**
 * The last safety net: an error no page caught. The header stays, the page
 * says so, and opening another page leaves it.
 */
function PageFailed(props: { retry: () => void }) {
  const location = useLocation();
  const at = untrack(() => location.pathname);
  createEffect(
    () => location.pathname,
    (path) => {
      if (path !== at) props.retry();
    },
  );
  return (
    <div role="alert">
      <p class="summary summary--fault">{m.pageFailed.body}</p>
      <button type="button" class="action" onClick={() => window.location.reload()}>
        {m.pageFailed.retry}
      </button>
    </div>
  );
}

/** The tab title: the page's name, then the app's. */
function pageTitle(path: string): string {
  const name = m.titles.find(([prefix]) => path.startsWith(prefix))?.[1];
  return name ? `${name} · ${m.appName}` : m.appName;
}

/** A section tab: marked as the current page when the path is in its section. */
function Tab(props: { href: string; waiting?: boolean; children?: JSX.Element }) {
  const location = useLocation();
  const here = () => location.pathname === props.href || location.pathname.startsWith(props.href + "/");
  return (
    <a href={props.href} class={{ masthead__waiting: !!props.waiting }} aria-current={here() ? "page" : undefined}>
      {props.children}
    </a>
  );
}

/** The section tabs and the account line; on a phone they fold under Menu. */
function Links(props: { children?: JSX.Element; account?: JSX.Element }) {
  return (
    <div class="masthead__links" id="masthead-links">
      <div class="masthead__tabs">{props.children}</div>
      <div class="masthead__account">{props.account}</div>
    </div>
  );
}

/** How often, and how many times, the page asks the server again by itself while offline. */
const OFFLINE_RETRY_MS = 5_000;
const OFFLINE_RETRIES = 6;

/**
 * The offline state: the server did not answer /api/me, so the page does
 * not know who is signed in. It says so (instead of "Sign in"), asks again
 * by itself for about 30 s (a cold start wakes in a few seconds), and has
 * Try again.
 */
function Offline() {
  const session = useSession();
  const checking = () => session.checking();
  const retry = () => session.refresh();
  let tries = 0;
  const timer = setInterval(() => {
    if (++tries > OFFLINE_RETRIES) return clearInterval(timer);
    retry();
  }, OFFLINE_RETRY_MS);
  onCleanup(() => clearInterval(timer));
  return (
    <section class="offline" role="alert" aria-labelledby="offline-heading">
      <h2 id="offline-heading" class="sheet__title">
        {m.offline.heading}
      </h2>
      <p class="note">{m.offline.body}</p>
      <button type="button" class="action" aria-busy={checking() ? "true" : "false"} disabled={checking()} onClick={retry}>
        {checking() ? m.offline.checking : m.offline.retry}
      </button>
    </section>
  );
}

function SignedInNav(props: { me: Me }) {
  const session = useSession();
  const navigate = useNavigate();
  const [busy, setBusy] = createSignal(false);
  const [failed, setFailed] = createSignal(false);

  async function onSignOut() {
    setBusy(true);
    setFailed(false);
    try {
      await signOut(props.me.csrf_token);
    } catch {
      setFailed(true);
      setBusy(false);
      return;
    }
    session.refresh();
    navigate("/");
  }

  return (
    <>
      <Links
        account={
          <>
            <span class="masthead__user">
              {props.me.user.display_name}
              <Show when={props.me.user.role}>
                {(role) => <span class="masthead__role">{m.roles[role()]}</span>}
              </Show>
            </span>
            <button
              type="button"
              class="link-button"
              aria-busy={busy() ? "true" : "false"}
              onClick={onSignOut}
            >
              {busy() ? m.nav.signingOut : m.nav.signOut}
            </button>
            <Show when={failed()}>
              <span class="masthead__error" role="alert">
                {m.nav.signOutFailed}
              </span>
            </Show>
          </>
        }
      >
        <Show when={props.me.user.role === null}>
          {/* Signed in, role not chosen yet (the user left /welcome): the way back. */}
          <Tab href="/welcome">{m.nav.chooseRole}</Tab>
        </Show>
        <Show when={props.me.user.role === "athlete"}>
          <Tab href="/history">{m.nav.history}</Tab>
          <Tab href="/profile">{m.nav.profile}</Tab>
          <InboxLink />
        </Show>
        <Show when={props.me.user.role === "coach"}>
          <Tab href="/scouting">{m.nav.scouting}</Tab>
          <Tab href="/requests">{m.nav.requests}</Tab>
        </Show>
        <Show when={props.me.user.role === "admin"}>
          <Tab href="/admin/references">{m.nav.references}</Tab>
          <ReportsLink />
        </Show>
        <Tab href="/settings">{m.nav.settings}</Tab>
      </Links>
      <Show when={props.me.user.role === "athlete"}>
        <a class="action action--primary masthead__primary" href="/analyses/new">
          {m.nav.newAnalysis}
        </a>
      </Show>
    </>
  );
}

/**
 * The admin's Reports link, with the number of open reports. If the count
 * does not load, the plain link stays.
 */
function ReportsLink() {
  const open = createMemo(() => {
    queueVersion();
    return getQueue()
      .then((q) => q.open)
      .catch(() => 0);
  });
  return (
    <Loading fallback={<Tab href="/admin/reports">{m.nav.reports}</Tab>}>
      <Tab href="/admin/reports" waiting={open() > 0}>
        {open() > 0 ? m.nav.reportsOpen(open()) : m.nav.reports}
      </Tab>
    </Loading>
  );
}

/**
 * The athlete's Requests link, with the number of requests waiting for an
 * answer. If the count does not load, the plain link stays.
 */
function InboxLink() {
  const pending = createMemo(() => {
    inboxVersion();
    return getInbox()
      .then((i) => i.pending)
      .catch(() => 0);
  });
  return (
    <Loading fallback={<Tab href="/requests">{m.nav.requests}</Tab>}>
      <Tab href="/requests" waiting={pending() > 0}>
        {pending() > 0 ? m.nav.requestsPending(pending()) : m.nav.requests}
      </Tab>
    </Loading>
  );
}
