import { describe, expect, it } from "vitest";
import { fixFirst, METRICS, PHASES, sheetRows, type Fault, type Mark } from "./sheet";

const mark = (phase: string, metric: string, value: number, extra: Partial<Mark> = {}): Mark => ({
  phase,
  metric,
  value,
  seen: true,
  ranged: true,
  lo: 150,
  hi: 170,
  fault: false,
  ...extra,
});

describe("the result sheet", () => {
  it("has the three phases as rows and the five metrics as columns, in time order", () => {
    expect(PHASES).toEqual(["back_foot_contact", "front_foot_contact", "release"]);
    expect(METRICS).toEqual(["front_knee", "bowling_elbow", "trunk_lean", "hip_shoulder_separation", "stride_length"]);
  });

  it("marks each cell: fine, fault, not seen, no range, or not read at this phase", () => {
    const rows = sheetRows([
      mark("front_foot_contact", "front_knee", 160),
      mark("release", "front_knee", 124, { fault: true, lo: 158, hi: 170 }),
      mark("release", "bowling_elbow", 61, { seen: false }),
      mark("release", "trunk_lean", 30, { ranged: false }),
    ]);
    const cell = (phase: string, metric: string) =>
      rows.find((r) => r.phase === phase)!.cells.find((c) => c.metric === metric)!;
    expect(cell("front_foot_contact", "front_knee").kind).toBe("fine");
    expect(cell("release", "front_knee")).toMatchObject({ kind: "fault", text: "124°", range: "pros 158–170°" });
    expect(cell("release", "bowling_elbow").kind).toBe("unseen");
    expect(cell("release", "trunk_lean").kind).toBe("unranged");
    expect(cell("back_foot_contact", "stride_length").kind).toBe("unused");
    expect(rows.flatMap((r) => r.cells)).toHaveLength(15);
  });

  it("writes stride in torso lengths with one decimal, angles in whole degrees", () => {
    const [ffc] = sheetRows([mark("front_foot_contact", "stride_length", 2.06, { lo: 1.7, hi: 2.3 })]).filter(
      (r) => r.phase === "front_foot_contact",
    );
    expect(ffc.cells.find((c) => c.metric === "stride_length")).toMatchObject({ text: "2.1", range: "pros 1.7–2.3" });
  });

  it("numbers the cells in reading order and puts faults last, for the ink-in animation", () => {
    const rows = sheetRows([
      mark("back_foot_contact", "trunk_lean", -5),
      mark("release", "front_knee", 124, { fault: true }),
      mark("release", "trunk_lean", 30),
    ]);
    const used = rows.flatMap((r) => r.cells).filter((c) => c.kind !== "unused");
    const order = used.map((c) => c.order);
    expect(new Set(order).size).toBe(order.length);
    const fault = used.find((c) => c.kind === "fault")!;
    expect(Math.max(...order)).toBe(fault.order);
  });
});

describe("fix first", () => {
  const f = (metric: string, phase: string, value: number, lo: number, hi: number): Fault => ({
    metric,
    phase,
    value,
    lo,
    hi,
    size: 2,
    weight: 1,
  });

  it("names the metric, the phase, the athlete's value and the pros' range", () => {
    const note = fixFirst(f("front_knee", "release", 124, 158, 170));
    expect(note.title).toBe("Front knee at release");
    expect(note.numbers).toBe("You: 124°. Pros: 158–170°.");
    expect(note.advice).toMatch(/bends more than the pros/);
  });

  it("writes negative ranges with a real minus sign and 'to'", () => {
    expect(fixFirst(f("trunk_lean", "back_foot_contact", -15, -7, -1)).numbers).toBe("You: −15°. Pros: −7 to −1°.");
  });

  it("gives advice for the direction of the fault", () => {
    expect(fixFirst(f("stride_length", "front_foot_contact", 1.2, 1.7, 2.3)).advice).toMatch(/shorter/);
    expect(fixFirst(f("stride_length", "front_foot_contact", 2.9, 1.7, 2.3)).advice).toMatch(/longer/);
  });
});

describe("a batting sheet", () => {
  it("lays out the shot's own rows and columns, lengths to one decimal", () => {
    const mk = (phase: string, metric: string, value: number): Mark => ({ phase, metric, value, seen: true, ranged: true, lo: value - 1, hi: value + 1, fault: false });
    const rows = sheetRows(
      [mk("stance", "stance_width", 0.84), mk("contact", "front_knee", 151.2), mk("contact", "head_position", -0.26)],
      ["stance", "stride", "contact"],
      ["front_knee", "head_position", "stance_width"],
    );
    expect(rows.map((r) => r.phase)).toEqual(["stance", "stride", "contact"]);
    expect(rows[0].cells.map((c) => c.text)).toEqual(["–", "–", "0.8"]);
    expect(rows[2].cells.map((c) => c.text)).toEqual(["151°", "−0.3", "–"]);
    expect(rows[1].cells.every((c) => c.kind === "unused")).toBe(true);
  });
});
