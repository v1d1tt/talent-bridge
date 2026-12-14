import { cleanup, fireEvent, render, within } from "@solidjs/testing-library";
import { afterEach, describe, expect, test, vi } from "vitest";
import { memoryHistory } from "@solidjs/router";
import { App, makeRouter } from "./App";
import type { HealthReport } from "./health";
import type { Me } from "./me";

const up: HealthReport = { status: "ok", version: "abc1234", database: { status: "up", latency_ms: 42, schema_version: 1 } };
const down: HealthReport = { status: "degraded", version: "abc1234", database: { status: "down", latency_ms: 10000, schema_version: 0 } };

type Reply = () => Promise<Response>;

/**
 * Stubs fetch by path. Each path gets a list of replies, used in order; the
 * last one repeats. /api/me answers {"user": null} (signed out) unless a test sets it.
 */
function serve(routes: Record<string, Reply | Reply[]> = {}) {
  const queues = new Map(Object.entries(routes).map(([k, v]) => [k, Array.isArray(v) ? [...v] : [v]]));
  if (!queues.has("/api/me")) queues.set("/api/me", [json(200, { user: null })]);
  const fetchMock = vi.fn((input: RequestInfo | URL, _init?: RequestInit) => {
    const path = String(input);
    const q = queues.get(path);
    if (!q) return Promise.reject(new Error(`unexpected fetch ${path}`));
    return (q.length > 1 ? q.shift()! : q[0])();
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}
const json = (status: number, body: unknown) => () => Promise.resolve(new Response(JSON.stringify(body), { status }));
const noContent = () => Promise.resolve(new Response(null, { status: 204 }));
const networkError = () => Promise.reject(new TypeError("Failed to fetch"));
const callsTo = (fetchMock: ReturnType<typeof serve>, path: string) =>
  fetchMock.mock.calls.filter(([input]) => String(input) === path);

const me = (role: Me["user"]["role"]): Me => ({
  user: { id: "u1", email: "asha@example.com", display_name: "Asha Rao", role },
  csrf_token: "csrf-123",
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("home page", () => {
  test("says what the app does, links to Settings, and calls only /api/me", async () => {
    const fetchMock = serve();
    const { findByRole, getByRole, queryByText } = render(() => <App router={makeRouter(memoryHistory("/"))} />);
    expect(await findByRole("heading", { level: 1, name: /scored against the pros/ })).toBeInTheDocument();
    expect(getByRole("link", { name: "Settings" })).toHaveAttribute("href", "/settings");
    expect(queryByText("System status")).not.toBeInTheDocument();
    expect(fetchMock.mock.calls.map(([input]) => String(input))).toEqual(["/api/me"]);
  });

  // UI pass: the home page shows the mechanism before sign-in (a labelled
  // synthetic sheet) and offers the one next step for who is here.
  test("signed out: a synthetic scored sheet, and sign in as the next step", async () => {
    serve();
    const { findByRole, getByRole, getByText } = render(() => <App router={makeRouter(memoryHistory("/"))} />);
    expect(await findByRole("link", { name: "Sign in to analyse a clip" })).toHaveAttribute("href", "/signin");
    expect(getByText("Synthetic example")).toBeInTheDocument();
    expect(getByRole("table", { name: /example sheet/ })).toBeInTheDocument();
    expect(getByRole("heading", { name: "Fix first: Front knee at release" })).toBeInTheDocument();
  });

  test("an athlete's next step is a new analysis; a coach's is the scouting list", async () => {
    serve({ "/api/me": json(200, me("athlete")) });
    const athlete = render(() => <App router={makeRouter(memoryHistory("/"))} />);
    expect(await athlete.findByRole("link", { name: "Start a new analysis" })).toHaveAttribute("href", "/analyses/new");
    cleanup();
    serve({ "/api/me": json(200, me("coach")) });
    const coach = render(() => <App router={makeRouter(memoryHistory("/"))} />);
    expect(await coach.findByRole("link", { name: "Open the scouting list" })).toHaveAttribute("href", "/scouting");
  });

  test("an unknown path shows a not-found page", async () => {
    serve();
    const { findByRole } = render(() => <App router={makeRouter(memoryHistory("/nope"))} />);
    expect(await findByRole("heading", { level: 1, name: "Page not found" })).toBeInTheDocument();
  });
});

describe("settings page: system status", () => {
  test("shows a connected database with latency and schema version", async () => {
    serve({ "/api/health": json(200, up) });
    const { findByText, getByText } = render(() => <App router={makeRouter(memoryHistory("/settings"))} />);
    expect(await findByText("Connected")).toBeInTheDocument();
    expect(getByText("42 ms")).toBeInTheDocument();
    expect(getByText("Migration 1")).toBeInTheDocument();
    expect(getByText("abc1234")).toBeInTheDocument();
    expect(getByText("All parts are connected.")).toBeInTheDocument();
  });

  test("the pose benchmark link (a developer tool) shows only to the admin", async () => {
    serve({ "/api/health": json(200, up), "/api/me": json(200, me("athlete")) });
    const athlete = render(() => <App router={makeRouter(memoryHistory("/settings"))} />);
    expect(await athlete.findByText("Connected")).toBeInTheDocument();
    expect(athlete.queryByRole("link", { name: "Pose model benchmark" })).not.toBeInTheDocument();
    cleanup();
    serve({ "/api/health": json(200, up), "/api/me": json(200, me("admin")), "/api/admin/reports": json(200, { open: 0, reports: [] }) });
    const admin = render(() => <App router={makeRouter(memoryHistory("/settings"))} />);
    expect(await admin.findByRole("link", { name: "Pose model benchmark" })).toHaveAttribute("href", "/lab/pose-benchmark");
  });

  test("shows a fault mark when the database is down, and the server as answering", async () => {
    serve({ "/api/health": json(503, down) });
    const { findByText, getByText } = render(() => <App router={makeRouter(memoryHistory("/settings"))} />);
    expect(await findByText(/cannot reach the database/)).toBeInTheDocument();
    expect(getByText("Answering")).toBeInTheDocument();
    expect(getByText("Not measured")).toBeInTheDocument();
  });

  test("shows the server as not reachable, and Check again retries", async () => {
    const fetchMock = serve({ "/api/health": [networkError, json(200, up)] });
    const { findByText, findByRole } = render(() => <App router={makeRouter(memoryHistory("/settings"))} />);
    expect(await findByText(/did not answer/)).toBeInTheDocument();

    fireEvent.click(await findByRole("button", { name: "Check again" }));
    expect(await findByText("Connected")).toBeInTheDocument();
    expect(callsTo(fetchMock, "/api/health")).toHaveLength(2);
  });

  test("Check again refreshes a good report", async () => {
    const fetchMock = serve({ "/api/health": [json(200, up), json(503, down)] });
    const { findByText, findByRole } = render(() => <App router={makeRouter(memoryHistory("/settings"))} />);
    expect(await findByText("Connected")).toBeInTheDocument();

    fireEvent.click(await findByRole("button", { name: "Check again" }));
    expect(await findByText(/cannot reach the database/)).toBeInTheDocument();
    expect(callsTo(fetchMock, "/api/health")).toHaveLength(2);
  });
});

describe("header", () => {
  test("signed out: shows Settings and Sign in", async () => {
    serve();
    const { findByRole } = render(() => <App router={makeRouter(memoryHistory("/"))} />);
    expect(await findByRole("link", { name: "Sign in" })).toHaveAttribute("href", "/signin");
    expect(await findByRole("link", { name: "Settings" })).toBeInTheDocument();
  });

  test("signed in: shows the name and role, and Sign out sends the CSRF token", async () => {
    const fetchMock = serve({
      "/api/me": [json(200, me("coach")), json(200, { user: null })],
      "/auth/signout": noContent,
    });
    const { findByText, findByRole, getByText } = render(() => <App router={makeRouter(memoryHistory("/"))} />);
    expect(await findByText("Asha Rao")).toBeInTheDocument();
    expect(getByText("Coach")).toBeInTheDocument();

    fireEvent.click(await findByRole("button", { name: "Sign out" }));
    expect(await findByRole("link", { name: "Sign in" })).toBeInTheDocument();
    const [call] = callsTo(fetchMock, "/auth/signout");
    expect(call?.[1]?.method).toBe("POST");
    expect(new Headers(call?.[1]?.headers).get("X-CSRF-Token")).toBe("csrf-123");
  });
});

// State-machine pass (B8): the server sends a new user to /welcome once.
// A user who left before choosing must still find the way back.
describe("header: a user with no role yet", () => {
  test("shows a link to the role choice", async () => {
    serve({ "/api/me": json(200, me(null)) });
    const { findByRole } = render(() => <App router={makeRouter(memoryHistory("/"))} />);
    // The header has it on every page (the home page also offers it as its next step).
    const nav = await findByRole("navigation", { name: "Main" });
    expect(await within(nav).findByRole("link", { name: "Choose your role" })).toHaveAttribute("href", "/welcome");
  });

  test("a user with a role has no such link", async () => {
    serve({ "/api/me": json(200, me("athlete")), "/api/contact-requests/inbox": json(200, { pending: 0, requests: [] }) });
    const { findByRole, queryByRole } = render(() => <App router={makeRouter(memoryHistory("/"))} />);
    expect(await within(await findByRole("navigation", { name: "Main" })).findByText("Athlete")).toBeInTheDocument();
    expect(queryByRole("link", { name: "Choose your role" })).toBeNull();
  });
});

// State-machine pass (B7): the auth session on the page is signed-in,
// signed-out or offline. When /api/me does not answer (a cold start, the
// database waking up), the pages used to say "Sign in" to a signed-in user.
describe("offline: the server did not answer", () => {
  test("a page says the server is not reachable, not 'sign in', and Try again recovers", async () => {
    const fetchMock = serve({
      "/api/me": [networkError, json(200, me("athlete"))],
      "/api/contact-requests/inbox": json(200, { pending: 0, requests: [] }),
      "/api/history": json(200, { shots: [], sessions: [], next: null }),
    });
    const { findByText, findByRole, queryByText, queryByRole } = render(() => <App router={makeRouter(memoryHistory("/history"))} />);
    expect(await findByText("Server not reachable")).toBeInTheDocument();
    expect(queryByText(/Sign in to see your history/)).toBeNull();
    expect(queryByRole("link", { name: "Sign in" })).toBeNull();
    fireEvent.click(await findByRole("button", { name: "Try again" }));
    expect(await findByText("Asha Rao")).toBeInTheDocument();
    expect(queryByText("Server not reachable")).toBeNull();
    expect(callsTo(fetchMock, "/api/me").length).toBe(2);
  });

  test("a 503 while the database wakes up is offline too", async () => {
    serve({ "/api/me": json(503, { error: "unavailable" }) });
    const { findByText } = render(() => <App router={makeRouter(memoryHistory("/requests"))} />);
    expect(await findByText("Server not reachable")).toBeInTheDocument();
  });

  test("it tries again by itself while offline", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const fetchMock = serve({
        "/api/me": [networkError, json(200, me("coach"))],
      });
      const { findByText } = render(() => <App router={makeRouter(memoryHistory("/requests"))} />);
      expect(await findByText("Server not reachable")).toBeInTheDocument();
      await vi.advanceTimersByTimeAsync(6_000);
      expect(await findByText("Asha Rao")).toBeInTheDocument();
      expect(callsTo(fetchMock, "/api/me").length).toBe(2);
    } finally {
      vi.useRealTimers();
    }
  });

  test("the home page still shows, with the notice", async () => {
    serve({ "/api/me": networkError });
    const { findByText, getByRole } = render(() => <App router={makeRouter(memoryHistory("/"))} />);
    expect(await findByText("Server not reachable")).toBeInTheDocument();
    expect(getByRole("heading", { level: 1 })).toBeInTheDocument();
  });

  test("signed out is still signed out", async () => {
    serve();
    const { findByText, queryByText } = render(() => <App router={makeRouter(memoryHistory("/history"))} />);
    expect(await findByText(/Sign in to see your history/)).toBeInTheDocument();
    expect(queryByText("Server not reachable")).toBeNull();
  });
});

describe("sign-in page", () => {
  test("links to the server's Google start, outside the router", async () => {
    serve();
    const { findByRole } = render(() => <App router={makeRouter(memoryHistory("/signin"))} />);
    const google = await findByRole("link", { name: "Sign in with Google" });
    expect(google).toHaveAttribute("href", "/auth/google/start");
    expect(google).toHaveAttribute("target", "_self");
  });

  test.each([
    ["banned", "This account cannot sign in. The admin blocked it."],
    ["cancelled", "Sign-in was cancelled. Try again when you are ready."],
    ["something-new", "Google sign-in did not complete. Try again."],
  ])("explains error=%s", async (code, text) => {
    serve();
    const { findByRole } = render(() => <App router={makeRouter(memoryHistory(`/signin?error=${code}`))} />);
    expect(await findByRole("alert")).toHaveTextContent(text);
  });
});

describe("welcome page: role choice", () => {
  test("needs a choice, then saves it with the CSRF token and goes home", async () => {
    const fetchMock = serve({
      "/api/me": [json(200, me(null)), json(200, me("athlete"))],
      "/api/me/role": json(200, me("athlete")),
    });
    const { findByRole, findByText, getByRole } = render(() => <App router={makeRouter(memoryHistory("/welcome"))} />);
    expect(await findByText("Welcome, Asha Rao. Choose how you use Talent-Bridge.")).toBeInTheDocument();

    fireEvent.click(getByRole("button", { name: "Continue" }));
    expect(await findByText("Choose athlete or coach first.")).toBeInTheDocument();
    expect(callsTo(fetchMock, "/api/me/role")).toHaveLength(0);

    fireEvent.click(getByRole("radio", { name: /Athlete/ }));
    fireEvent.click(getByRole("button", { name: "Continue" }));
    expect(await findByRole("heading", { level: 1, name: /scored against the pros/ })).toBeInTheDocument();
    const [call] = callsTo(fetchMock, "/api/me/role");
    expect(call?.[1]?.body).toBe(JSON.stringify({ role: "athlete" }));
    expect(new Headers(call?.[1]?.headers).get("X-CSRF-Token")).toBe("csrf-123");
  });

  test("a user with a role sees it instead of the form", async () => {
    serve({ "/api/me": json(200, me("coach")) });
    const { findByText, queryByRole } = render(() => <App router={makeRouter(memoryHistory("/welcome"))} />);
    expect(await findByText("Your role is Coach.")).toBeInTheDocument();
    expect(queryByRole("radio")).not.toBeInTheDocument();
  });

  test("signed out: asks to sign in first", async () => {
    serve();
    const { findByText } = render(() => <App router={makeRouter(memoryHistory("/welcome"))} />);
    expect(await findByText("Sign in first, then choose your role.")).toBeInTheDocument();
  });
});

describe("reference register (admin)", () => {
  const gate = (shot: string, name: string, discipline: "batting" | "bowling", view: "side_on" | "front_on", references: number, legacy = 0) => ({
    shot, shot_name: name, discipline, view, references, legacy_references: legacy, lopo_passed: false, lopo_run_at: null, enabled: false,
  });
  const gates = {
    min_references: 3,
    gates: [
      gate("fast_bowling", "Fast bowling", "bowling", "side_on", 3),
      gate("fast_bowling", "Fast bowling", "bowling", "front_on", 0, 6),
      gate("pull", "Pull", "batting", "side_on", 1),
      gate("pull", "Pull", "batting", "front_on", 0),
    ],
  };
  const ref = (id: string, player: string, source: string, origin: "browser" | "legacy_csv") => ({
    id, shot: "pull", shot_name: "Pull", discipline: "batting", view: "side_on", player, handedness: "right",
    source, origin, fps: 30, frame_count: 60, duration_s: 2, created_at: "2026-11-28T06:00:00Z",
  });

  test("a coach is told the page is admin only, and nothing admin is fetched", async () => {
    const fetchMock = serve({ "/api/me": json(200, me("coach")) });
    const { findByText, queryByRole } = render(() => <App router={makeRouter(memoryHistory("/admin/references"))} />);
    expect(await findByText("Only the admin can see the reference register.")).toBeInTheDocument();
    expect(queryByRole("link", { name: "References" })).not.toBeInTheDocument();
    expect(fetchMock.mock.calls.map(([input]) => String(input))).toEqual(["/api/me"]);
  });

  test("the admin sees the gates with a needs-3+ mark, old CSVs apart, and the register", async () => {
    serve({
      "/api/me": json(200, me("admin")),
      "/api/admin/shot-gates": json(200, gates),
      "/api/admin/references": json(200, {
        references: [
          ref("r1", "Rohit Sharma", "2026 hackathon CSV Rohit_Pull_Shot.csv; source video unknown", "legacy_csv"),
          ref("r2", "Test Pro", "https://example.com/clip", "browser"),
          ref("r3", "Sneaky", "javascript:alert(1)", "browser"),
        ],
      }),
    });
    const { findByRole, getByRole, getByText } = render(() => <App router={makeRouter(memoryHistory("/admin/references"))} />);
    expect(await findByRole("heading", { level: 1, name: "Reference register" })).toBeInTheDocument();
    expect(await findByRole("link", { name: "References" })).toHaveAttribute("href", "/admin/references");

    const fast = await findByRole("row", { name: /Fast bowling/ });
    expect(fast).toHaveTextContent("3 references");
    expect(fast).toHaveTextContent("ready for the test");
    expect(fast).toHaveTextContent("0 references");
    expect(fast).toHaveTextContent("needs 3+");
    expect(fast).toHaveTextContent("+6 old CSV, not counted");
    expect(getByRole("row", { name: /^Pull/ })).toHaveTextContent("1 reference");

    // The register: an http(s) source is a link; any other text is not.
    expect(await findByRole("row", { name: /Rohit Sharma/ })).toHaveTextContent("old CSV");
    expect(getByRole("link", { name: "https://example.com/clip" })).toHaveAttribute("rel", "noopener noreferrer nofollow");
    expect(getByText("javascript:alert(1)").closest("a")).toBeNull();
    expect(getByRole("link", { name: "Stick figure: Test Pro, Pull" })).toHaveAttribute("href", "/admin/references/r2");

    // The form offers the shots from the gates, grouped by discipline.
    const select = getByRole("combobox", { name: /Shot/ }) as HTMLSelectElement;
    expect([...select.options].map((o) => o.value)).toEqual(["", "fast_bowling", "pull"]);
  });

  test("the admin deletes a reference after confirming, and the register loads again", async () => {
    const fetchMock = serve({
      "/api/me": json(200, me("admin")),
      "/api/admin/shot-gates": json(200, gates),
      "/api/admin/references": [
        json(200, { references: [ref("r2", "Test Pro", "https://example.com/clip", "browser")] }),
        json(200, { references: [] }),
      ],
      "/api/admin/references/r2": noContent,
    });
    const confirm = vi.fn(() => false);
    vi.stubGlobal("confirm", confirm);
    const { findByRole, findByText } = render(() => <App router={makeRouter(memoryHistory("/admin/references"))} />);
    const del = await findByRole("button", { name: "Delete: Test Pro, Pull" });

    // Cancelled: nothing is sent.
    fireEvent.click(del);
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("Test Pro (Pull)"));
    expect(callsTo(fetchMock, "/api/admin/references/r2")).toHaveLength(0);

    confirm.mockReturnValue(true);
    fireEvent.click(del);
    expect(await findByText("No references yet. Add the first one above.")).toBeInTheDocument();
    const [[, init]] = callsTo(fetchMock, "/api/admin/references/r2");
    expect(init?.method).toBe("DELETE");
    expect((init?.headers as Record<string, string>)["X-CSRF-Token"]).toBe("csrf-123");
  });

  test("saving needs a read clip first", async () => {
    const fetchMock = serve({
      "/api/me": json(200, me("admin")),
      "/api/admin/shot-gates": json(200, gates),
      "/api/admin/references": json(200, { references: [] }),
    });
    const { findByRole, getByRole } = render(() => <App router={makeRouter(memoryHistory("/admin/references"))} />);
    const form = (await findByRole("button", { name: "Save reference" })).closest("form")!;
    fireEvent.submit(form);
    expect(await findByRole("alert")).toHaveTextContent("Choose a pro clip first.");
    expect(getByRole("button", { name: "Save reference" })).toBeEnabled();
    expect(fetchMock.mock.calls.filter(([, init]) => init?.method === "POST")).toEqual([]);
  });
});

describe("scored analysis page", () => {
  // A synthetic scored analysis, shaped like GET /api/analyses/{id}.
  const skeleton = Array.from({ length: 33 }, (_, l) => [l / 40, l / 20 - 1, 1]);
  const scored = {
    id: "a1",
    created_at: "2026-11-29T10:00:00Z",
    fps: 30,
    frame_count: 30,
    duration_s: 1,
    pose_sequence: { fps: 30, width: 1280, height: 720, frames: [] },
    key_frames_on: false,
    key_frames: [],
    status: "scored",
    shot: { code: "fast_bowling", name: "Fast bowling (fast and medium pace)" },
    view: "side_on",
    handedness: "right",
    score: 62,
    phases: { back_foot_contact: 5, front_foot_contact: 10, release: 20 },
    closest: { id: "r1", player: "Test Pro", cost: 9.4 },
    sheet: [
      { phase: "back_foot_contact", metric: "trunk_lean", value: -4, seen: true, ranged: true, lo: -7, hi: -1, fault: false },
      { phase: "release", metric: "front_knee", value: 124, seen: true, ranged: true, lo: 158, hi: 170, fault: true },
      { phase: "release", metric: "bowling_elbow", value: 61, seen: false, ranged: true, lo: 172, hi: 177, fault: false },
    ],
    faults: [{ phase: "release", metric: "front_knee", value: 124, lo: 158, hi: 170, size: 2.4, weight: 1.5 }],
    plate: ["back_foot_contact", "front_foot_contact", "release"].map((phase) => ({ phase, athlete: skeleton, pro: skeleton })),
  };

  test("shows the total, the closest pro, the sheet marks, the fix-first note and the known limits", async () => {
    serve({ "/api/analyses/a1": json(200, scored) });
    const { findByText, getByRole, getAllByRole, getByText } = render(() => (
      <App router={makeRouter(memoryHistory("/analyses/a1"))} />
    ));
    expect(await findByText("62")).toBeInTheDocument();
    expect(getByRole("heading", { name: "Closest pro: Test Pro" })).toBeInTheDocument();
    expect(getByText(/joint angles were 9.4° from this pro's/)).toBeInTheDocument();
    expect(getByText(/Known limits/)).toBeInTheDocument();
    const sheet = getByRole("table");
    expect(sheet).toHaveTextContent("124°");
    expect(sheet).toHaveTextContent("pros 158–170°");
    expect(sheet).toHaveTextContent("pros −7 to −1°");
    expect(getAllByRole("cell", { name: "not read at this phase" }).length).toBe(12);
    expect(getByText("not seen")).toHaveClass("struck");
    expect(getByRole("heading", { name: "Fix first: Front knee at release" })).toBeInTheDocument();
    expect(getByText("You: 124°. Pros: 158–170°.")).toBeInTheDocument();
    expect(getByRole("radio", { name: "Release" })).toBeChecked();
  });

  // Synthetic drills, shaped like the server's coach.FaultDrills.
  const drills = [
    {
      fault: "release.front_knee",
      drills: [
        { code: "brace_walkthrough", name: "Front-leg brace walk-through", description: "Walk three steps in.", dose: "3 sets of 6" },
        { code: "step_and_bowl", name: "Step-and-bowl", description: "One step, then bowl.", dose: "3 sets of 6 balls" },
      ],
    },
  ];
  const coaching = (source: "agent" | "fallback") => ({
    source,
    reason: source === "fallback" ? "model_error" : undefined,
    model: "gemini-test",
    reply: {
      summary: "Asha, score 62. Brace the front leg first.",
      fix_first: { fault: "release.front_knee", note: "Your knee folds to 124°; the pros hold 158–170°. Land firm.", drills: ["brace_walkthrough"] },
      others: [],
    },
    drills,
    created_at: "2026-11-30T10:00:00Z",
  });

  test("stored coaching from the agent shows in ballpoint, with drills under the fault and no schedule", async () => {
    const fetchMock = serve({ "/api/analyses/a1": json(200, { ...scored, coaching: coaching("agent") }) });
    const { findByText, getByRole, getByText, queryByText } = render(() => (
      <App router={makeRouter(memoryHistory("/analyses/a1"))} />
    ));
    const note = await findByText("Your knee folds to 124°; the pros hold 158–170°. Land firm.");
    const section = note.closest("section");
    expect(section).toHaveClass("coach-note");
    expect(section).not.toHaveClass("coach-note--print");
    expect(getByRole("heading", { name: "Fix first: Front knee at release" })).toBeInTheDocument();
    expect(queryByText(/Standard note/)).not.toBeInTheDocument();
    // The drills sit under the fault, in the same section, with their amount.
    expect(section).toContainElement(getByText("Front-leg brace walk-through"));
    expect(section).toContainElement(getByText("Step-and-bowl"));
    expect(getByText("3 sets of 6 balls")).toHaveClass("fault-drills__dose");
    expect(queryByText(/week/i)).not.toBeInTheDocument();
    expect(callsTo(fetchMock, "/api/analyses/a1/coach").length).toBe(0);
  });

  test("the first open runs the coach; a fallback is in print ink with the standard-note label", async () => {
    const fetchMock = serve({
      "/api/me": json(200, me("athlete")),
      "/api/analyses/a1": json(200, { ...scored, coaching: null }),
      "/api/analyses/a1/coach": json(200, { coaching: coaching("fallback") }),
    });
    const { findByText, getByText } = render(() => <App router={makeRouter(memoryHistory("/analyses/a1"))} />);
    const label = await findByText("Standard note: the coach agent could not write this one.");
    expect(label.closest("section")).toHaveClass("coach-note--print");
    expect(getByText("Your knee folds to 124°; the pros hold 158–170°. Land firm.")).toBeInTheDocument();
    expect(getByText("Front-leg brace walk-through")).toBeInTheDocument();
    const [, init] = callsTo(fetchMock, "/api/analyses/a1/coach")[0];
    expect(init?.method).toBe("POST");
    expect(new Headers(init?.headers).get("X-CSRF-Token")).toBe("csrf-123");
  });

  test("a spin or batting result runs the coach too", async () => {
    const fetchMock = serve({
      "/api/me": json(200, me("athlete")),
      "/api/analyses/a1": json(200, { ...scored, shot: { code: "off_spin", name: "Off spin" }, coaching: null }),
      "/api/analyses/a1/coach": json(200, { coaching: coaching("agent") }),
    });
    const { findByText } = render(() => <App router={makeRouter(memoryHistory("/analyses/a1"))} />);
    expect(await findByText("Your knee folds to 124°; the pros hold 158–170°. Land firm.")).toBeInTheDocument();
    expect(callsTo(fetchMock, "/api/analyses/a1/coach").length).toBe(1);
  });

  // State-machine pass (B6): a failed request is not the template note, so
  // it has no "Standard note" label; it says it did not load and offers Try again.
  test("when the coach request fails, the page's own advice shows with an error and Try again", async () => {
    serve({
      "/api/me": json(200, me("athlete")),
      "/api/analyses/a1": json(200, { ...scored, coaching: null }),
      "/api/analyses/a1/coach": json(500, { error: "internal" }),
    });
    const { findByText, getByText, queryByText } = render(() => <App router={makeRouter(memoryHistory("/analyses/a1"))} />);
    expect(await findByText("The coach's note did not load.")).toHaveAttribute("role", "alert");
    expect(getByText(/Land on a firm front leg/)).toBeInTheDocument();
    expect(getByText("Try again")).toBeInTheDocument();
    expect(queryByText(/Standard note/)).not.toBeInTheDocument();
    expect(queryByText(/Drills for this/)).not.toBeInTheDocument();
  });

  test("a shot with no open gate says it was saved without a score", async () => {
    serve({
      "/api/analyses/a1": json(200, {
        ...scored, status: "not_scored", score: null, sheet: null, faults: null, plate: null, closest: null,
        shot: { code: "pull", name: "Pull" },
        pose_sequence: { fps: 30, width: 1280, height: 720, frames: [Array.from({ length: 33 }, () => [0.5, 0.5, 0.9, 0, 0, 0])] },
      }),
    });
    const { findByText } = render(() => <App router={makeRouter(memoryHistory("/analyses/a1"))} />);
    expect(await findByText("Not scored. When this clip was saved, Pull filmed side-on did not have enough pro references.")).toBeInTheDocument();
  });
});

describe("athlete profile", () => {
  const options = {
    age_bands: [
      { code: "13_15", name: "13-15", under_18: true },
      { code: "16_17", name: "16-17", under_18: true },
      { code: "18_22", name: "18-22", under_18: false },
      { code: "23_plus", name: "23+", under_18: false },
    ],
    regions: [
      { code: "delhi", name: "Delhi", kind: "union_territory" },
      { code: "kerala", name: "Kerala", kind: "state" },
      { code: "outside_india", name: "Outside India", kind: "outside_india" },
    ],
  };
  const profile = (over: Record<string, unknown> = {}) => ({
    saved: true,
    display_name: "Asha R.",
    age_band: "16_17",
    region: "delhi",
    handedness: "right",
    bio: "Opening bat.",
    discoverable: false,
    contact: { email: "asha.contact@example.com", phone: "+919876543210", note: "" },
    key_frame_ids: [],
    guardian_consent: null,
    consent_needed: true,
    key_frames_on: true,
    key_frame_choices: [],
    options,
    ...over,
  });

  test("an athlete gets a Profile link; a coach is told only athletes have one", async () => {
    serve({ "/api/me": json(200, me("coach")) });
    const { findByText, queryByRole } = render(() => <App router={makeRouter(memoryHistory("/profile"))} />);
    expect(await findByText("Only athletes have a profile.")).toBeInTheDocument();
    expect(queryByRole("link", { name: "Profile" })).not.toBeInTheDocument();
  });

  test("shows the saved details, and under 18 asks for guardian consent before discoverable", async () => {
    const fetchMock = serve({
      "/api/me": json(200, me("athlete")),
      "/api/profile": json(200, profile()),
      "/api/profile/discoverable": json(422, {
        error: "consent_required",
        message: "You are under 18, so a parent or guardian must agree before coaches can find you. Record their consent first.",
      }),
    });
    const { findByRole, findByText, getByRole, getByLabelText, getByText } = render(() => <App router={makeRouter(memoryHistory("/profile"))} />);
    expect(await findByRole("link", { name: "Profile" })).toHaveAttribute("href", "/profile");
    expect(await findByRole("tab", { name: "Edit" })).toHaveAttribute("aria-selected", "true");
    expect((getByLabelText(/Display name/) as HTMLInputElement).value).toBe("Asha R.");
    expect((getByRole("combobox", { name: /Age band/ }) as HTMLSelectElement).value).toBe("16_17");
    expect((getByLabelText(/^Phone/) as HTMLInputElement).value).toBe("+919876543210");
    expect(getByText(/Not discoverable: coaches cannot find your profile/)).toBeInTheDocument();
    expect(getByRole("heading", { name: "Guardian consent" })).toBeInTheDocument();
    expect(getByRole("checkbox", { name: /My parent or guardian agrees/ })).not.toBeChecked();

    fireEvent.click(getByRole("button", { name: "Turn discoverable on" }));
    expect(await findByText(/You are under 18, so a parent or guardian must agree/)).toHaveAttribute("role", "alert");
    const put = callsTo(fetchMock, "/api/profile/discoverable")[0][1]!;
    expect(put.method).toBe("PUT");
    expect((put.headers as Record<string, string>)["X-CSRF-Token"]).toBe("csrf-123");
    expect(put.body).toBe('{"discoverable":true}');
  });

  test("Preview shows the card the server builds for coaches, and says what is never shown", async () => {
    serve({
      "/api/me": json(200, me("athlete")),
      "/api/profile": json(200, profile({ age_band: "18_22", consent_needed: false })),
      "/api/profile/preview": json(200, {
        athlete_id: "u1",
        display_name: "Asha R.",
        age_band: { code: "18_22", name: "18-22" },
        region: { code: "delhi", name: "Delhi" },
        handedness: "right",
        bio: "Opening bat.",
        key_frames: [],
      }),
    });
    const { findByRole, getByRole, queryByRole } = render(() => <App router={makeRouter(memoryHistory("/profile"))} />);
    expect(queryByRole("heading", { name: "Guardian consent" })).not.toBeInTheDocument();
    fireEvent.click(await findByRole("tab", { name: "Preview" }));
    const card = await findByRole("article", { name: "Asha R." });
    expect(card).toHaveTextContent("18-22");
    expect(card).toHaveTextContent("Delhi");
    expect(card).not.toHaveTextContent("asha.contact@example.com");
    expect(card).not.toHaveTextContent("+919876543210");
    expect(getByRole("tabpanel")).toHaveTextContent(/Never shown to coaches/);
    expect(getByRole("tab", { name: "Preview" })).toHaveAttribute("aria-selected", "true");
  });
});

// Bad network (docs/testing/bad-network.md): the sign-in ends while a page is open.
describe("an expired sign-in", () => {
  test("says so, keeps the page, and offers sign-in in a new tab", async () => {
    serve({
      "/api/me": json(200, me("athlete")),
      "/api/contact-requests/inbox": json(401, { error: "signed_out" }),
    });
    const r = render(() => <App router={makeRouter(memoryHistory("/"))} />);
    const link = await r.findByRole("link", { name: "Sign in again in a new tab" });
    expect(link).toHaveAttribute("href", "/signin");
    expect(link).toHaveAttribute("target", "_blank");
    expect(r.getByRole("heading", { level: 1 })).toBeInTheDocument();
  });
});
