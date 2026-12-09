import { memoryHistory } from "@solidjs/router";
import { cleanup, fireEvent, render } from "@solidjs/testing-library";
import { afterEach, describe, expect, test, vi } from "vitest";
import { App, makeRouter } from "../App";
import type { Me } from "../me";
import type { Inbox, InboxRequest, Sent, SentRequest } from "../scouting";

type Reply = () => Promise<Response>;
const json = (status: number, body: unknown) => () => Promise.resolve(new Response(JSON.stringify(body), { status }));

/** Stubs fetch by method + path. Each gets a list of replies, used in order; the last one repeats. */
function serve(routes: Record<string, Reply | Reply[]>) {
  const queues = new Map(Object.entries(routes).map(([k, v]) => [k, Array.isArray(v) ? [...v] : [v]]));
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const key = `${init?.method ?? "GET"} ${String(input)}`;
    const q = queues.get(key);
    if (!q) return Promise.reject(new Error(`unexpected fetch ${key}`));
    return (q.length > 1 ? q.shift()! : q[0])();
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

const me = (role: "athlete" | "coach"): Me => ({
  user: { id: "u-" + role, email: `${role}@example.com`, display_name: "Asha Rao", role },
  csrf_token: "csrf-123",
});

const open = (path: string) => render(() => <App router={makeRouter(memoryHistory(path))} />);

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const inboxRequest = (over: Partial<InboxRequest> = {}): InboxRequest => ({
  id: "q1",
  coach_name: "Coach Vik",
  message: "Trial on Sunday?",
  state: "pending",
  created_at: "2026-11-29T10:00:00Z",
  decided_at: null,
  contact: null,
  ...over,
});

const sentRequest = (over: Partial<SentRequest> = {}): SentRequest => ({
  id: "q1",
  athlete: null,
  message: "Trial on Sunday?",
  state: "pending",
  created_at: "2026-11-29T10:00:00Z",
  decided_at: null,
  contact: null,
  ...over,
});

const limits = { per_day: 10, last_day: 1, max_pending: 30, pending: 1 };

// A request that changed on the other side (state machine: only pending
// moves, once). The server answers 409; the row must show the new state,
// not keep buttons that can only fail again.
describe("a request that changed elsewhere", () => {
  test("the athlete's Accept on a withdrawn request reloads the row and says why", async () => {
    const pending: Inbox = { pending: 1, requests: [inboxRequest()] };
    const withdrawn: Inbox = { pending: 0, requests: [inboxRequest({ state: "withdrawn", decided_at: "2026-11-30T09:00:00Z" })] };
    // The header reads the inbox too: answer by whether the accept was tried.
    let tried = false;
    serve({
      "GET /api/me": json(200, me("athlete")),
      "GET /api/contact-requests/inbox": () => json(200, tried ? withdrawn : pending)(),
      "POST /api/contact-requests/q1/accept": () => ((tried = true), json(409, { error: "not_pending", message: "This request is already withdrawn." })()),
    });
    const r = open("/requests");
    fireEvent.click(await r.findByRole("button", { name: "Accept" }));
    expect(await r.findByText("This request is already withdrawn.")).toBeInTheDocument();
    expect(await r.findByText("Withdrawn", { selector: ".request-state" })).toBeInTheDocument();
    expect(r.queryByRole("button", { name: "Accept" })).toBeNull();
  });

  test("the coach's Withdraw on a declined request reloads the row and says why", async () => {
    const pending: Sent = { requests: [sentRequest()], limits };
    const declined: Sent = { requests: [sentRequest({ state: "declined", decided_at: "2026-11-30T09:00:00Z" })], limits };
    serve({
      "GET /api/me": json(200, me("coach")),
      "GET /api/contact-requests/sent": [json(200, pending), json(200, declined)],
      "POST /api/contact-requests/q1/withdraw": json(409, { error: "not_pending", message: "This request is already declined." }),
    });
    const r = open("/requests");
    fireEvent.click(await r.findByRole("button", { name: "Withdraw" }));
    expect(await r.findByText("This request is already declined.")).toBeInTheDocument();
    expect(await r.findByText("Declined", { selector: ".request-state" })).toBeInTheDocument();
    expect(r.queryByRole("button", { name: "Withdraw" })).toBeNull();
  });

  test("any other failure keeps the row and asks to try again", async () => {
    const pending: Inbox = { pending: 1, requests: [inboxRequest()] };
    serve({
      "GET /api/me": json(200, me("athlete")),
      "GET /api/contact-requests/inbox": json(200, pending),
      "POST /api/contact-requests/q1/accept": json(500, { error: "internal" }),
    });
    const r = open("/requests");
    fireEvent.click(await r.findByRole("button", { name: "Accept" }));
    expect(await r.findByText(/That did not work/)).toHaveAttribute("role", "alert");
    expect(r.getByRole("button", { name: "Accept" })).not.toBeDisabled();
  });
});

// An address stored before the server refused ? & % # must still not turn the
// mailto: link into a message with a subject, a body or a Cc.
describe("the contact email link", () => {
  test("escapes the part before the @ in both lists", async () => {
    const bad = "a?cc=x&body=hi@example.com";
    const want = "mailto:a%3Fcc%3Dx%26body%3Dhi@example.com";
    serve({
      "GET /api/me": json(200, me("athlete")),
      "GET /api/contact-requests/inbox": json(200, {
        pending: 0,
        requests: [inboxRequest({ state: "accepted", contact: { email: bad, phone: "" } })],
      } satisfies Inbox),
    });
    const a = open("/requests");
    expect((await a.findByRole("link", { name: bad })).getAttribute("href")).toBe(want);
    cleanup();

    serve({
      "GET /api/me": json(200, me("coach")),
      "GET /api/contact-requests/sent": json(200, {
        requests: [sentRequest({ state: "accepted", contact: { email: bad, phone: "", note: "" } })],
        limits,
      } satisfies Sent),
    });
    const c = open("/requests");
    expect((await c.findByRole("link", { name: bad })).getAttribute("href")).toBe(want);
  });
});
