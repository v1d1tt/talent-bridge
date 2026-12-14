import { afterEach, describe, expect, it, vi } from "vitest";
import { confidenceWord, getAnalysis, getShots } from "./analyses";
import { getShotIndex } from "./history";
import { listReferences } from "./references";

describe("confidenceWord", () => {
  // The owner's bands (slice 6): clear from 0.3, close call from 0.1, else unsure.
  it.each([
    [0.42, "clear"],
    [0.3, "clear"],
    [0.29, "close"],
    [0.1, "close"],
    [0.09, "unsure"],
    [0, "unsure"],
  ])("%s is %s", (c, want) => {
    expect(confidenceWord(c)).toBe(want);
  });
});

// Bad network (docs/testing/bad-network.md).
describe("a network login page that answers 200 to the analyses API", () => {
  afterEach(() => vi.unstubAllGlobals());
  const loginPage = () => vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(new Response("<!doctype html>", { status: 200 }))));

  it("is an error for a read", async () => {
    loginPage();
    await expect(getShots()).rejects.toMatchObject({ code: "bad_answer" });
    await expect(getAnalysis("a1")).rejects.toMatchObject({ code: "bad_answer" });
    await expect(getShotIndex()).rejects.toMatchObject({ code: "bad_answer" });
    await expect(listReferences()).rejects.toMatchObject({ code: "bad_answer" });
  });
});
