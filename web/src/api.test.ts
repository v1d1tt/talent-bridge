import { afterEach, describe, expect, it, vi } from "vitest";
import { refusalOf, sendJSON } from "./api";

class TestError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    readonly reason?: string,
  ) {
    super(code);
  }
}

afterEach(() => vi.unstubAllGlobals());

describe("refusalOf", () => {
  it("reads code and message, and falls back to unknown", () => {
    expect(refusalOf({ error: "rate_limited", message: "Wait." })).toEqual({ code: "rate_limited", message: "Wait." });
    expect(refusalOf(null)).toEqual({ code: "unknown", message: undefined });
  });
});

describe("sendJSON", () => {
  it("sends the CSRF header and JSON body, and returns the parsed answer", async () => {
    const fetch = vi.fn().mockResolvedValue(new Response('{"ok":true}', { status: 200 }));
    vi.stubGlobal("fetch", fetch);
    expect(await sendJSON(TestError, "PUT", "/api/x", "tok", { a: 1 })).toEqual({ ok: true });
    const [, init] = fetch.mock.calls[0];
    expect(init.headers["X-CSRF-Token"]).toBe("tok");
    expect(init.body).toBe('{"a":1}');
  });

  it("throws the module's error class with the server's reason", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response('{"error":"gone","message":"Deleted."}', { status: 404 })));
    await expect(sendJSON(TestError, "GET", "/api/x")).rejects.toMatchObject({ status: 404, code: "gone", reason: "Deleted." });
  });
});
