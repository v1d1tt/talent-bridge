// The coach agent's note and the drills under each fault (internal/coach). The server
// computes every number and checks every reply (the grounding check); this
// file only fetches the stored result, or asks the server to write it.
import { fetchMe } from "./me";
import { call, CSRF_HEADER, SLOW_TIMEOUT_MS } from "./api";
import { AnalysisError } from "./analyses";

export type FaultNote = { fault: string; note: string; drills?: string[] };
/** One drill as the server picked it from the catalogue; dose = how much one practice is. */
export type Drill = { code: string; name: string; description: string; dose: string };
/** The server's drills for one fault (no schedule: the athlete decides when). */
export type FaultDrills = { fault: string; drills: Drill[] };

/** coach.View: what GET /api/analyses/{id} and POST .../coach return. */
export type Coaching = {
  /** "agent": the coach agent wrote it and it passed the grounding check. "fallback": the standard template note. */
  source: "agent" | "fallback";
  reason?: string;
  model?: string;
  reply: { summary: string; fix_first: FaultNote; others: FaultNote[] };
  drills: FaultDrills[];
  created_at: string;
};

/**
 * Asks the server for the coaching of the athlete's own scored analysis.
 * The server runs the coach agent once and stores the result, so a second
 * call returns the same note.
 */
export async function requestCoaching(id: string): Promise<Coaching> {
  const s = await fetchMe();
  if (s.kind !== "signed-in") throw new AnalysisError(401, "signed_out");
  const res = await call(
    `/api/analyses/${encodeURIComponent(id)}/coach`,
    { method: "POST", headers: { [CSRF_HEADER]: s.me.csrf_token, Accept: "application/json" } },
    SLOW_TIMEOUT_MS,
  );
  const body: unknown = await res.json().catch(() => null);
  if (res.status !== 200 || typeof body !== "object" || !body || !("coaching" in body)) {
    const code = typeof body === "object" && body && "error" in body ? String(body.error) : "unknown";
    throw new AnalysisError(res.status, code);
  }
  return body.coaching as Coaching;
}
