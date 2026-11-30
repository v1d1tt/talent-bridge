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

export type Phases = { back_foot_contact: number; front_foot_contact: number; release: number };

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
  /** "not_scored": the shot + view has no open gate (or the analysis is from before scoring). */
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

/**
 * Saves a pose sequence. The server scores it on the spot when its shot and
 * view are scored, and then asks for the key frames at the phases: cut the
 * frames the returned uploads name, not the ones sent.
 */
export async function createAnalysis(
  seq: PoseSequence,
  keyFrames: number[],
  csrf: string,
  shot: string,
  handedness: Handedness,
): Promise<{ id: string; key_frames: Upload[] }> {
  const res = await fetch("/api/analyses", {
    method: "POST",
    headers: { "Content-Type": "application/json", [CSRF_HEADER]: csrf },
    body: JSON.stringify({
      shot,
      handedness,
      pose_sequence: seq,
      key_frames: keyFrames.map((frame_index) => ({ frame_index })),
    }),
  });
  if (res.status !== 201) return fail(res);
  return res.json();
}

/** PUTs one JPEG to its signed upload URL (Azure Blob Storage, Put Blob). */
export async function uploadKeyFrame(upload: Upload, jpeg: Blob): Promise<void> {
  const res = await fetch(upload.upload_url, {
    method: "PUT",
    headers: { "x-ms-blob-type": "BlockBlob", "Content-Type": "image/jpeg" },
    body: jpeg,
  });
  if (res.status !== 201) throw new AnalysisError(res.status, "upload_failed");
}

/** Asks the server to check the uploaded key frames. */
export async function checkKeyFrames(id: string, csrf: string): Promise<Analysis> {
  const res = await fetch(`/api/analyses/${encodeURIComponent(id)}/key-frames/check`, {
    method: "POST",
    headers: { [CSRF_HEADER]: csrf },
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
