import { describe, expect, it } from "vitest";
import { scoutingQuery } from "./scouting";

describe("scoutingQuery", () => {
  it("keeps only the filters that are set, trimmed, in a fixed order", () => {
    expect(
      scoutingQuery({
        region: "goa",
        shot: " fast_bowling ",
        min: "",
        max: "80",
        age_band: "",
      }),
    ).toBe("shot=fast_bowling&max=80&region=goa");
  });
  it("adds the page cursor last", () => {
    expect(scoutingQuery({ age_band: "16_17" }, "eyJiIjo3MX0")).toBe(
      "age_band=16_17&after=eyJiIjo3MX0",
    );
  });
  it("is empty with no filters", () => {
    expect(scoutingQuery({})).toBe("");
  });
});
