import { describe, expect, it } from "vitest";
import { fitBoth, type Skeleton } from "./overlay";

// A skeleton with every point at the hips (0, 0) except two.
const skel = (points: Record<number, [number, number]>): Skeleton =>
  Array.from({ length: 33 }, (_, l) => [...(points[l] ?? [0, 0]), 1] as [number, number, number]);

describe("the overlay plate", () => {
  it("fits both figures in the plate with the same scale, keeping their shapes", () => {
    const you = skel({ 0: [0, -3], 28: [1, 2] });
    const pro = skel({ 0: [0.5, -3], 27: [-1, 2] });
    const f = fitBoth(you, pro, 400, 500);
    // The box is x -1..1, y -3..2: 2 wide and 5 tall. Height limits the scale.
    const top = f(0, -3);
    const bottom = f(0, 2);
    expect(bottom[1] - top[1]).toBeCloseTo(500 * (1 - 2 * 0.08));
    const left = f(-1, 0);
    const right = f(1, 0);
    expect(right[0] - left[0]).toBeCloseTo((2 / 5) * 500 * (1 - 2 * 0.08));
    expect((left[0] + right[0]) / 2).toBeCloseTo(200); // centred
  });
});
