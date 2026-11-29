// Picks the athlete when the pose model finds more than one person (a
// batter, an umpire or a coach in the frame). Each person is followed from
// frame to frame by the midpoint of their hips and the shape of their body
// (when a bowler runs past a batter, their hips meet but their shapes do
// not). The person kept is the one whose body moves through the widest
// range, summed over the frames they are in (see `spread`). A batter
// waiting at the crease barely moves their limbs; a bowler or a batter
// playing a shot moves a lot.
import { LANDMARKS, type Landmark } from "./types";

/**
 * How far (fraction of the frame) a person's hips may move per frame and
 * still be the same person. After a gap of k frames, k times as far.
 */
const MAX_STEP = 0.15;

const WORLD = [3, 4, 5] as const;
const empty = (): Landmark[] => Array.from({ length: LANDMARKS }, (): Landmark => [0, 0, 0, 0, 0, 0]);
const hips = (f: Landmark[]) => [(f[23][0] + f[24][0]) / 2, (f[23][1] + f[24][1]) / 2] as const;

/** One person: their frames (null where not found), and where and when their hips were last seen. */
type Track = { frames: (Landmark[] | null)[]; at: readonly [number, number]; seen: number; last: Landmark[] };

/**
 * How much a body changed shape between two frames: the mean distance (in
 * metres) of the 33 world landmarks, which are measured from the hips. A
 * camera that pans or zooms does not change it.
 */
export function shapeChange(a: Landmark[], b: Landmark[]): number {
  let sum = 0;
  for (let l = 0; l < LANDMARKS; l++) sum += Math.hypot(...WORLD.map((w) => a[l][w] - b[l][w]));
  return sum / LANDMARKS;
}

/**
 * How much a person moved: for each frame they are in, the mean distance (in
 * metres) of their 33 world landmarks from their own average pose; summed
 * over those frames. A far-away bystander whose landmarks jitter from frame
 * to frame does not build up a large spread, and neither does someone found
 * in only a few frames. (Summing the change between frames did: the jitter
 * of a man in the background of a net session beat the bowler's run-up.)
 */
export function spread(frames: (Landmark[] | null)[]): number {
  const found = frames.filter((f): f is Landmark[] => f !== null);
  if (found.length === 0) return 0;
  const mean = Array.from({ length: LANDMARKS }, (_, l) => WORLD.map((w) => found.reduce((s, f) => s + f[l][w], 0) / found.length));
  let sum = 0;
  for (const f of found) {
    for (let l = 0; l < LANDMARKS; l++) sum += Math.hypot(...WORLD.map((w, c) => f[l][w] - mean[l][c])) / LANDMARKS;
  }
  return sum;
}

export class PersonTracker {
  private tracks: Track[] = [];
  private n = 0;

  /** Adds one frame: every person the model found in it, in any order. */
  push(people: Landmark[][]) {
    const free = new Set(people.keys());
    const pairs: { p: number; t: number; d: number }[] = [];
    people.forEach((f, p) => {
      const [x, y] = hips(f);
      this.tracks.forEach((t, i) => {
        const step = Math.hypot(x - t.at[0], y - t.at[1]);
        if (step <= MAX_STEP * (this.n - t.seen)) pairs.push({ p, t: i, d: step + shapeChange(t.last, f) });
      });
    });
    pairs.sort((a, b) => a.d - b.d);
    const taken = new Set<number>();
    for (const { p, t } of pairs) {
      if (!free.has(p) || taken.has(t)) continue;
      free.delete(p);
      taken.add(t);
      this.extend(this.tracks[t], people[p]);
    }
    for (const p of free) {
      const t: Track = { frames: Array(this.n).fill(null), at: hips(people[p]), seen: this.n, last: people[p] };
      this.tracks.push(t);
      taken.add(this.tracks.length - 1);
      t.frames.push(people[p]);
    }
    this.tracks.forEach((t, i) => taken.has(i) || t.frames.push(null));
    this.n++;
  }

  private extend(t: Track, f: Landmark[]) {
    t.at = hips(f);
    t.seen = this.n;
    t.last = f;
    t.frames.push(f);
  }

  /** The person with the largest spread so far (ties: the one seen first). */
  private lead(): Track | undefined {
    let best: Track | undefined;
    let most = -1;
    for (const t of this.tracks) {
      const s = spread(t.frames);
      if (s > most) [best, most] = [t, s];
    }
    return best;
  }

  /** The leading person's latest frame, for the live drawing while reading. */
  current(): Landmark[] {
    return this.lead()?.frames.at(-1) ?? empty();
  }

  /** The kept person's frames; a frame they were not found in has visibility 0 everywhere. */
  result(): Landmark[][] {
    const t = this.lead();
    return Array.from({ length: this.n }, (_, i) => t?.frames[i] ?? empty());
  }
}
