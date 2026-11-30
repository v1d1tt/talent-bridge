// The browser side of analyses: save the pose sequence, upload the key
// frames straight to Azure Blob Storage with the signed URLs the server
// returns, and read a saved analysis back.
import { RequestError } from "./me";
import type { Skeleton } from "./pose/overlay";
import type { PoseSequence } from "./pose/types";
import type { Coaching } from "./coach";
import type { Fault, Mark } from "./result/sheet";

const CSRF_HEADER = "X-CSRF-Token";

export type Upload = { frame_index: number; phase?: string; upload_url: string; expires_at: string };

export type KeyFrame = { frame_index: number; phase?: string; state: "pending" | "uploaded" | "rejected"; url?: string };

export type Handedness = "right" | "left";

/** A shot from GET /api/shots, with the views it is scored in (shot gates). */
export type Shot = {
  code: string;
  name: string;
  discipline: "batting" | "bowling";
  scored: { side_on: boolean; front_on: boolean };
};

/** Phase name -> frame. Bowling: back_foot_contact, front_foot_contact, release. Batting: stance, stride, contact. */
export type Phases = Record<string, number>;

export type PlatePhase = { phase: string; athlete: Skeleton; pro: Skeleton };

export type Analysis = {
  id: string;
  created_at: string;
  fps: number;
  frame_count: number;
  duration_s: number;
  pose_sequence: PoseSequence;
  key_frames_on: boolean;
  key_frames: KeyFrame[];
  /** "not_scored": saved before its shot + view was offered (slices 3-5). */
  status: "scored" | "not_scored";
  shot: { code: string; name: string } | null;
  view: "side_on" | "front_on" | null;
  handedness: Handedness | null;
  score: number | null;
  phases: Phases | null;
  closest: { id: string; player: string; cost: number } | null;
  sheet: Mark[] | null;
  faults: Fault[] | null;
  plate: PlatePhase[] | null;
  /** The coach agent's note and plan; null until it ran (POST /api/analyses/{id}/coach). */
  coaching: Coaching | null;
  /** The sheet's rows and columns, from the shot's rules (absent before slice 6). */
  phase_names?: string[];
  metric_names?: string[];
  /** Pro references left out because this clip is one of them (near-duplicates). */
  excluded?: { id: string; player: string; cost: number }[];
  /** The server's own guess of the shot when it was saved. */
  detected?: { code: string; confidence: number | null };
};

/** One offered shot of the clip's view, as detection measured it. */
export type Candidate = {
  shot: string;
  name: string;
  /** Mean DTW distance to the shot's references (degrees per aligned frame); null when its rules refuse the clip. */
  distance: number | null;
  reason?: string;
  message?: string;
};

/** POST /api/analyses/detect: the server's guess of the clip's shot. */
export type Detection = {
  view: "side_on" | "front_on";
  guess: { code: string; name: string } | null;
  /** 0..1, the gap to the second-nearest shot; null when only one shot is offered in this view. */
  confidence: number | null;
  candidates: Candidate[];
};

/** A refused request, with the server's plain-English reason when it gave one. */
export class AnalysisError extends RequestError {
  constructor(
    status: number,
    code: string,
    readonly reason?: string,
  ) {
    super(status, code);
    this.name = "AnalysisError";
  }
}

async function fail(res: Response): Promise<never> {
  const body: unknown = await res.json().catch(() => null);
  const b = (typeof body === "object" && body) || {};
  const code = "error" in b ? String(b.error) : "unknown";
  throw new AnalysisError(res.status, code, "message" in b ? String(b.message) : undefined);
}

/** Asks the server which offered shot the pose sequence is. Nothing is stored. */
export async function detectShot(seq: PoseSequence, csrf: string, handedness: Handedness): Promise<Detection> {
  const res = await fetch("/api/analyses/detect", {
    method: "POST",
    headers: { "Content-Type": "application/json", [CSRF_HEADER]: csrf },
    body: JSON.stringify({ handedness, pose_sequence: seq }),
  });
  if (res.status !== 200) return fail(res);
  return res.json();
}

/** "Clear", "Close call" or "Unsure": how far ahead of the next shot the guess is (owner's choice, slice 6). */
export function confidenceWord(c: number): "clear" | "close" | "unsure" {
  return c >= 0.3 ? "clear" : c >= 0.1 ? "close" : "unsure";
}

/**
 * Saves the pose sequence with the shot the athlete confirmed. The server
 * scores it on the spot (only an offered shot + view is accepted), then
 * asks for the key frames at the phases: cut the frames the uploads name.
 */
export async function createAnalysis(
  seq: PoseSequence,
  csrf: string,
  shot: string,
  handedness: Handedness,
): Promise<{ id: string; key_frames: Upload[] }> {
  const res = await fetch("/api/analyses", {
    method: "POST",
    headers: { "Content-Type": "application/json", [CSRF_HEADER]: csrf },
    body: JSON.stringify({ shot, handedness, pose_sequence: seq }),
  });
  if (res.status !== 201) return fail(res);
  return res.json();
}

/** PUTs one JPEG to its signed upload URL (Azure Blob Storage, Put Blob). `signal` ends a stalled upload. */
export async function uploadKeyFrame(upload: Upload, jpeg: Blob, signal?: AbortSignal): Promise<void> {
  const res = await fetch(upload.upload_url, {
    method: "PUT",
    headers: { "x-ms-blob-type": "BlockBlob", "Content-Type": "image/jpeg" },
    body: jpeg,
    signal,
  });
  if (res.status !== 201) throw new AnalysisError(res.status, "upload_failed");
}

/** Asks the server to check the uploaded key frames (at most 20 s: the sweep settles them anyway). */
export async function checkKeyFrames(id: string, csrf: string): Promise<Analysis> {
  const res = await fetch(`/api/analyses/${encodeURIComponent(id)}/key-frames/check`, {
    method: "POST",
    headers: { [CSRF_HEADER]: csrf },
    signal: AbortSignal.timeout(20_000),
  });
  if (res.status !== 200) return fail(res);
  return res.json();
}

export async function getAnalysis(id: string): Promise<Analysis> {
  const res = await fetch(`/api/analyses/${encodeURIComponent(id)}`, { headers: { Accept: "application/json" } });
  if (res.status !== 200) return fail(res);
  return res.json();
}

/** Deletes the analysis and its key frame pictures (owner only). */
export async function deleteAnalysis(id: string, csrf: string): Promise<void> {
  const res = await fetch(`/api/analyses/${encodeURIComponent(id)}`, { method: "DELETE", headers: { [CSRF_HEADER]: csrf } });
  if (res.status !== 204) return fail(res);
}

export async function getShots(): Promise<Shot[]> {
  const res = await fetch("/api/shots", { headers: { Accept: "application/json" } });
  if (res.status !== 200) return fail(res);
  return res.json();
}
