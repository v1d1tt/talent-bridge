// The result sheet of a scored analysis (docs/design/ui-direction.md):
// phases as rows, metrics as columns, the scorer's marks in each cell.
// The numbers come from the server (internal/scoring); this file only lays
// them out and words them.

/** Phases in time order (GLOSSARY: phase). */
export const PHASES = ["back_foot_contact", "front_foot_contact", "release"] as const;
/** Metrics in column order (internal/scoring/metrics.go). */
export const METRICS = ["front_knee", "bowling_elbow", "trunk_lean", "hip_shoulder_separation", "stride_length"] as const;

export const PHASE_NAMES: Record<string, string> = {
  back_foot_contact: "Back-foot contact",
  front_foot_contact: "Front-foot contact",
  release: "Release",
};

export const METRIC_NAMES: Record<string, string> = {
  front_knee: "Front knee",
  bowling_elbow: "Bowling elbow",
  trunk_lean: "Trunk lean",
  hip_shoulder_separation: "Hip–shoulder separation",
  stride_length: "Stride",
};

/** One cell as the server sends it (scoring.Mark). */
export type Mark = {
  phase: string;
  metric: string;
  value: number;
  seen: boolean;
  ranged: boolean;
  lo: number;
  hi: number;
  fault: boolean;
};

/** One fault as the server sends it (scoring.Fault), biggest first. */
export type Fault = { phase: string; metric: string; value: number; lo: number; hi: number; size: number; weight: number };

/**
 * fine: inside the pros' range (or within tolerance) · fault: a red ✗ ·
 * unseen: a joint was hidden, struck through · unranged: no pro has this
 * cell measured · unused: this metric is not read at this phase.
 */
export type CellKind = "fine" | "fault" | "unseen" | "unranged" | "unused";

export type Cell = {
  metric: string;
  kind: CellKind;
  text: string;
  range: string;
  /** Reading order for the ink-in: cells row by row, faults last. */
  order: number;
};

export type Row = { phase: string; cells: Cell[] };

const isStride = (metric: string) => metric === "stride_length";

/** A number as printed: a real minus sign, whole degrees or one decimal for stride. */
function num(metric: string, v: number): string {
  const s = isStride(metric) ? v.toFixed(1) : String(Math.round(v));
  return s.replace("-", "−").replace(/^−0(\.0)?$/, "0$1");
}

/** A value as written in the book: whole degrees, or torso lengths to one decimal. */
export function format(metric: string, v: number): string {
  return isStride(metric) ? num(metric, v) : `${num(metric, v)}°`;
}

/** "158–170°"; with a negative end, "−7 to −1°" (a dash next to a minus sign misreads). */
function span(metric: string, lo: number, hi: number): string {
  const [a, b] = [num(metric, lo), num(metric, hi)];
  const unit = isStride(metric) ? "" : "°";
  if (a === b) return `${b}${unit}`;
  return a.startsWith("−") || b.startsWith("−") ? `${a} to ${b}${unit}` : `${a}–${b}${unit}`;
}

/** "pros 158–170°": a reference range as the sheet writes it. */
export function range(metric: string, lo: number, hi: number): string {
  return `pros ${span(metric, lo, hi)}`;
}

export function sheetRows(sheet: Mark[]): Row[] {
  const rows: Row[] = PHASES.map((phase) => ({
    phase,
    cells: METRICS.map((metric): Cell => {
      const m = sheet.find((x) => x.phase === phase && x.metric === metric);
      if (!m) return { metric, kind: "unused", text: "–", range: "", order: -1 };
      const kind: CellKind = !m.seen ? "unseen" : !m.ranged ? "unranged" : m.fault ? "fault" : "fine";
      return {
        metric,
        kind,
        text: m.seen ? format(metric, m.value) : "not seen",
        range: m.ranged ? range(metric, m.lo, m.hi) : "no pro measured",
        order: 0,
      };
    }),
  }));
  const used = rows.flatMap((r) => r.cells).filter((c) => c.kind !== "unused");
  let n = 0;
  for (const c of used) if (c.kind !== "fault") c.order = n++;
  for (const c of used) if (c.kind === "fault") c.order = n++;
  return rows;
}

/** What each fault means and what to do, by direction (below or above the pros). */
const ADVICE: Record<string, { below: string; above: string }> = {
  front_knee: {
    below:
      "Your front knee bends more than the pros' here. Land on a firm front leg and keep it braced through the ball: a braced front leg turns the run-up's speed into ball speed.",
    above: "Your front leg is straighter than the pros' here. Let the knee give a little as the foot lands, then brace it.",
  },
  bowling_elbow: {
    below:
      "Your bowling arm is more bent than the pros' here. Keep the arm long through the action; the laws allow at most 15° of elbow straightening while bowling.",
    above: "Your bowling arm is straighter than the pros' here.",
  },
  trunk_lean: {
    below: "You stay more upright, or lean back further, than the pros here. Let the chest come forward over the front leg.",
    above: "You lean further forward than the pros here. Stay taller until the front foot lands.",
  },
  hip_shoulder_separation: {
    below: "Your hips and shoulders turn together. The pros keep the shoulders turned more than the hips here.",
    above:
      "Your shoulders twist much more than your hips here. Coaches watch this twist because it loads the lower back; ask a coach to check it.",
  },
  stride_length: {
    below: "Your delivery stride is shorter than the pros'.",
    above: "Your delivery stride is longer than the pros'.",
  },
};

export type Note = { title: string; numbers: string; advice: string };

/** The "Fix first" note for the biggest fault. */
export function fixFirst(f: Fault): Note {
  const unit = isStride(f.metric) ? " torso lengths" : "";
  const unitRange = `${span(f.metric, f.lo, f.hi)}${unit}`;
  const you = `${format(f.metric, f.value)}${unit}`;
  const a = ADVICE[f.metric];
  return {
    title: `${METRIC_NAMES[f.metric] ?? f.metric} at ${(PHASE_NAMES[f.phase] ?? f.phase).toLowerCase()}`,
    numbers: `You: ${you}. Pros: ${unitRange}.`,
    advice: a ? (f.value < f.lo ? a.below : a.above) : "",
  };
}
