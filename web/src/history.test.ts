import { describe, expect, test } from "vitest";
import { byView, comparePhases, layout, nearest, pick, signed, type CompareCell, type Frame, type TrendPoint } from "./history";

const frame: Frame = { width: 440, height: 220, left: 40, right: 0, top: 20, bottom: 0 }; // a 400 x 200 plot
const point = (id: string, score: number, view: TrendPoint["view"] = "side_on"): TrendPoint => ({
  id,
  created_at: "2026-11-29T10:00:00Z",
  view,
  score,
});

describe("trend layout", () => {
  test("the y axis is the whole 0-100 scale, whatever the scores", () => {
    const { y, dots } = layout([point("a", 40), point("b", 45)], frame);
    expect(y(100)).toBe(20);
    expect(y(0)).toBe(220);
    // Two close scores stay close: no zoom into the range the data uses.
    expect(dots[1]!.y - dots[0]!.y).toBe(-10);
  });

  test("sessions are spread by order, oldest at the left, and joined by one path", () => {
    const { dots, path } = layout([point("a", 0), point("b", 50), point("c", 100)], frame);
    expect(dots.map((d) => d.x)).toEqual([40, 240, 440]);
    expect(dots.map((d) => d.n)).toEqual([1, 2, 3]);
    expect(path).toBe("M40 220 L240 120 L440 20");
  });

  test("one session is one dot in the middle", () => {
    const { dots, path } = layout([point("a", 70)], frame);
    expect(dots).toHaveLength(1);
    expect(dots[0]!.x).toBe(240);
    expect(path).toBe("M240 80");
  });

  test("no sessions, no dots", () => {
    expect(layout([], frame).dots).toEqual([]);
  });

  test("the crosshair snaps to the nearest session", () => {
    const { dots } = layout([point("a", 0), point("b", 50), point("c", 100)], frame);
    expect(nearest(dots, 0)?.point.id).toBe("a");
    expect(nearest(dots, 300)?.point.id).toBe("b");
    expect(nearest(dots, 999)?.point.id).toBe("c");
    expect(nearest([], 10)).toBeUndefined();
  });

  test("each view gets its own line, side-on first", () => {
    const groups = byView([point("a", 1, "front_on"), point("b", 2), point("c", 3, "front_on")]);
    expect(groups.map((g) => [g.view, g.points.map((p) => p.id)])).toEqual([
      ["side_on", ["b"]],
      ["front_on", ["a", "c"]],
    ]);
  });
});

describe("compare", () => {
  test("deltas are written with a sign, in the sheet's units", () => {
    expect(signed("front_knee", 20)).toBe("+20°");
    expect(signed("trunk_lean", -3)).toBe("−3°");
    expect(signed("front_knee", 0.3)).toBe("0°");
    expect(signed("stride_length", 0.1)).toBe("+0.1");
    expect(signed("stride_length", -0.2)).toBe("−0.2");
    expect(signed("stride_length", 0)).toBe("0.0");
  });

  test("cells are grouped by phase in the order they come", () => {
    const cell = (phase: string, metric: string): CompareCell => ({ phase, metric, a: null, b: null, delta: null, change: null });
    const groups = comparePhases([cell("back_foot_contact", "trunk_lean"), cell("release", "front_knee"), cell("release", "trunk_lean")]);
    expect(groups.map((g) => [g.phase, g.cells.length])).toEqual([
      ["back_foot_contact", 1],
      ["release", 2],
    ]);
  });

  test("at most two sessions are picked; a third drops the first pick, and a pick toggles off", () => {
    expect(pick([], "a")).toEqual(["a"]);
    expect(pick(["a"], "b")).toEqual(["a", "b"]);
    expect(pick(["a", "b"], "c")).toEqual(["b", "c"]);
    expect(pick(["a", "b"], "a")).toEqual(["b"]);
  });
});
