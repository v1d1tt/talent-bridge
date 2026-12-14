import { memoryHistory } from "@solidjs/router";
import { cleanup, fireEvent, render } from "@solidjs/testing-library";
import { afterEach, describe, expect, test, vi } from "vitest";
import { App, makeRouter } from "../App";
import type { Me } from "../me";
import type { Queue, QueueReport, Register } from "../moderation";
import type { Inbox } from "../scouting";

type Reply = () => Promise<Response>;
const json = (status: number, body: unknown) => () =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

/** Stubs fetch by method + path. Each gets a list of replies, used in order; the last one repeats. */
function serve(routes: Record<string, Reply | Reply[]>) {
  const queues = new Map(
    Object.entries(routes).map(([k, v]) => [
      k,
      Array.isArray(v) ? [...v] : [v],
    ]),
  );
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const key = `${init?.method ?? "GET"} ${String(input)}`;
    const q = queues.get(key);
    if (!q) return Promise.reject(new Error(`unexpected fetch ${key}`));
    return (q.length > 1 ? q.shift()! : q[0])();
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

const me = (role: "admin" | "athlete" | "coach"): Me => ({
  user: { id: "u-" + role, email: `${role}@example.com`, display_name: "Asha Rao", role },
  csrf_token: "csrf-123",
});

const open = (path: string) =>
  render(() => <App router={makeRouter(memoryHistory(path))} />);

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const report = (over: Partial<QueueReport> = {}): QueueReport => ({
  id: "r1",
  target_type: "contact_request",
  reason: "harassment",
  details: `<img src=x onerror="alert(1)"> keeps messaging`,
  created_at: "2026-11-30T10:00:00Z",
  reporter: { id: "a1", name: "Riya", role: "athlete" },
  subject: {
    id: "c1",
    name: "Coach Vik",
    role: "coach",
    email: "vik@example.com",
    banned: false,
    hidden: false,
    has_profile: false,
    open_reports: 2,
  },
  request: {
    id: "q1",
    message: "<b>Call me</b> tonight",
    state: "pending",
    created_at: "2026-11-29T10:00:00Z",
  },
  profile: null,
  ...over,
});

const emptyRegister: Register = { hidden: [], banned: [], log: [] };

describe("/admin/reports", () => {
  test("shows report text and request messages as text, never as HTML", async () => {
    const queue: Queue = { reports: [report()], open: 1, next: null };
    serve({
      "GET /api/me": json(200, me("admin")),
      "GET /api/admin/reports": json(200, queue),
      "GET /api/admin/moderation": json(200, emptyRegister),
    });
    const r = open("/admin/reports");
    expect(await r.findByText(/keeps messaging/)).toHaveTextContent(
      `<img src=x onerror="alert(1)"> keeps messaging`,
    );
    expect(await r.findByText(/tonight/)).toHaveTextContent("<b>Call me</b> tonight");
    // The markup stayed text: no element was made from it.
    expect(r.container.querySelector("img")).toBeNull();
    expect(r.container.querySelector(".queue b")).toBeNull();
    expect(r.getByText("2 open reports about this user")).toBeInTheDocument();
    // A contact-request report cannot hide a profile.
    expect(r.queryByRole("button", { name: "Hide profile" })).toBeNull();
  });

  test("ban asks to confirm before it acts", async () => {
    const queue: Queue = { reports: [report()], open: 1, next: null };
    const fetchMock = serve({
      "GET /api/me": json(200, me("admin")),
      "GET /api/admin/reports": json(200, queue),
      "GET /api/admin/moderation": json(200, emptyRegister),
      "POST /api/admin/reports/r1/ban": json(200, { report: "r1", action: "ban", subject: "c1" }),
    });
    const r = open("/admin/reports");
    fireEvent.click(await r.findByRole("button", { name: "Ban user" }));
    expect(await r.findByText(/Ban Coach Vik\? They are signed out now/)).toBeInTheDocument();
    const posts = () => fetchMock.mock.calls.filter(([, init]) => init?.method === "POST");
    expect(posts()).toHaveLength(0);
    fireEvent.click(r.getByRole("button", { name: "Yes, ban" }));
    await vi.waitFor(() => expect(posts()).toHaveLength(1));
    const [, init] = posts()[0];
    expect((init?.headers as Record<string, string>)["X-CSRF-Token"]).toBe("csrf-123");
  });

  test("a coach is told the reports are the admin's", async () => {
    serve({
      "GET /api/me": json(200, me("coach")),
    });
    const r = open("/admin/reports");
    expect(await r.findByText("Only the admin can see reports.")).toBeInTheDocument();
  });

  test("signed out, the page asks the admin to sign in to see reports", async () => {
    serve({
      "GET /api/me": json(200, { user: null }),
    });
    const r = open("/admin/reports");
    expect(await r.findByText(/Sign in as the admin to see reports\./)).toBeInTheDocument();
    expect(r.queryByText(/reference register/)).toBeNull();
  });
});

describe("Report on the athlete's inbox", () => {
  const inbox: Inbox = {
    pending: 1,
    requests: [
      {
        id: "q1",
        coach_name: "Coach Vik",
        message: "Trial on Sunday?",
        state: "pending",
        created_at: "2026-11-29T10:00:00Z",
        decided_at: null,
        contact: null,
      },
    ],
  };

  test("reports the message, with the reason and the details", async () => {
    const fetchMock = serve({
      "GET /api/me": json(200, me("athlete")),
      "GET /api/contact-requests/inbox": json(200, inbox),
      "POST /api/reports": json(201, { id: "r9", state: "open", created_at: "2026-11-30T10:00:00Z" }),
    });
    const r = open("/requests");
    fireEvent.click(await r.findByRole("button", { name: "Report" }));
    expect(await r.findByRole("heading", { name: "Report the request from Coach Vik" })).toBeInTheDocument();
    fireEvent.click(r.getByLabelText("This message"));
    fireEvent.change(r.getByLabelText("Reason"), { target: { value: "harassment" } });
    fireEvent.input(r.getByLabelText(/More details/), { target: { value: "Late at night." } });
    fireEvent.click(r.getByRole("button", { name: "Send report" }));
    expect(await r.findByText("Reported. The admin will review it.")).toBeInTheDocument();
    const post = fetchMock.mock.calls.find(([, init]) => init?.method === "POST");
    expect(JSON.parse(String(post?.[1]?.body))).toEqual({
      target: "contact_request",
      id: "q1",
      reason: "harassment",
      details: "Late at night.",
    });
  });

  test("a second report of the same thing ends in the same 'Reported' state", async () => {
    serve({
      "GET /api/me": json(200, me("athlete")),
      "GET /api/contact-requests/inbox": json(200, inbox),
      "POST /api/reports": json(409, { error: "already_reported", message: "You already reported this." }),
    });
    const r = open("/requests");
    fireEvent.click(await r.findByRole("button", { name: "Report" }));
    fireEvent.change(await r.findByLabelText("Reason"), { target: { value: "spam" } });
    fireEvent.click(r.getByRole("button", { name: "Send report" }));
    expect(await r.findByText("Reported. The admin will review it.")).toBeInTheDocument();
  });

  // Bad network (docs/testing/bad-network.md): a write answered by a
  // network's login page is not done, and what was typed stays.
  test("a report answered by a network login page is not shown as sent", async () => {
    serve({
      "GET /api/me": json(200, me("athlete")),
      "GET /api/contact-requests/inbox": json(200, inbox),
      "POST /api/reports": () => Promise.resolve(new Response("<!doctype html>", { status: 200 })),
    });
    const r = open("/requests");
    fireEvent.click(await r.findByRole("button", { name: "Report" }));
    fireEvent.change(await r.findByLabelText("Reason"), { target: { value: "spam" } });
    fireEvent.input(r.getByLabelText(/More details/), { target: { value: "Late at night." } });
    fireEvent.click(r.getByRole("button", { name: "Send report" }));
    expect(await r.findByText(/was not sent|did not/i)).toHaveAttribute("role", "alert");
    expect(r.queryByText("Reported. The admin will review it.")).toBeNull();
    expect(r.getByLabelText(/More details/)).toHaveValue("Late at night.");
  });

  test("a refused report shows the server's reason", async () => {
    serve({
      "GET /api/me": json(200, me("athlete")),
      "GET /api/contact-requests/inbox": json(200, inbox),
      "POST /api/reports": json(429, {
        error: "report_limit",
        message: "You can send 10 reports in 24 hours. Try again later.",
      }),
    });
    const r = open("/requests");
    fireEvent.click(await r.findByRole("button", { name: "Report" }));
    fireEvent.change(await r.findByLabelText("Reason"), { target: { value: "spam" } });
    fireEvent.click(r.getByRole("button", { name: "Send report" }));
    // The alert line is in the page from the start (empty), so wait for its words.
    expect(await r.findByText(/You can send 10 reports in 24 hours/)).toHaveAttribute("role", "alert");
  });
});

// A report changes state once (open -> dismissed | actioned). A ban on one
// report actions the subject's other reports too, so another row on the
// open page may already be closed: the server answers 404, and the page
// must reload instead of keeping buttons that can only fail again.
describe("a report that changed meanwhile", () => {
  test("dismiss on a report that is no longer open reloads the queue and says why", async () => {
    let tried = false;
    serve({
      "GET /api/me": json(200, me("admin")),
      "GET /api/admin/reports": () =>
        json(200, tried ? { reports: [], open: 0, next: null } : { reports: [report()], open: 1, next: null })(),
      "GET /api/admin/moderation": json(200, emptyRegister),
      "POST /api/admin/reports/r1/dismiss": () => (
        (tried = true),
        json(404, { error: "not_found", message: "There is no open report with this id. Reload the page." })()
      ),
    });
    const r = open("/admin/reports");
    fireEvent.click(await r.findByRole("button", { name: "Dismiss" }));
    expect(await r.findByText("This changed meanwhile. The page now shows what is current.")).toHaveAttribute("role", "status");
    await vi.waitFor(() => expect(r.queryByRole("button", { name: "Dismiss" })).toBeNull());
    expect(r.queryByRole("alert")).toBeNull();
  });

  test("any other failure keeps the row and asks to try again", async () => {
    serve({
      "GET /api/me": json(200, me("admin")),
      "GET /api/admin/reports": json(200, { reports: [report()], open: 1, next: null }),
      "GET /api/admin/moderation": json(200, emptyRegister),
      "POST /api/admin/reports/r1/dismiss": json(500, { error: "internal" }),
    });
    const r = open("/admin/reports");
    fireEvent.click(await r.findByRole("button", { name: "Dismiss" }));
    expect(await r.findByText(/That did not work/)).toHaveAttribute("role", "alert");
    expect(r.getByRole("button", { name: "Dismiss" })).not.toBeDisabled();
  });
});
