// The athlete's own history (internal/history): the earlier pages of the
// book. This file reads the API and does the arithmetic of the trend chart
// and the compare sheet; the pages only lay it out.
import { AnalysisError } from "./analyses";
import { format, type Fault, type Mark } from "./result/sheet";

export type View = "side_on" | "front_on";

/** A shot the athlete has sessions of (GET /api/history). */
export type ShotSummary = { code: string; name: string; sessions: number; scored: number; last_at: string };
export type ShotIndex = { shots: ShotSummary[]; unfiled: number };

/** One ruled row of the history (GET /api/history/sessions). */
export type HistorySession = {
  id: string;
  created_at: string;
  view: View | null;
  status: "scored" | "not_scored";
  score: number | null;
  closest: { player: string } | null;
  top_fault: Fault | null;
  fault_count: number;
};
export type SessionPage = { shot: { code: string; name: string }; sessions: HistorySession[]; next: string | null };

/** A scored session on the trend chart (GET /api/history/trend), oldest first. */
export type TrendPoint = { id: string; created_at: string; view: View; score: number };
export type Trend = { shot: { code: string; name: string }; points: TrendPoint[]; capped: boolean };

export type Change = "closer" | "further" | "same";
export type CompareCell = { phase: string; metric: string; a: Mark | null; b: Mark | null; delta: number | null; change: Change | null };
export type CompareSide = { id: string; created_at: string; score: number; closest: string };
/** Two sessions side by side (GET /api/history/compare); A is always the older one. */
export type Comparison = {
  shot: { code: string; name: string };
  view: View;
  a: CompareSide;
  b: CompareSide;
  score_delta: number;
  cells: CompareCell[];
};

async function getJSON<T>(path: string): Promise<T> {
  const res = await fetch(path, { headers: { Accept: "application/json" } });
  if (res.status !== 200) {
    const body: unknown = await res.json().catch(() => null);
    const b = (typeof body === "object" && body) || {};
    throw new AnalysisError(res.status, "error" in b ? String(b.error) : "unknown", "message" in b ? String(b.message) : undefined);
  }
  return res.json();
}

export const getShotIndex = () => getJSON<ShotIndex>("/api/history");

export function getSessions(shot: string, before?: string): Promise<SessionPage> {
  const q = new URLSearchParams({ shot });
  if (before) q.set("before", before);
  return getJSON(`/api/history/sessions?${q}`);
}

export const getTrend = (shot: string) => getJSON<Trend>(`/api/history/trend?${new URLSearchParams({ shot })}`);

export const getComparison = (a: string, b: string) => getJSON<Comparison>(`/api/history/compare?${new URLSearchParams({ a, b })}`);

/** The scored points of each view, in a fixed view order. One view, one line: scores against different reference sets are never joined. */
export function byView(points: TrendPoint[]): { view: View; points: TrendPoint[] }[] {
  return (["side_on", "front_on"] as const)
    .map((view) => ({ view, points: points.filter((p) => p.view === view) }))
    .filter((g) => g.points.length > 0);
}

/** The chart's frame, in pixels. The y axis is always 0-100, the whole score scale: no zoom that makes a small change look big. */
export type Frame = { width: number; height: number; left: number; right: number; top: number; bottom: number };

export const Y_TICKS = [0, 25, 50, 75, 100];

export type Dot = { x: number; y: number; point: TrendPoint; n: number };

/** Places each session: x by session order (oldest at the left), y by score. A single session sits in the middle. */
export function layout(points: TrendPoint[], f: Frame): { dots: Dot[]; path: string; y: (score: number) => number } {
  const plotW = f.width - f.left - f.right;
  const plotH = f.height - f.top - f.bottom;
  const y = (score: number) => f.top + ((100 - score) / 100) * plotH;
  const x = (i: number) => (points.length === 1 ? f.left + plotW / 2 : f.left + (i / (points.length - 1)) * plotW);
  const dots = points.map((point, i) => ({ x: round(x(i)), y: round(y(point.score)), point, n: i + 1 }));
  const path = dots.map((d, i) => `${i === 0 ? "M" : "L"}${d.x} ${d.y}`).join(" ");
  return { dots, path, y };
}

const round = (v: number) => Math.round(v * 10) / 10;

/** The dot nearest to a pointer x (the crosshair snaps to it). */
export function nearest(dots: Dot[], x: number): Dot | undefined {
  let best: Dot | undefined;
  for (const d of dots) if (!best || Math.abs(d.x - x) < Math.abs(best.x - x)) best = d;
  return best;
}

const dayFormat = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric" });
const timeFormat = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit" });

export const day = (iso: string) => dayFormat.format(new Date(iso));
export const dayAndTime = (iso: string) => `${dayFormat.format(new Date(iso))}, ${timeFormat.format(new Date(iso))}`;

/** A delta as written in the book: a sign, then the value ("+20°", "−3°", "+0.1"). */
export function signed(metric: string, d: number): string {
  const s = format(metric, Math.abs(d));
  if (s === format(metric, 0)) return s;
  return `${d > 0 ? "+" : "−"}${s}`;
}

/** The compare sheet, phase by phase, in the server's cell order. */
export function comparePhases(cells: CompareCell[]): { phase: string; cells: CompareCell[] }[] {
  const out: { phase: string; cells: CompareCell[] }[] = [];
  for (const c of cells) {
    const last = out[out.length - 1];
    if (last && last.phase === c.phase) last.cells.push(c);
    else out.push({ phase: c.phase, cells: [c] });
  }
  return out;
}

/** At most two sessions are picked for compare; picking a third drops the oldest pick. */
export function pick(picked: string[], id: string): string[] {
  if (picked.includes(id)) return picked.filter((p) => p !== id);
  return [...picked, id].slice(-2);
}
