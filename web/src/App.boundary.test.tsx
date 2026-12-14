import { memoryHistory } from "@solidjs/router";
import { cleanup, fireEvent, render } from "@solidjs/testing-library";
import { afterEach, describe, expect, test, vi } from "vitest";
import { App, makeRouter } from "./App";

// A page with a bug: it throws while it renders.
vi.mock("./pages/PoseBench", () => ({
  PoseBench: () => {
    throw new Error("boom");
  },
}));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

// Bad network (docs/testing/bad-network.md): an unexpected error never
// leaves a blank page.
describe("a page that fails", () => {
  test("says so with the header still there, and another page opens", async () => {
    vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(new Response('{"user":null}', { status: 200 }))));
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    const history = memoryHistory("/lab/pose-benchmark");
    const r = render(() => <App router={makeRouter(history)} />);
    expect(await r.findByRole("alert")).toHaveTextContent("Something went wrong on this page.");
    expect(r.getByRole("button", { name: "Try again" })).toBeInTheDocument();
    fireEvent.click(r.getByRole("link", { name: "Settings" }));
    expect(await r.findByRole("heading", { name: "Settings" })).toBeInTheDocument();
    expect(r.queryByText("Something went wrong on this page.")).toBeNull();
  });
});
