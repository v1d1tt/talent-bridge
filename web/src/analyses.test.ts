import { describe, expect, it } from "vitest";
import { confidenceWord } from "./analyses";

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
