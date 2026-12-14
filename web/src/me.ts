// The browser side of the auth session: GET /api/me, role choice, sign-out.
// GET /api/me always answers 200: the user, or {"user": null} when signed out.
// The session cookie is HttpOnly, so the page never sees it; it learns who is
// signed in only from /api/me, which also hands out the CSRF token.

import { call, CSRF_HEADER, readJSON, TIMEOUT_MS } from "./api";

export type Role = "athlete" | "coach" | "admin";

export type Me = {
  user: { id: string; email: string; display_name: string; role: Role | null };
  csrf_token: string;
};

/**
 * Who is using the page: signed in, signed out, or not known because the
 * server did not answer (offline: a network error, a cold start, the
 * database waking up). Offline is not signed out: the pages must not ask a
 * signed-in user to sign in again (B7).
 */
export type SessionState = { kind: "signed-in"; me: Me } | { kind: "signed-out" } | { kind: "offline" };


export async function fetchMe(): Promise<SessionState> {
  let res: Response;
  try {
    res = await fetch("/api/me", {
      headers: { Accept: "application/json" },
      cache: "no-store",
      signal: AbortSignal.timeout(TIMEOUT_MS), // no answer in time is "offline", with Try again
    });
  } catch {
    return { kind: "offline" };
  }
  if (res.status !== 200) {
    return { kind: "offline" };
  }
  const body: unknown = await res.json().catch(() => null);
  if (isMe(body)) return { kind: "signed-in", me: body };
  // Signed out (or banned: the server already deleted the session) is {"user": null}.
  const signedOut = typeof body === "object" && body !== null && (body as { user?: unknown }).user === null;
  return signedOut ? { kind: "signed-out" } : { kind: "offline" };
}

/** Thrown when the server refuses a change; `code` is the server's error code. */
export class RequestError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
  ) {
    super(`request failed: ${status} ${code}`);
    this.name = "RequestError";
  }
}

async function post(path: string, csrf: string, body?: unknown): Promise<Response> {
  const res = await call(path, {
    method: "POST",
    headers: { [CSRF_HEADER]: csrf, ...(body ? { "Content-Type": "application/json" } : {}) },
    body: body ? JSON.stringify(body) : undefined,
  });
  if (!res.ok) {
    const err: unknown = await res.json().catch(() => null);
    const code = typeof err === "object" && err && "error" in err ? String(err.error) : "unknown";
    throw new RequestError(res.status, code);
  }
  return res;
}

/** The one-time choice at first sign-in. */
export async function chooseRole(role: "athlete" | "coach", csrf: string): Promise<void> {
  // The answer is the user with the role. Anything else (a network's login page) is not it.
  await readJSON(RequestError, await post("/api/me/role", csrf, { role }));
}

/** Deletes the auth session on the server and clears the cookie. */
export async function signOut(csrf: string): Promise<void> {
  const res = await post("/auth/signout", csrf);
  if (res.status !== 204) throw new RequestError(res.status, "bad_answer");
}

function isMe(v: unknown): v is Me {
  if (typeof v !== "object" || v === null) return false;
  const m = v as Record<string, unknown>;
  const u = m.user as Record<string, unknown> | undefined;
  return (
    typeof m.csrf_token === "string" &&
    typeof u === "object" &&
    u !== null &&
    typeof u.id === "string" &&
    typeof u.email === "string" &&
    typeof u.display_name === "string" &&
    (u.role === null || u.role === "athlete" || u.role === "coach" || u.role === "admin")
  );
}
