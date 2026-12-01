// Pure helpers for the motion-study plates (UI detail pass): the skeleton
// figures drawn as SVG paths, the joint a fault belongs to, and where each
// phase sits along the clip. No DOM here, so all of it is unit tested.
import type { Skeleton } from "../pose/overlay";
import { BODY } from "../pose/skeleton";
import { fixFirst, format, METRIC_NAMES, range, type Fault } from "../result/sheet";

export type FigurePath = { from: number; to: number; d: string; seen: boolean };

const r = (n: number) => Math.round(n * 10) / 10;

/** One SVG path per body segment, from the shoulders down. A segment with a hidden end is drawn dashed. */
export function figurePaths(s: Skeleton, at: (x: number, y: number) => [number, number]): FigurePath[] {
  return BODY.map(([a, b]) => {
    const [x0, y0] = at(s[a][0], s[a][1]);
    const [x1, y1] = at(s[b][0], s[b][1]);
    return { from: a, to: b, d: `M${r(x0)} ${r(y0)} L${r(x1)} ${r(y1)}`, seen: s[a][2] === 1 && s[b][2] === 1 };
  });
}

/**
 * The landmark a fault is measured at, when it is the angle at one joint
 * the plate can place for sure. The server mirrors a left-armer's clip, so
 * the bowling arm is always the right one (14). Side-on, the front leg is
 * the one whose ankle is ahead (+x), as internal/scoring frontLeg finds it;
 * front-on the plate has no depth, so no knee is guessed. Anything else
 * (lean, separation, stride, a hidden joint) marks no joint: the caption
 * still carries the ✗ and the numbers.
 */
export function faultJoint(metric: string, s: Skeleton, view: string | null): number | null {
  let joint: number | null = null;
  if (metric === "bowling_elbow") joint = 14;
  if (metric === "front_knee" && view === "side_on") joint = s[27][0] >= s[28][0] ? 25 : 26;
  if (joint === null || s[joint][2] !== 1) return null;
  return joint;
}

export type StripFault = { phase: string; metric: string; title: string; value: string; range: string };

/** The fault each phase's figure shows: the first (most important) fault of that phase. */
export function stripFaults(faults: readonly Fault[]): StripFault[] {
  const seen = new Set<string>();
  const out: StripFault[] = [];
  for (const f of faults) {
    if (seen.has(f.phase)) continue;
    seen.add(f.phase);
    const name = METRIC_NAMES[f.metric] ?? f.metric;
    out.push({ phase: f.phase, metric: f.metric, title: fixFirst(f).title, value: `${name} ${format(f.metric, f.value)}`, range: range(f.metric, f.lo, f.hi) });
  }
  return out;
}

export type TimelineMark = { phase: string; frame: number; at: number; fault: boolean };

/** Each phase's place along the clip, 0 (first frame) to 1 (last), in the shot's phase order. */
export function timelineMarks(
  phases: Record<string, number>,
  frameCount: number,
  order: readonly string[],
  faulty: ReadonlySet<string>,
): TimelineMark[] {
  const last = Math.max(1, frameCount - 1);
  return order
    .filter((p) => typeof phases[p] === "number")
    .map((p) => ({ phase: p, frame: phases[p], at: Math.min(1, Math.max(0, phases[p] / last)), fault: faulty.has(p) }));
}
