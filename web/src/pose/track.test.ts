import { describe, expect, it } from "vitest";
import { PersonTracker, shapeChange, spread } from "./track";
import { LANDMARKS, type Landmark } from "./types";

/**
 * A person with their hips at (x, y). `arm` swings the world position of
 * landmarks 11-22 (the arms), so a larger change between frames means more
 * body movement; the other landmarks stay still.
 */
const person = (x: number, y: number, arm = 0): Landmark[] =>
  Array.from({ length: LANDMARKS }, (_, l): Landmark => {
    const moving = l >= 11 && l <= 22;
    return [x, y, 0.9, moving ? arm : 0.1, moving ? -arm : 0.2, 0.05];
  });

const run = (frames: Landmark[][][]) => {
  const t = new PersonTracker();
  for (const f of frames) t.push(f);
  return t;
};

describe("following the athlete", () => {
  it("one person: every frame is kept as it is", () => {
    const frames = [0, 1, 2, 3].map((i) => person(0.3 + i * 0.01, 0.5, i * 0.1));
    expect(run(frames.map((f) => [f])).result()).toEqual(frames);
  });

  it("keeps the person who moves, not a batter who stands still", () => {
    // The bowler runs in from the left and swings the arms; the batter stands.
    // The model gives the batter first in most frames.
    const bowler = [0, 1, 2, 3, 4, 5].map((i) => person(0.1 + i * 0.03, 0.55, Math.sin(i) * 0.6));
    const batter = [0, 1, 2, 3, 4, 5].map(() => person(0.7, 0.5, 0));
    const t = run(bowler.map((b, i) => (i % 2 ? [b, batter[i]] : [batter[i], b])));
    expect(t.result()).toEqual(bowler);
  });

  it("a camera that pans does not make the batter look like the mover", () => {
    // The camera follows the bowler: the bowler stays near the middle of the
    // picture while the batter slides across it. Only the body's own movement counts.
    const bowler = [0, 1, 2, 3, 4].map((i) => person(0.45, 0.55, Math.cos(i) * 0.5));
    const batter = [0, 1, 2, 3, 4].map((i) => person(0.9 - i * 0.08, 0.5, 0));
    expect(run(bowler.map((b, i) => [batter[i], b])).result()).toEqual(bowler);
  });

  it("when the bowler runs past the batter and their hips meet, each keeps their own frames", () => {
    // Frame 2: both hips at the same place, and the model lists the bowler
    // first. By position alone the bowler would join the batter's track.
    const bowler = [0, 1, 2, 3, 4].map((i) => person(0.4 + i * 0.05, 0.5, 0.3 + (i % 2) * 0.05));
    const batter = [0, 1, 2, 3, 4].map(() => person(0.6, 0.5, -0.4));
    bowler[2] = person(0.6, 0.5, 0.35);
    const t = run(bowler.map((b, i) => (i === 2 ? [b, batter[i]] : [batter[i], b])));
    expect(t.result()).toEqual(bowler);
  });

  it("a far-away bystander whose landmarks jitter does not beat a real run-up", () => {
    // The bowler's arms swing smoothly through a wide range for 20 frames; a man
    // in the background is found for 4 frames, and his landmarks jump by 0.6 m
    // between frames. Adding up the frame-to-frame changes would pick him.
    const bowler = Array.from({ length: 20 }, (_, i) => person(0.3 + i * 0.01, 0.55, i * 0.04));
    const frames = bowler.map((b, i) => (i >= 8 && i < 12 ? [b, person(0.9, 0.45, i % 2 ? 0.3 : -0.3)] : [b]));
    expect(run(frames).result()).toEqual(bowler);
  });

  it("frames where the athlete was not found are empty, and a short gap does not start a new person", () => {
    const a = person(0.2, 0.5, 0.0);
    const b = person(0.5, 0.5, 0.4); // 0.3 away after a gap of 2 frames: still the same person
    const out = run([[a], [], [b]]).result();
    expect(out[0]).toEqual(a);
    expect(out[1].every((l) => l.every((v) => v === 0))).toBe(true);
    expect(out[2]).toEqual(b);
  });

  it("while reading, the live figure is the person moving the most so far", () => {
    const t = new PersonTracker();
    const batter = person(0.7, 0.5, 0);
    t.push([batter, person(0.2, 0.5, 0)]);
    t.push([batter, person(0.22, 0.5, 0.5)]);
    expect(t.current()).toEqual(person(0.22, 0.5, 0.5));
  });

  it("no person at all gives empty frames", () => {
    const out = run([[], []]).result();
    expect(out).toHaveLength(2);
    expect(out.flat(2).every((v) => v === 0)).toBe(true);
  });

  it("spread is 0 for a person who keeps one pose, and grows with each frame of real movement", () => {
    expect(spread([person(0.2, 0.5, 0.1), null, person(0.8, 0.5, 0.1)])).toBe(0);
    const a = spread([person(0.5, 0.5, 0), person(0.5, 0.5, 0.4)]);
    expect(a).toBeGreaterThan(0);
    expect(spread([person(0.5, 0.5, 0), person(0.5, 0.5, 0.4), person(0.5, 0.5, 0), person(0.5, 0.5, 0.4)])).toBeCloseTo(2 * a);
  });

  it("shape change is measured from the hips, so moving across the picture alone is 0", () => {
    expect(shapeChange(person(0.1, 0.5, 0.3), person(0.9, 0.5, 0.3))).toBe(0);
    expect(shapeChange(person(0.5, 0.5, 0), person(0.5, 0.5, 0.3))).toBeGreaterThan(0);
  });
});
