// The browser side of the admin's reference register: save a pro
// reference (the pose sequence only; the clip stays on the device), list
// the register, read one reference, and read the shot gates.
import { call, CSRF_HEADER, fail as failWith, readJSON, SAVE_KEY_HEADER, SLOW_TIMEOUT_MS } from "./api";
import { AnalysisError } from "./analyses";
import type { PoseSequence } from "./pose/types";


export type View = "side_on" | "front_on";
export type Handedness = "right" | "left";
export type Discipline = "batting" | "bowling";

export type Reference = {
  id: string;
  shot: string;
  shot_name: string;
  discipline: Discipline;
  view: View;
  player: string;
  handedness: Handedness;
  source: string;
  /** browser: made on this page. legacy_csv: imported from the 2026 hackathon files (ADR 0008). */
  origin: "browser" | "legacy_csv";
  fps: number;
  frame_count: number;
  duration_s: number;
  created_at: string;
};

export type ReferenceWithPose = Reference & { pose_sequence: PoseSequence };

export type Gate = {
  shot: string;
  shot_name: string;
  discipline: Discipline;
  view: View;
  /** Browser references: these count toward the gate. */
  references: number;
  /** Old CSV references: shown, not counted. */
  legacy_references: number;
  lopo_passed: boolean;
  /** When the leave-one-pro-out test last ran; null for shot + views with no scorer yet. */
  lopo_run_at: string | null;
  enabled: boolean;
};

export type Gates = { min_references: number; gates: Gate[] };

export type NewReference = {
  shot: string;
  view: View;
  player: string;
  handedness: Handedness;
  source: string;
  pose_sequence: PoseSequence;
};

const fail = (res: Response) => failWith(res, AnalysisError);
const read = <T>(res: Response) => readJSON<T>(AnalysisError, res);

export async function createReference(ref: NewReference, csrf: string, saveKey: string): Promise<{ id: string }> {
  const res = await call(
    "/api/admin/references",
    {
      method: "POST",
      headers: { "Content-Type": "application/json", [CSRF_HEADER]: csrf, [SAVE_KEY_HEADER]: saveKey },
      body: JSON.stringify(ref),
    },
    SLOW_TIMEOUT_MS,
  );
  if (res.status !== 201) return fail(res);
  return read(res);
}

/** Removes a reference. The server closes its gate and runs the test again. */
export async function deleteReference(id: string, csrf: string): Promise<void> {
  const res = await call(`/api/admin/references/${encodeURIComponent(id)}`, {
    method: "DELETE",
    headers: { [CSRF_HEADER]: csrf },
  });
  if (res.status !== 204) return fail(res);
}

export async function listReferences(): Promise<Reference[]> {
  const res = await call("/api/admin/references", { headers: { Accept: "application/json" } });
  if (res.status !== 200) return fail(res);
  return (await read<{ references: Reference[] }>(res)).references;
}

export async function getReference(id: string): Promise<ReferenceWithPose> {
  const res = await call(`/api/admin/references/${encodeURIComponent(id)}`, { headers: { Accept: "application/json" } });
  if (res.status !== 200) return fail(res);
  return read(res);
}

export async function getShotGates(): Promise<Gates> {
  const res = await call("/api/admin/shot-gates", { headers: { Accept: "application/json" } });
  if (res.status !== 200) return fail(res);
  return read(res);
}

/** Only http(s) sources become links; anything else (a note, a javascript: URL) stays text. */
export function sourceLink(source: string): string | undefined {
  try {
    const u = new URL(source);
    return u.protocol === "https:" || u.protocol === "http:" ? u.href : undefined;
  } catch {
    return undefined;
  }
}
