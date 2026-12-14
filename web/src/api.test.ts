import { flush } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
import { call, refusalOf, sendJSON, signedInAs, signInEnded } from "./api";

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

// Bad network (docs/testing/bad-network.md).
const answer = (status: number, body: string) => () => Promise.resolve(new Response(body, { status }));
const LOGIN_PAGE = "<!doctype html><title>Hotel Wi-Fi: sign in</title>";

describe("a network login page that answers 200", () => {
  it("is an error, not an empty answer", async () => {
    vi.stubGlobal("fetch", vi.fn(answer(200, LOGIN_PAGE)));
    await expect(sendJSON(TestError, "GET", "/api/x")).rejects.toMatchObject({ status: 200, code: "bad_answer" });
  });

  it("an answer with no content (204) is still good", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(null, { status: 204 })));
    await expect(sendJSON(TestError, "DELETE", "/api/x", "tok")).resolves.toBeUndefined();
  });
});

describe("a slow server", () => {
  it("gives up after 30 s and says so", async () => {
    const limit = new AbortController();
    const timeout = vi.spyOn(AbortSignal, "timeout").mockReturnValue(limit.signal);
    vi.stubGlobal(
      "fetch",
      vi.fn(
        (_: string, init: RequestInit) =>
          new Promise((_resolve, reject) => init.signal?.addEventListener("abort", () => reject(init.signal?.reason))),
      ),
    );
    const request = sendJSON(TestError, "GET", "/api/x");
    limit.abort(new DOMException("too slow", "TimeoutError"));
    await expect(request).rejects.toMatchObject({ name: "TimeoutError" });
    expect(timeout).toHaveBeenCalledWith(30_000);
    timeout.mockRestore();
  });
});

describe("a sign-in that ends on an open page", () => {
  const me = (id: string, token: string) =>
    JSON.stringify({ user: { id, email: "a@example.com", display_name: "A", role: "athlete" }, csrf_token: token });
  const post = () => call("/api/x", { method: "POST", headers: { "X-CSRF-Token": "old" }, body: "{}" });
  const tokens = (fetch: ReturnType<typeof vi.fn>) =>
    fetch.mock.calls.filter(([path]) => path === "/api/x").map(([, init]) => init.headers["X-CSRF-Token"]);

  afterEach(() => signedInAs(undefined));

  it("after signing in again elsewhere, the same user's write is sent again with the new token", async () => {
    signedInAs("u1");
    const fetch = vi
      .fn()
      .mockImplementationOnce(answer(403, '{"error":"csrf"}'))
      .mockImplementationOnce(answer(200, me("u1", "new")))
      .mockImplementation(answer(200, "{}"));
    vi.stubGlobal("fetch", fetch);
    expect((await post()).status).toBe(200);
    expect(tokens(fetch)).toEqual(["old", "new"]);
  });

  it("never sends one user's write as another user", async () => {
    signedInAs("u1");
    const fetch = vi
      .fn()
      .mockImplementationOnce(answer(403, '{"error":"csrf"}'))
      .mockImplementationOnce(answer(200, me("someone-else", "theirs")));
    vi.stubGlobal("fetch", fetch);
    expect((await post()).status).toBe(403);
    expect(tokens(fetch)).toEqual(["old"]);
    flush();
    expect(signInEnded()).toBe(true);
  });

  it("is noticed when the server says signed out", async () => {
    signedInAs("u1");
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementationOnce(answer(401, '{"error":"signed_out"}')).mockImplementation(answer(200, '{"user":null}')),
    );
    expect((await post()).status).toBe(401);
    flush();
    expect(signInEnded()).toBe(true);
  });
});
