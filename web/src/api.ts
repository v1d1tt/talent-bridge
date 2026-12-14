// The one JSON client for the API. Each feature module keeps its own error
// class (so pages can tell a scouting refusal from a profile one) and passes
// its constructor in; the request, CSRF header and error body parsing live
// here. So does what a bad network needs (docs/testing/bad-network.md): a
// time limit on every request, a check that the answer is really ours, and
// a sign-in that ends while a page is open.
import { createSignal } from "solid-js";

export const CSRF_HEADER = "X-CSRF-Token";

/** The key of one save: the same save sent twice stores one row (server side). */
export const SAVE_KEY_HEADER = "Idempotency-Key";

/** How long a request may take before the page gives up and says so. */
export const TIMEOUT_MS = 30_000;
/** For requests that send a whole pose sequence, or wait for the coach's model. */
export const SLOW_TIMEOUT_MS = 60_000;

let who: string | undefined; // the signed-in user the page shows
let renewed: string | undefined; // the CSRF token of a later sign-in by that user

const [signInEnded, setSignInEnded] = createSignal(false);
export { signInEnded };

/** The session provider says who is signed in (undefined: nobody). */
export function signedInAs(user: string | undefined) {
  who = user;
  renewed = undefined;
  setSignInEnded(false);
}

/**
 * fetch with a time limit. When the sign-in has ended while the page was
 * open, the page is told (signInEnded), and nothing on it is thrown away:
 * once the same user has signed in again (in another tab), a write is sent
 * again with the new CSRF token. That is safe, the server refused it before
 * doing anything.
 */
export async function call(path: string, init: RequestInit = {}, ms = TIMEOUT_MS): Promise<Response> {
  const headers = (init.headers ?? {}) as Record<string, string>;
  const write = CSRF_HEADER in headers;
  const send = (token?: string) => {
    const limit = AbortSignal.timeout(ms);
    return fetch(path, {
      ...init,
      headers: token ? { ...headers, [CSRF_HEADER]: token } : init.headers,
      signal: init.signal ? AbortSignal.any([init.signal, limit]) : limit,
    });
  };
  let res = await send(write ? renewed : undefined);
  if (!who) return res;
  let ended = res.status === 401;
  if (write && (ended || (await isStaleToken(res)))) {
    const token = await tokenOf(who);
    ended = !token;
    if (token) {
      renewed = token;
      res = await send(token);
    }
  }
  if (ended) setSignInEnded(true);
  else if (res.ok && path !== "/api/health") setSignInEnded(false);
  return res;
}

const isStaleToken = async (res: Response) =>
  res.status === 403 && refusalOf(await res.clone().json().catch(() => null)).code === "csrf";

/** The CSRF token of the sign-in the browser holds now, if it is this user's. */
async function tokenOf(user: string): Promise<string | undefined> {
  try {
    const res = await fetch("/api/me", { headers: { Accept: "application/json" }, cache: "no-store" });
    const body = (await res.json()) as { user?: { id?: string }; csrf_token?: string };
    return body.user?.id === user ? body.csrf_token : undefined;
  } catch {
    return undefined;
  }
}

/** The server's refusal body: {"error": code, "message"?: plain-English reason}. */
export type Refusal = { code: string; message?: string };

/** Reads a refusal from any JSON body (or none). Unknown shapes give code "unknown". */
export function refusalOf(body: unknown): Refusal {
  const b = (typeof body === "object" && body) || {};
  return {
    code: "error" in b ? String(b.error) : "unknown",
    message: "message" in b ? String(b.message) : undefined,
  };
}

export type ErrorFactory = new (status: number, code: string, reason?: string) => Error;

/** Reads the refusal from a failed response and throws it as the module's error class. */
export async function fail(res: Response, Err: ErrorFactory): Promise<never> {
  const { code, message } = refusalOf(await res.json().catch(() => null));
  throw new Err(res.status, code, message);
}

/**
 * The JSON body of a good answer. The login page of a hotel or school
 * network also answers 200: that is not our server, so it is an error.
 */
export async function readJSON<T>(Err: ErrorFactory, res: Response): Promise<T> {
  const body: unknown = await res.json().catch(() => null);
  if (typeof body !== "object" || body === null) throw new Err(res.status, "bad_answer");
  return body as T;
}

/** Sends a JSON request; resolves to the parsed body, or throws Err on a non-2xx answer. */
export async function sendJSON<T>(Err: ErrorFactory, method: string, path: string, csrf?: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (csrf) headers[CSRF_HEADER] = csrf;
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const res = await call(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
  if (!res.ok) return fail(res, Err);
  if (res.status === 204) return undefined as T;
  return readJSON<T>(Err, res);
}
