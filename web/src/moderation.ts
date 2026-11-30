// The browser side of reports and the admin's hide and ban (slice 11,
// ADR 0005). Report details and request messages are untrusted text: the
// pages put them in the page as text only, never as HTML.
import { createSignal } from "solid-js";
import { RequestError, type Role } from "./me";
import type { CoachView } from "./profile";

const CSRF_HEADER = "X-CSRF-Token";

/** What a report is about. coach and contact_request take a request id. */
export type ReportTarget = "profile" | "coach" | "contact_request";

/** The fixed reason list (owner, 2026-11-30), in the order the form shows it. */
export const REASONS = [
  "impersonation",
  "harassment",
  "inappropriate",
  "minor_safety",
  "spam",
  "other",
] as const;
export type Reason = (typeof REASONS)[number];

export const MAX_DETAILS = 500;

type UserRef = { id: string; name: string; role: Role | null };

/** One open report in the admin's queue, with its context. */
export type QueueReport = {
  id: string;
  target_type: ReportTarget;
  reason: Reason;
  details: string;
  created_at: string;
  reporter: UserRef;
  subject: UserRef & {
    email?: string;
    banned: boolean;
    hidden: boolean;
    has_profile: boolean;
    open_reports: number;
  };
  request: {
    id: string;
    message: string;
    state: string;
    created_at: string;
  } | null;
  profile: CoachView | null;
};
export type Queue = { reports: QueueReport[]; open: number; next: string | null };

export type Register = {
  hidden: { id: string; name: string; email: string; hidden_at: string }[];
  banned: {
    id: string;
    name: string;
    email: string;
    role: Role | null;
    banned_at: string;
  }[];
  log: {
    id: number;
    action: "dismiss" | "hide" | "unhide" | "ban" | "unban";
    at: string;
    admin: { id: string; name: string };
    subject: { id: string; name: string };
    report_id: string | null;
  }[];
};

/** A refused request; `reason` is the server's plain-English message, when it gave one. */
export class ModerationError extends RequestError {
  constructor(
    status: number,
    code: string,
    readonly reason?: string,
  ) {
    super(status, code);
    this.name = "ModerationError";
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
    throw new ModerationError(
      res.status,
      "error" in b ? String(b.error) : "unknown",
      "message" in b ? String(b.message) : undefined,
    );
  }
  return parsed as T;
}

export const sendReport = (
  b: { target: ReportTarget; id: string; reason: Reason; details: string },
  csrf: string,
) =>
  send<{ id: string; state: "open"; created_at: string }>(
    "POST",
    "/api/reports",
    csrf,
    b,
  );

export const getQueue = (after?: string) =>
  send<Queue>(
    "GET",
    after
      ? `/api/admin/reports?after=${encodeURIComponent(after)}`
      : "/api/admin/reports",
  );

export const getRegister = () =>
  send<Register>("GET", "/api/admin/moderation");

export const actOnReport = (
  id: string,
  action: "dismiss" | "hide" | "ban",
  csrf: string,
) =>
  send<{ report: string; action: string; subject: string }>(
    "POST",
    `/api/admin/reports/${encodeURIComponent(id)}/${action}`,
    csrf,
  );

export const undoOnUser = (
  userID: string,
  action: "unhide" | "unban",
  csrf: string,
) =>
  send<{ action: string; subject: string }>(
    "POST",
    `/api/admin/users/${encodeURIComponent(userID)}/${action}`,
    csrf,
  );

/** Bumped after an admin action, so the header's open count reloads. */
const [queueVersion, setQueueVersion] = createSignal(0);
export { queueVersion };
export const queueChanged = () => setQueueVersion((n) => n + 1);
