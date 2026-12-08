import { memoryHistory } from "@solidjs/router";
import { cleanup, fireEvent, render } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { App, makeRouter } from "../App";
import type { Me } from "../me";

// The pose code needs MediaPipe and a real video decoder; here it is
// replaced by stand-ins, so these tests check the page's steps only.
const pose = vi.hoisted(() => ({ model: undefined as Promise<unknown> | undefined }));
vi.mock("../pose/landmarker", () => ({ loadLandmarker: () => pose.model }));
vi.mock("../pose/extract", () => {
  class ClipError extends Error {
    constructor(
      readonly code: string,
      readonly seconds = 0,
    ) {
      super(code);
    }
  }
  const video = () => {
    const v = document.createElement("video");
    Object.defineProperty(v, "videoWidth", { value: 640 });
    Object.defineProperty(v, "videoHeight", { value: 360 });
    return v;
  };
  const frame = Array.from({ length: 33 }, () => [0.5, 0.5, 0.9, 0, 0, 0]);
  return {
    ClipError,
    openClip: () => Promise.resolve(video()),
    closeClip: () => undefined,
    extractPose: (_v: unknown, _m: unknown, onFrame: (p: unknown) => void) => {
      onFrame({ done: 1, total: 1, frame });
      return Promise.resolve({ sequence: { fps: 30, width: 640, height: 360, frames: [frame] }, msPerFrame: [1] });
    },
    cutJpeg: () => Promise.resolve(new Blob(["jpeg"])),
  };
});

type Reply = () => Promise<Response>;
const json = (status: number, body: unknown) => () => Promise.resolve(new Response(JSON.stringify(body), { status }));

function serve(routes: Record<string, Reply>) {
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const key = `${init?.method ?? "GET"} ${String(input)}`;
    const reply = routes[key];
    return reply ? reply() : Promise.reject(new Error(`unexpected fetch ${key}`));
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

const me: Me = { user: { id: "u1", email: "a@example.com", display_name: "Asha Rao", role: "athlete" }, csrf_token: "csrf-123" };
const detection = {
  view: "side_on",
  guess: { code: "fast_bowling", name: "Fast bowling" },
  confidence: null,
  candidates: [{ shot: "fast_bowling", name: "Fast bowling", distance: 9 }],
};
const base = {
  "GET /api/me": json(200, me),
  "GET /api/contact-requests/inbox": json(200, { pending: 0, requests: [] }),
  "POST /api/analyses/detect": json(200, detection),
};

// The athlete says what they film first; only then can a clip be picked.
async function ready(r: ReturnType<typeof render>) {
  fireEvent.click(await r.findByLabelText("Pace bowling"));
  await r.findByLabelText("Choose a clip");
}

const pick = (r: ReturnType<typeof render>) =>
  fireEvent.change(r.getByLabelText("Choose a clip"), { target: { files: [new File(["x"], "clip.webm", { type: "video/webm" })] } });

beforeEach(() => {
  pose.model = Promise.resolve({ landmarker: {}, model: "full", delegate: "CPU", nextTimestampMs: 0 });
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("/analyses/new", () => {
  // B1: once POST /api/analyses answered 201 the analysis exists. A failed
  // key frame check used to show "The analysis was not saved. Try again",
  // and a retry saved a duplicate. Now the page opens the result.
  test("a failed key frame check after the save opens the result, never 'not saved'", async () => {
    const history = memoryHistory("/analyses/new");
    const fetchMock = serve({
      ...base,
      "POST /api/analyses": json(201, {
        id: "a1",
        key_frames: [{ frame_index: 0, phase: "release", upload_url: "https://blob.example/k1?sig=x", expires_at: "" }],
      }),
      "PUT https://blob.example/k1?sig=x": () => Promise.resolve(new Response(null, { status: 201 })),
      "POST /api/analyses/a1/key-frames/check": () => Promise.reject(new TypeError("Failed to fetch")),
      "GET /api/analyses/a1": json(404, { error: "not_found" }),
    });
    const r = render(() => <App router={makeRouter(history)} />);
    await ready(r);
    pick(r);
    fireEvent.click(await r.findByRole("button", { name: "Confirm and score" }));
    await vi.waitFor(() => expect(fetchMock.mock.calls.some(([u]) => String(u) === "/api/analyses/a1")).toBe(true));
    expect(r.queryByText("The analysis was not saved. Try again.")).toBeNull();
    const saves = fetchMock.mock.calls.filter(([u, init]) => String(u) === "/api/analyses" && init?.method === "POST");
    expect(saves).toHaveLength(1);
  });

  // Detection picks the shot only within what the athlete films (pace or
  // spin cannot be told apart well enough from the pose alone).
  test("the clip can be picked only after saying what is filmed, and detection gets it", async () => {
    const fetchMock = serve(base);
    const r = render(() => <App router={makeRouter(memoryHistory("/analyses/new"))} />);
    expect(await r.findByText(/Choose what you film first/)).toBeInTheDocument();
    expect(r.queryByLabelText("Choose a clip")).toBeNull();
    fireEvent.click(r.getByLabelText("Spin bowling"));
    await r.findByLabelText("Choose a clip");
    pick(r);
    await r.findByRole("button", { name: "Confirm and score" });
    const call = fetchMock.mock.calls.find(([u]) => String(u) === "/api/analyses/detect");
    expect(JSON.parse(String(call?.[1]?.body))).toMatchObject({ group: "spin", handedness: "right" });
  });

  test("a failed save says so and the clip can be picked again", async () => {
    serve({ ...base, "POST /api/analyses": json(500, { error: "internal" }) });
    const r = render(() => <App router={makeRouter(memoryHistory("/analyses/new"))} />);
    await ready(r);
    pick(r);
    fireEvent.click(await r.findByRole("button", { name: "Confirm and score" }));
    expect(await r.findByText("The analysis was not saved. Try again.")).toHaveAttribute("role", "alert");
    expect(r.getByLabelText("Choose a clip")).toBeInTheDocument();
  });

  // B3: the pose model (about 15 MB) may load for minutes on a slow link.
  // Cancel now works while it loads.
  test("Cancel works while the pose model loads", async () => {
    pose.model = new Promise(() => undefined); // never loads
    serve(base);
    const r = render(() => <App router={makeRouter(memoryHistory("/analyses/new"))} />);
    await ready(r);
    pick(r);
    expect(await r.findByText(/Loading the pose model/)).toBeInTheDocument();
    fireEvent.click(r.getByRole("button", { name: "Cancel" }));
    expect(await r.findByLabelText("Choose a clip")).toBeInTheDocument();
    expect(r.queryByText(/Loading the pose model/)).toBeNull();
  });

  test("Cancel at the confirm step goes back to the start and saves nothing", async () => {
    const fetchMock = serve(base);
    const r = render(() => <App router={makeRouter(memoryHistory("/analyses/new"))} />);
    await ready(r);
    pick(r);
    await r.findByRole("button", { name: "Confirm and score" });
    fireEvent.click(r.getByRole("button", { name: "Cancel" }));
    expect(await r.findByLabelText("Choose a clip")).toBeInTheDocument();
    expect(fetchMock.mock.calls.some(([u]) => String(u) === "/api/analyses")).toBe(false);
  });
});
