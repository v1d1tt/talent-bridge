import { describe, expect, it } from "vitest";
import { mailtoHref, scoutingQuery } from "./scouting";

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

describe("mailtoHref", () => {
  it("leaves an ordinary address readable", () => {
    expect(mailtoHref("asha.rao@example.com")).toBe("mailto:asha.rao@example.com");
  });
  it("escapes query characters in the local part", () => {
    const href = mailtoHref("a?cc=x&body=hi#z%41@example.com");
    expect(href).toBe("mailto:a%3Fcc%3Dx%26body%3Dhi%23z%2541@example.com");
    expect(href).not.toMatch(/[?&#]/);
  });
  it("splits at the last @, so a local part with @ stays in the local part", () => {
    expect(mailtoHref('"a@b"@example.com')).toBe("mailto:%22a%40b%22@example.com");
  });
});
