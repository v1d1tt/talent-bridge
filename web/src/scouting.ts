// The browser side of the coach's scouting list and contact requests
// (internal/scouting, ADR 0005). An athlete reaches a coach only as a
// CoachView, the public card; contact details come only with an accepted
// request.
import { createSignal } from "solid-js";
import type { CoachView } from "./profile";
import { RequestError } from "./me";

const CSRF_HEADER = "X-CSRF-Token";

export type Option = { code: string; name: string };

/** One athlete in the list. best_score: of the shot filter, or of any shot. */
export type ScoutingRow = {
  athlete: CoachView;
  best_score: number | null;
  shots: { code: string; name: string; best: number }[];
};

export type ScoutingPage = {
  athletes: ScoutingRow[];
  next: string | null;
  options: { age_bands: Option[]; regions: Option[] };
};

/** The filters, as in the page's address. Empty means "any". */
export type Filters = {
  shot: string;
  min: string;
  max: string;
  region: string;
  age_band: string;
};
export const FILTER_KEYS = [
  "shot",
  "min",
  "max",
  "region",
  "age_band",
] as const;

export type RequestState = "pending" | "accepted" | "declined" | "withdrawn";

/** A request the coach sent (GET /api/contact-requests/sent). */
export type SentRequest = {
  id: string;
  athlete: CoachView | null;
  message: string;
  state: RequestState;
  created_at: string;
  decided_at: string | null;
  contact: { email: string; phone: string; note: string } | null;
};
export type Sent = {
  requests: SentRequest[];
  limits: {
    per_day: number;
    max_pending: number;
    pending: number;
    last_day: number;
  };
};

/** A request in the athlete's inbox (GET /api/contact-requests/inbox). */
export type InboxRequest = {
  id: string;
  coach_name: string;
  message: string;
  state: RequestState;
  created_at: string;
  decided_at: string | null;
  contact: { email: string; phone: string } | null;
};
export type Inbox = { requests: InboxRequest[]; pending: number };

/** A refused request; `reason` is the server's plain-English message, when it gave one. */
export class ScoutingError extends RequestError {
  constructor(
    status: number,
    code: string,
    readonly reason?: string,
  ) {
    super(status, code);
    this.name = "ScoutingError";
  }
}

async function send<T>(
  method: string,
  path: string,
  csrf?: string,
  body?: unknown,
): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (csrf) headers[CSRF_HEADER] = csrf;
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const res = await fetch(path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const parsed: unknown = await res.json().catch(() => null);
  if (!res.ok) {
    const b = (typeof parsed === "object" && parsed) || {};
    throw new ScoutingError(
      res.status,
      "error" in b ? String(b.error) : "unknown",
      "message" in b ? String(b.message) : undefined,
    );
  }
  return parsed as T;
}

/** The query string for the filters and an optional page cursor. */
export function scoutingQuery(f: Partial<Filters>, after?: string): string {
  const q = new URLSearchParams();
  for (const k of FILTER_KEYS) {
    const v = f[k]?.trim();
    if (v) q.set(k, v);
  }
  if (after) q.set("after", after);
  return q.toString();
}

export const getScouting = (f: Partial<Filters>, after?: string) => {
  const q = scoutingQuery(f, after);
  return send<ScoutingPage>("GET", q ? `/api/scouting?${q}` : "/api/scouting");
};

export const sendRequest = (
  b: { athlete_id: string; message: string; email: string; phone: string },
  csrf: string,
) =>
  send<{ id: string; state: RequestState; created_at: string }>(
    "POST",
    "/api/contact-requests",
    csrf,
    b,
  );

export const getSent = () => send<Sent>("GET", "/api/contact-requests/sent");
export const getInbox = () => send<Inbox>("GET", "/api/contact-requests/inbox");

export const actOn = (
  id: string,
  action: "accept" | "decline" | "withdraw",
  csrf: string,
) =>
  send<{ id: string; state: RequestState }>(
    "POST",
    `/api/contact-requests/${encodeURIComponent(id)}/${action}`,
    csrf,
  );

/** Bumped after the athlete answers a request, so the header count reloads. */
const [inboxVersion, setInboxVersion] = createSignal(0);
export { inboxVersion };
export const inboxChanged = () => setInboxVersion((n) => n + 1);

/** "30 Nov 2026" in the reader's locale, from an ISO time. */
export function day(iso: string): string {
  return new Date(iso).toLocaleDateString(undefined, {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
}
