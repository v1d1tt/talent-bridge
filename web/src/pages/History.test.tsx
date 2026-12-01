import { memoryHistory } from "@solidjs/router";
import { cleanup, fireEvent, render, within } from "@solidjs/testing-library";
import { afterEach, describe, expect, test, vi } from "vitest";
import { App, makeRouter } from "../App";
import type {
  Comparison,
  HistorySession,
  SessionPage,
  ShotIndex,
  Trend,
} from "../history";
import type { Me } from "../me";

type Reply = () => Promise<Response>;
const json = (status: number, body: unknown) => () =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

/** Stubs fetch by path (with its query). Each path gets a list of replies, used in order; the last one repeats. */
function serve(routes: Record<string, Reply | Reply[]>) {
  const queues = new Map(
    Object.entries(routes).map(([k, v]) => [
      k,
      Array.isArray(v) ? [...v] : [v],
    ]),
  );
  const fetchMock = vi.fn((input: RequestInfo | URL) => {
    const q = queues.get(String(input));
    if (!q)
      return Promise.reject(new Error(`unexpected fetch ${String(input)}`));
    return (q.length > 1 ? q.shift()! : q[0])();
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

const athlete: Me = {
  user: {
    id: "u1",
    email: "asha@example.com",
    display_name: "Asha Rao",
    role: "athlete",
  },
  csrf_token: "csrf-123",
};
const shot = { code: "fast_bowling", name: "Fast bowling" };
const summary = (sessions: number, scored = sessions) => ({
  ...shot,
  sessions,
  scored,
  last_at: "2026-11-29T10:00:00Z",
});

const session = (
  id: string,
  score: number | null,
  at: string,
): HistorySession => ({
  id,
  created_at: at,
  view: "side_on",
  status: score === null ? "not_scored" : "scored",
  score,
  closest: score === null ? null : { player: "Hardik Pandya" },
  top_fault:
    score === null
      ? null
      : {
          phase: "release",
          metric: "front_knee",
          value: 140,
          lo: 158,
          hi: 170,
          size: 1.8,
          weight: 1.5,
        },
  fault_count: score === null ? 0 : 2,
});

const open = (path: string) =>
  render(() => <App router={makeRouter(memoryHistory(path))} />);

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("history page", () => {
  test("a new athlete sees the first innings and a link to analyse a first clip", async () => {
    const fetchMock = serve({
      "/api/me": json(200, athlete),
      "/api/history": json(200, { shots: [], unfiled: 0 } satisfies ShotIndex),
    });
    const { findByRole, getByRole } = open("/history");
    expect(
      await findByRole("heading", { level: 2, name: "First innings" }),
    ).toBeInTheDocument();
    expect(
      getByRole("link", { name: "Analyse your first clip" }),
    ).toHaveAttribute("href", "/analyses/new");
    // Nothing else is fetched for an empty book (the header asks for the athlete's waiting contact requests).
    expect(fetchMock.mock.calls.map(([i]) => String(i)).sort()).toEqual([
      "/api/contact-requests/inbox",
      "/api/history",
      "/api/me",
    ]);
  });

  test("one session: one row, one dot, and a note that the line starts next time", async () => {
    serve({
      "/api/me": json(200, athlete),
      "/api/history": json(200, {
        shots: [summary(1)],
        unfiled: 0,
      } satisfies ShotIndex),
      "/api/history/trend?shot=fast_bowling": json(200, {
        shot,
        points: [
          {
            id: "s1",
            created_at: "2026-11-29T10:00:00Z",
            view: "side_on",
            score: 41,
          },
        ],
        capped: false,
      } satisfies Trend),
      "/api/history/sessions?shot=fast_bowling": json(200, {
        shot,
        sessions: [session("s1", 41, "2026-11-29T10:00:00Z")],
        next: null,
      } satisfies SessionPage),
    });
    const { findByText, getByRole, getByText, getAllByRole, queryByRole } =
      open("/history");
    expect(
      await findByText(
        "One scored session so far. The line starts with your next one.",
      ),
    ).toBeInTheDocument();
    expect(
      getByRole("heading", { name: "Score trend: Fast bowling" }),
    ).toBeInTheDocument();
    const dot = getByRole("link", {
      name: /^Session 1, .*: score 41\. Open it\.$/,
    });
    expect(dot).toHaveAttribute("tabindex", "0"); // keyboard reachable
    for (const a of getAllByRole("link", { name: /^29 Nov 2026/ }))
      expect(a).toHaveAttribute("href", "/analyses/s1");
    const table = getByRole("table", {
      name: "Your sessions of Fast bowling, newest first",
    });
    const rows = within(table).getAllByRole("row");
    expect(rows).toHaveLength(2); // header + one session
    expect(rows[1]).toHaveTextContent("Hardik Pandya");
    expect(rows[1]).toHaveTextContent("✗Front knee at release and 1 more");
    // The trend's table is a closed disclosure whose label says what it does.
    const disclosure = getByText("Show the scores as a table").closest("details");
    expect(disclosure).not.toHaveAttribute("open");
    expect(
      within(disclosure!).getByRole("table", { hidden: true, name: "Scores for Fast bowling, filmed side-on, oldest first" }),
    ).toBeInTheDocument();
    // One shot: no shot tabs. One page: no "older" button.
    expect(
      queryByRole("navigation", { name: "Shots" }),
    ).not.toBeInTheDocument();
    expect(
      queryByRole("button", { name: "Show older sessions" }),
    ).not.toBeInTheDocument();
  });

  test("pages on with the cursor, and two ticked sessions link to compare", async () => {
    serve({
      "/api/me": json(200, athlete),
      "/api/history": json(200, {
        shots: [summary(3, 2)],
        unfiled: 2,
      } satisfies ShotIndex),
      "/api/history/trend?shot=fast_bowling": json(200, {
        shot,
        points: [],
        capped: false,
      } satisfies Trend),
      "/api/history/sessions?shot=fast_bowling": json(200, {
        shot,
        sessions: [
          session("s3", 55, "2026-11-29T12:00:00Z"),
          session("s2", null, "2026-11-29T11:00:00Z"),
        ],
        next: "CURSOR",
      } satisfies SessionPage),
      "/api/history/sessions?shot=fast_bowling&before=CURSOR": json(200, {
        shot,
        sessions: [session("s1", 40, "2026-11-29T10:00:00Z")],
        next: null,
      } satisfies SessionPage),
    });
    const { findByRole, getByRole, getAllByRole, getByText, queryByRole } =
      open("/history");
    const older = await findByRole("button", { name: "Show older sessions" });
    expect(
      getByText(
        "No scored sessions of this shot yet, so there is no line to draw.",
      ),
    ).toBeInTheDocument();
    expect(
      getByText(/2 early sessions were saved before sessions had a shot/),
    ).toBeInTheDocument();
    fireEvent.click(older);
    await vi.waitFor(() => expect(getAllByRole("row")).toHaveLength(4));
    expect(
      queryByRole("button", { name: "Show older sessions" }),
    ).not.toBeInTheDocument();

    // The unscored session has no tick box; the two scored ones do.
    const boxes = getAllByRole("checkbox");
    expect(boxes).toHaveLength(2);
    expect(
      queryByRole("link", { name: "Compare the two sessions" }),
    ).not.toBeInTheDocument();
    fireEvent.click(boxes[0]!);
    fireEvent.click(boxes[1]!);
    await vi.waitFor(() =>
      expect(
        getByRole("link", { name: "Compare the two sessions" }),
      ).toHaveAttribute("href", "/history/compare?a=s3&b=s1"),
    );
  });

  test("a coach has no History link, is told the page is for athletes, and nothing is fetched", async () => {
    const fetchMock = serve({
      "/api/me": json(200, {
        ...athlete,
        user: { ...athlete.user, role: "coach" },
      }),
    });
    const { findByText, queryByRole } = open("/history");
    expect(
      await findByText("Only athletes have a history."),
    ).toBeInTheDocument();
    expect(queryByRole("link", { name: "History" })).not.toBeInTheDocument(); // no nav link for coaches
    expect(fetchMock.mock.calls.map(([i]) => String(i))).toEqual(["/api/me"]);
  });

  test("signed out: asks to sign in, and fetches no history", async () => {
    const fetchMock = serve({ "/api/me": json(200, { user: null }) });
    const { findByText } = open("/history/compare?a=x&b=y");
    expect(
      await findByText("Sign in to see your history."),
    ).toBeInTheDocument();
    expect(fetchMock.mock.calls.map(([i]) => String(i))).toEqual(["/api/me"]);
  });
});

describe("compare page", () => {
  const cmp: Comparison = {
    shot,
    view: "side_on",
    a: {
      id: "s1",
      created_at: "2026-11-20T10:00:00Z",
      score: 40,
      closest: "Hardik Pandya",
    },
    b: {
      id: "s3",
      created_at: "2026-11-29T12:00:00Z",
      score: 55,
      closest: "Andrew Tye",
    },
    score_delta: 15,
    cells: [
      {
        phase: "release",
        metric: "front_knee",
        a: {
          phase: "release",
          metric: "front_knee",
          value: 140,
          seen: true,
          ranged: true,
          lo: 158,
          hi: 170,
          fault: true,
        },
        b: {
          phase: "release",
          metric: "front_knee",
          value: 160,
          seen: true,
          ranged: true,
          lo: 158,
          hi: 170,
          fault: false,
        },
        delta: 20,
        change: "closer",
      },
      {
        phase: "release",
        metric: "trunk_lean",
        a: {
          phase: "release",
          metric: "trunk_lean",
          value: 0,
          seen: false,
          ranged: true,
          lo: 25,
          hi: 35,
          fault: false,
        },
        b: {
          phase: "release",
          metric: "trunk_lean",
          value: 17,
          seen: true,
          ranged: true,
          lo: 25,
          hi: 35,
          fault: false,
        },
        delta: null,
        change: null,
      },
    ],
  };

  test("shows both sessions, older first, with each delta marked", async () => {
    serve({
      "/api/me": json(200, athlete),
      "/api/history/compare?a=s3&b=s1": json(200, cmp),
    });
    const { findByRole, getByText } = open("/history/compare?a=s3&b=s1");
    const table = await findByRole("table", { name: /Release/ });
    const rows = within(table).getAllByRole("row");
    expect(rows[1]).toHaveTextContent("Front knee");
    expect(rows[1]).toHaveTextContent("✗140°");
    expect(rows[1]).toHaveTextContent("+20° closer to the pros");
    expect(rows[2]).toHaveTextContent("not seen");
    expect(rows[2]).toHaveTextContent("–");
    expect(getByText("Score change: +15")).toBeInTheDocument();
    expect(getByText("Closest pro: Hardik Pandya")).toBeInTheDocument();
  });

  test("says why two sessions cannot be compared", async () => {
    serve({
      "/api/me": json(200, athlete),
      "/api/history/compare?a=s1&b=s2": json(422, {
        error: "not_comparable",
        message: "Compare two sessions of the same shot and view.",
      }),
    });
    const { findByText } = open("/history/compare?a=s1&b=s2");
    expect(
      await findByText("Compare two sessions of the same shot and view."),
    ).toBeInTheDocument();
  });
});
