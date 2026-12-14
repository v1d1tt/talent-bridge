import type { JSX } from "@solidjs/web";
import { createContext, createMemo, createSignal, useContext, type Accessor } from "solid-js";
import { signedInAs } from "./api";
import { fetchMe, type Me, type SessionState } from "./me";

/** Who is signed in, shared by the header and the pages. */
export type Session = {
  /** An async memo: read it under <Loading>. */
  state: Accessor<SessionState>;
  /** The signed-in user, or undefined when signed out. Async like `state`. */
  me: Accessor<Me | undefined>;
  /** True when the server did not answer /api/me (not async: false until it answers). */
  offline: Accessor<boolean>;
  /** True from a refresh until its answer. */
  checking: Accessor<boolean>;
  /** Asks the server again, after sign-out, a role choice, or while offline. */
  refresh: () => void;
};

const SessionContext = createContext<Session>();

export function SessionProvider(props: { children?: JSX.Element }) {
  const [attempt, setAttempt] = createSignal(0);
  // Same pattern as the status sheet: the memo re-runs fetchMe when `attempt` changes.
  // Offline is a plain signal, set when /api/me answers, so the layout can
  // read it without waiting for (suspending on) the session.
  const [offline, setOffline] = createSignal(false);
  const [checking, setChecking] = createSignal(false);
  const state = createMemo(() => {
    attempt();
    return fetchMe().then((s) => {
      signedInAs(s.kind === "signed-in" ? s.me.user.id : undefined);
      setOffline(s.kind === "offline");
      setChecking(false);
      return s;
    });
  });
  const me = () => {
    const s = state();
    return s.kind === "signed-in" ? s.me : undefined;
  };
  return (
    <SessionContext value={{ state, me, offline, checking, refresh: () => (setChecking(true), setAttempt((n) => n + 1)) }}>
      {props.children}
    </SessionContext>
  );
}

export function useSession(): Session {
  const s = useContext(SessionContext);
  if (!s) throw new Error("useSession needs a <SessionProvider>");
  return s;
}
