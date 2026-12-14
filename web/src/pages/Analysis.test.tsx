import { memoryHistory } from "@solidjs/router";
import { cleanup, fireEvent, render } from "@solidjs/testing-library";
import { afterEach, describe, expect, test, vi } from "vitest";
import { App, makeRouter } from "../App";
import type { Analysis } from "../analyses";
import type { Coaching } from "../coach";
import type { Me } from "../me";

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

const me: Me = {
  user: { id: "u1", email: "a@example.com", display_name: "Asha Rao", role: "athlete" },
  csrf_token: "csrf-123",
};

const open = (path: string) => render(() => <App router={makeRouter(memoryHistory(path))} />);

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const fault = { phase: "release", metric: "front_knee", value: 120, lo: 150, hi: 175, size: 3, weight: 1 };

/** A scored analysis whose coaching has not run yet. */
const scored: Analysis = {
  id: "a1",
  created_at: "2026-11-30T10:00:00Z",
  fps: 30,
  frame_count: 90,
  duration_s: 3,
  pose_sequence: { fps: 30, width: 640, height: 360, frames: [] },
  key_frames_on: false,
  key_frames: [],
  status: "scored",
  shot: { code: "fast_bowling", name: "Fast bowling" },
  view: "side_on",
  handedness: "right",
  score: 61,
  phases: { back_foot_contact: 10, front_foot_contact: 20, release: 30 },
  closest: { id: "r1", player: "Pro One", cost: 9.5 },
  sheet: [{ phase: "release", metric: "front_knee", value: 120, seen: true, ranged: true, lo: 150, hi: 175, fault: true }],
  faults: [fault],
  plate: null,
  coaching: null,
};

const coaching: Coaching = {
  source: "agent",
  model: "gemini",
  reply: { summary: "One thing first.", fix_first: { fault: "release.front_knee", note: "Brace the front knee at release." }, others: [] },
  drills: [{ fault: "release.front_knee", drills: [{ code: "d1", name: "Wall brace", description: "Land against a wall.", dose: "3 sets of 6" }] }],
  created_at: "2026-11-30T10:01:00Z",
};

// The coach note's states on the page: writing -> ready | failed, and
// failed -> writing again on Try again. A failed request is not a
// template note: it must say it did not load and offer a retry.
describe("the coach note", () => {
  test("a failed request says so, is not labelled as the standard note, and Try again loads it", async () => {
    const fetchMock = serve({
      "GET /api/me": json(200, me),
      "GET /api/contact-requests/inbox": json(200, { pending: 0, requests: [] }),
      "GET /api/analyses/a1": json(200, scored),
      "POST /api/analyses/a1/coach": [json(500, { error: "internal" }), json(200, { coaching })],
    });
    const r = open("/analyses/a1");
    expect(await r.findByText("The coach's note did not load.")).toHaveAttribute("role", "alert");
    expect(r.queryByText(/Standard note/)).toBeNull();
    fireEvent.click(r.getByRole("button", { name: "Try again" }));
    expect(await r.findByText("Brace the front knee at release.")).toBeInTheDocument();
    expect(r.getByText("Wall brace")).toBeInTheDocument();
    expect(r.queryByText("The coach's note did not load.")).toBeNull();
    const posts = fetchMock.mock.calls.filter(([url, init]) => init?.method === "POST" && String(url).endsWith("/coach"));
    expect(posts).toHaveLength(2);
  });

  test("a stored template note keeps its label", async () => {
    serve({
      "GET /api/me": json(200, me),
      "GET /api/contact-requests/inbox": json(200, { pending: 0, requests: [] }),
      "GET /api/analyses/a1": json(200, {
        ...scored,
        coaching: { ...coaching, source: "fallback", reason: "timeout", model: undefined },
      }),
    });
    const r = open("/analyses/a1");
    expect(await r.findByText(/Standard note/)).toBeInTheDocument();
    expect(r.queryByRole("button", { name: "Try again" })).toBeNull();
  });
});

// Bad network (docs/testing/bad-network.md).
describe("a saved analysis on a bad network", () => {
  const base = {
    "GET /api/me": json(200, me),
    "GET /api/contact-requests/inbox": json(200, { pending: 0, requests: [] }),
  };
  const done: Analysis = { ...scored, coaching };

  test("a link to a deleted analysis says so and leads back to the history", async () => {
    serve({ ...base, "GET /api/analyses/a1": json(404, { error: "not_found" }) });
    const r = open("/analyses/a1");
    expect(await r.findByText("This analysis does not exist, or it is not yours.")).toBeInTheDocument();
    expect(r.getByRole("link", { name: "See your history" })).toHaveAttribute("href", "/history");
  });

  test("delete sent again after a lost reply: already deleted is deleted", async () => {
    serve({
      ...base,
      "GET /api/analyses/a1": json(200, done),
      "DELETE /api/analyses/a1": [() => Promise.reject(new TypeError("Failed to fetch")), json(404, { error: "not_found" })],
    });
    const r = open("/analyses/a1");
    fireEvent.click(await r.findByRole("button", { name: "Delete this analysis" }));
    fireEvent.click(await r.findByRole("button", { name: "Yes, delete it" }));
    expect(await r.findByText(/not deleted/)).toBeInTheDocument();
    fireEvent.click(r.getByRole("button", { name: "Delete this analysis" }));
    fireEvent.click(await r.findByRole("button", { name: "Yes, delete it" }));
    expect(await r.findByText("The analysis is deleted.", { exact: false })).toBeInTheDocument();
  });

  test("a picture that does not load keeps its place, with its description", async () => {
    serve({
      ...base,
      "GET /api/analyses/a1": json(200, {
        ...done,
        key_frames_on: true,
        key_frames: [{ frame_index: 4, state: "uploaded", url: "https://blob.example/gone.jpg" }],
      }),
    });
    const r = open("/analyses/a1");
    fireEvent.error(await r.findByRole("img", { name: /Still picture of frame 5/ }));
    await vi.waitFor(() => expect(r.getByRole("img", { name: /Still picture of frame 5/ })).toHaveTextContent("Picture did not load"));
  });
});
