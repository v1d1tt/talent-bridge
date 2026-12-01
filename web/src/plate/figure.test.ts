import { describe, expect, it } from "vitest";
import type { Skeleton } from "../pose/overlay";
import { faultJoint, figurePaths, stripFaults, timelineMarks } from "./figure";

/** A standing figure: every landmark at (0, 0) except the ones set. */
function skel(points: Record<number, [number, number]>, hidden: number[] = []): Skeleton {
  const s: Skeleton = Array.from({ length: 33 }, () => [0, 0, 1] as [number, number, number]);
  for (const [k, [x, y]] of Object.entries(points)) s[Number(k)] = [x, y, 1];
  for (const k of hidden) s[k][2] = 0;
  return s;
}

describe("faultJoint", () => {
  it("puts a front knee fault on the knee of the leg whose ankle is ahead (side-on)", () => {
    // Left ankle (27) ahead of the right (28): the left knee (25) is the front knee.
    expect(faultJoint("front_knee", skel({ 27: [1, 2], 28: [-1, 2] }), "side_on")).toBe(25);
    expect(faultJoint("front_knee", skel({ 27: [-1, 2], 28: [1, 2] }), "side_on")).toBe(26);
  });

  it("does not guess the front leg front-on: depth is not in the plate", () => {
    expect(faultJoint("front_knee", skel({ 27: [1, 2] }), "front_on")).toBeNull();
  });

  it("puts a bowling elbow fault on the right elbow (the server mirrors left-armers)", () => {
    expect(faultJoint("bowling_elbow", skel({}), "side_on")).toBe(14);
  });

  it("marks no joint for a metric that is not one joint's angle", () => {
    expect(faultJoint("trunk_lean", skel({}), "side_on")).toBeNull();
    expect(faultJoint("stride_length", skel({}), "side_on")).toBeNull();
  });

  it("marks no joint the camera did not see", () => {
    expect(faultJoint("bowling_elbow", skel({}, [14]), "side_on")).toBeNull();
  });
});

describe("figurePaths", () => {
  it("draws one path per body segment, dashed where a joint was not seen", () => {
    const paths = figurePaths(skel({ 11: [0, -1], 23: [0, 0] }, [13]), (x, y) => [x, y]);
    const arm = paths.find((p) => p.from === 11 && p.to === 13);
    expect(arm?.seen).toBe(false);
    expect(paths.find((p) => p.from === 11 && p.to === 23)?.seen).toBe(true);
    expect(paths.find((p) => p.from === 11 && p.to === 23)?.d).toBe("M0 -1 L0 0");
  });
});

describe("timelineMarks", () => {
  it("places each phase along the clip by its frame, faults marked", () => {
    const marks = timelineMarks({ back_foot_contact: 40, front_foot_contact: 60, release: 80 }, 101, ["back_foot_contact", "front_foot_contact", "release"], new Set(["release"]));
    expect(marks.map((m) => [m.phase, m.at, m.fault])).toEqual([
      ["back_foot_contact", 0.4, false],
      ["front_foot_contact", 0.6, false],
      ["release", 0.8, true],
    ]);
  });

  it("skips a phase with no frame", () => {
    expect(timelineMarks({ release: 10 }, 21, ["stance", "release"], new Set())).toHaveLength(1);
  });
});

describe("stripFaults", () => {
  it("keeps the first fault of each phase, written as the sheet writes it", () => {
    const f = (phase: string, metric: string, value: number) => ({ phase, metric, value, lo: 158, hi: 170, size: 1, weight: 1 });
    expect(stripFaults([f("release", "front_knee", 138), f("release", "bowling_elbow", 120), f("front_foot_contact", "front_knee", 150)])).toEqual([
      { phase: "release", metric: "front_knee", title: "Front knee at release", value: "Front knee 138°", range: "pros 158–170°" },
      { phase: "front_foot_contact", metric: "front_knee", title: "Front knee at front-foot contact", value: "Front knee 150°", range: "pros 158–170°" },
    ]);
  });
});
