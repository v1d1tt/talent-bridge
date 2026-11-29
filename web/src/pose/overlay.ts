// The skeleton plate of a scored analysis: the athlete in ink over the
// closest pro in grey, at the same phase (docs/design/ui-direction.md).
// The server sends both figures normalised: hips at (0, 0), one unit = the
// torso length, the run toward +x, y down (internal/scoring, Skeleton).
import { BODY } from "./skeleton";

/** 33 landmarks as [x, y, seen], seen 1 or 0. */
export type Skeleton = [number, number, number][];

/** Free space kept on each side of the figures, as a fraction of the plate. */
const MARGIN = 0.08;

/** Points drawn: the body joints and the nose (the head). */
const DRAWN = [0, 11, 12, 13, 14, 15, 16, 19, 20, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32];

/**
 * The map from torso units to canvas pixels that makes the box around both
 * figures fill a w x h canvas, with one scale on both axes.
 */
export function fitBoth(a: Skeleton, b: Skeleton, w: number, h: number): (x: number, y: number) => [number, number] {
  let [x0, y0, x1, y1] = [Infinity, Infinity, -Infinity, -Infinity];
  for (const s of [a, b]) {
    for (const l of DRAWN) {
      const [x, y] = s[l];
      [x0, y0, x1, y1] = [Math.min(x0, x), Math.min(y0, y), Math.max(x1, x), Math.max(y1, y)];
    }
  }
  const k = Math.min((w * (1 - 2 * MARGIN)) / (x1 - x0 || 1), (h * (1 - 2 * MARGIN)) / (y1 - y0 || 1));
  const [cx, cy] = [(x0 + x1) / 2, (y0 + y1) / 2];
  return (x, y) => [(x - cx) * k + w / 2, (y - cy) * k + h / 2];
}

export type OverlayInk = { athlete: string; pro: string; paper: string };

function figure(
  ctx: CanvasRenderingContext2D,
  s: Skeleton,
  at: (x: number, y: number) => [number, number],
  color: string,
  lw: number,
  headR: number,
) {
  ctx.strokeStyle = color;
  ctx.fillStyle = color;
  for (const [a, b] of BODY) {
    const seen = s[a][2] === 1 && s[b][2] === 1;
    ctx.lineWidth = seen ? lw : lw * 0.6;
    ctx.setLineDash(seen ? [] : [lw * 2, lw * 2]); // a hidden joint is drawn dashed: "not measured"
    ctx.beginPath();
    ctx.moveTo(...at(s[a][0], s[a][1]));
    ctx.lineTo(...at(s[b][0], s[b][1]));
    ctx.stroke();
  }
  ctx.setLineDash([]);
  const [hx, hy] = at(s[0][0], s[0][1]);
  ctx.lineWidth = lw;
  ctx.beginPath();
  ctx.arc(hx, hy, headR, 0, Math.PI * 2);
  ctx.stroke();
}

/** Draws the pro (grey, wide stroke) under the athlete (ink). */
export function drawOverlay(ctx: CanvasRenderingContext2D, athlete: Skeleton, pro: Skeleton, ink: OverlayInk) {
  const { width: w, height: h } = ctx.canvas;
  ctx.clearRect(0, 0, w, h);
  const at = fitBoth(athlete, pro, w, h);
  const lw = Math.max(2, w / 150);
  const headR = Math.abs(at(0.22, 0)[0] - at(0, 0)[0]); // a head about a fifth of a torso across, the same for both
  ctx.lineCap = "round";
  ctx.lineJoin = "round";
  figure(ctx, pro, at, ink.pro, lw * 2.2, headR);
  figure(ctx, athlete, at, ink.athlete, lw, headR);
}
