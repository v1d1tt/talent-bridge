import { memoryHistory } from "@solidjs/router";
import { cleanup, fireEvent, render } from "@solidjs/testing-library";
import { afterEach, describe, expect, test, vi } from "vitest";
import { App, makeRouter } from "../App";

// The pose code needs MediaPipe and a real video decoder; stand-ins here.
vi.mock("../pose/landmarker", () => ({ loadLandmarker: () => Promise.resolve({}) }));
vi.mock("../pose/extract", () => {
  const video = () => {
    const v = document.createElement("video");
    Object.defineProperty(v, "videoWidth", { value: 640 });
    Object.defineProperty(v, "videoHeight", { value: 360 });
    return v;
  };
  const frame = Array.from({ length: 33 }, () => [0.5, 0.5, 0.9, 0, 0, 0]);
  return {
    ClipError: class extends Error {},
    openClip: () => Promise.resolve(video()),
    closeClip: () => undefined,
    extractPose: () => Promise.resolve({ sequence: { fps: 30, width: 640, height: 360, frames: [frame] }, msPerFrame: [1] }),
  };
});

const json = (status: number, body: unknown) => Promise.resolve(new Response(JSON.stringify(body), { status }));
const admin = { user: { id: "u1", email: "a@example.com", display_name: "Admin", role: "admin" }, csrf_token: "t" };

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

// Bad network (docs/testing/bad-network.md): the reply to a save is lost and
// the admin presses Save again. One reference, or the shot gate miscounts.
describe("/admin/references", () => {
  test("Save pressed again for the same clip and tags sends the same key", async () => {
    let saves = 0;
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const path = `${init?.method ?? "GET"} ${String(input)}`;
      if (path === "GET /api/me") return json(200, admin);
      if (path === "GET /api/admin/reports") return json(200, { reports: [], open: 0, next: null });
      if (path === "GET /api/admin/references") return json(200, { references: [] });
      if (path === "GET /api/admin/shot-gates")
        return json(200, { min_references: 3, gates: [{ shot: "cut", shot_name: "Cut", discipline: "batting", view: "side_on", references: 0, legacy: 0, enabled: false, lopo_passed: false }] });
      if (path === "POST /api/admin/references")
        return ++saves === 1 ? Promise.reject(new TypeError("Failed to fetch")) : json(201, { id: "r1" });
      return Promise.reject(new Error(`unexpected fetch ${path}`));
    });
    vi.stubGlobal("fetch", fetchMock);
    const r = render(() => <App router={makeRouter(memoryHistory("/admin/references"))} />);
    const save = await r.findByRole("button", { name: "Save reference" });
    fireEvent.change(r.container.querySelector('input[type="file"]')!, { target: { files: [new File(["x"], "pro.webm")] } });
    fireEvent.input(r.container.querySelector('input[name="player"]')!, { target: { value: "Pro One" } });
    fireEvent.input(r.container.querySelector('input[name="source"]')!, { target: { value: "https://example.com/clip" } });
    await r.findByRole("option", { name: "Cut" });
    fireEvent.change(r.container.querySelector('select[name="shot"]')!, { target: { value: "cut" } });
    for (const radio of ['input[name="view"][value="side_on"]', 'input[name="handedness"][value="right"]'])
      fireEvent.click(r.container.querySelector(radio)!);
    await vi.waitFor(() => expect(r.container.querySelector(".plate-figure")).not.toBeNull());
    fireEvent.submit(save.closest("form")!);
    expect(await r.findByText("The reference was not saved. Try again.")).toBeInTheDocument();
    fireEvent.submit(save.closest("form")!);
    await vi.waitFor(() => expect(saves).toBe(2));
    const keys = fetchMock.mock.calls
      .filter(([, init]) => init?.method === "POST")
      .map(([, init]) => (init!.headers as Record<string, string>)["Idempotency-Key"]);
    expect(keys[0]).toMatch(/^[0-9a-f-]{36}$/);
    expect(keys[1]).toBe(keys[0]);
  });
});
