import { cleanup, render } from "@solidjs/testing-library";
import { afterEach, describe, expect, test } from "vitest";
import { PitchPlan, Timeline } from "./Plates";

afterEach(cleanup);

// The draw-on motion animates stroke-dashoffset on strokes with
// pathLength="1". Chrome ignores pathLength on <line> and <rect>, so such a
// stroke never drew on and stayed invisible on the live site. Every drawn
// stroke must be a <path> or a <circle>.
describe("draw-on strokes", () => {
  test("the pitch plan and the timeline draw only paths and circles", () => {
    const { container } = render(() => (
      <>
        <PitchPlan />
        <Timeline phases={{ release: 40 }} frameCount={81} order={["release"]} faulty={new Set()} />
      </>
    ));
    expect(container.querySelectorAll("[pathLength]").length).toBeGreaterThan(0);
    expect(container.querySelectorAll("line[pathLength], rect[pathLength], polyline[pathLength], ellipse[pathLength]")).toHaveLength(0);
  });
});
