// The athlete's clip flow on /analyses/new as an explicit state machine
// (docs/state-machines.md, machine 1). The page shows exactly what the
// current step says; `moves` is the only list of which step may follow
// which, and every derived question (busy? plate shown? cancel?) reads it
// from one place.
import type { Detection, Upload } from "../analyses";

export type Step =
  | { kind: "idle" }
  | { kind: "loading" } // the pose model loads (about 15 MB the first time)
  | { kind: "reading"; done: number; total: number }
  | { kind: "detecting" }
  | { kind: "confirm"; detection: Detection }
  | { kind: "saving" } // POST /api/analyses: the numbers and the score
  | { kind: "pictures"; id: string } // saved; the key frames upload
  | { kind: "checking"; id: string } // saved; the server checks the uploads
  | { kind: "saved"; id: string } // the end: the page opens the result
  | { kind: "unsent"; message: string } // the request failed; the read clip is kept
  | { kind: "nomatch"; message: string; offered: string }
  | { kind: "failed"; message: string };

export type Kind = Step["kind"];

/**
 * Which step may follow which. A new clip starts from a resting step; Cancel
 * (or leaving the page) goes back to idle from the steps before the save.
 * A request that fails (detect or save) goes to `unsent`, where the read
 * clip waits for Try again. A save sent again carries the same key, so it
 * stores one analysis. From `pictures` on, the analysis exists: the only way
 * out is `saved`, so a later error can never say "not saved" (B1).
 */
export const moves: Readonly<Record<Kind, readonly Kind[]>> = {
  idle: ["loading"],
  loading: ["reading", "idle", "failed"],
  reading: ["reading", "detecting", "idle", "failed"],
  detecting: ["confirm", "nomatch", "idle", "failed", "unsent"],
  confirm: ["saving", "idle"],
  saving: ["pictures", "saved", "nomatch", "failed", "unsent"],
  unsent: ["detecting", "saving", "idle"],
  pictures: ["checking", "saved"],
  checking: ["saved"],
  saved: [],
  nomatch: ["loading"],
  failed: ["loading"],
};

/** Steps where nothing runs: a new clip may be picked. */
export const resting: readonly Kind[] = ["idle", "nomatch", "failed"];
/** Steps that show the live plate (the clip with the stick figure). */
export const showsPlate: readonly Kind[] = ["reading", "detecting", "confirm", "saving", "unsent", "pictures", "checking"];
/** Steps the athlete can cancel with the Cancel button (confirm has its own). */
export const cancellable: readonly Kind[] = ["loading", "reading", "detecting", "unsent"];

export const isBusy = (s: Step) => !resting.includes(s.kind);

/**
 * The step after `from`. A move the table does not allow is a bug in the
 * page: in development and tests it throws; in production the page takes
 * the step anyway rather than freeze.
 */
export function move(from: Step, to: Step): Step {
  if (!moves[from.kind].includes(to.kind)) {
    const msg = `clip flow: ${from.kind} -> ${to.kind} is not allowed`;
    if (import.meta.env.DEV) throw new Error(msg);
    console.warn(msg);
  }
  return to;
}

/** How long one key frame upload to Blob Storage may take (B4). */
export const UPLOAD_TIMEOUT_MS = 30_000;

export type SaveDeps = {
  create: () => Promise<{ id: string; key_frames: Upload[] }>;
  cut: (frameIndex: number) => Promise<Blob>;
  upload: (u: Upload, jpeg: Blob, signal: AbortSignal) => Promise<void>;
  check: (id: string) => Promise<unknown>;
  /** Called with each step from `pictures` on (the analysis is saved). */
  onStep: (s: Step) => void;
};

/**
 * Saves the analysis, then its key frames. An error of the save itself is
 * thrown (nothing was stored). Once the server answered 201 the analysis
 * exists: a still that cannot be cut, an upload that fails or stalls, or a
 * check that fails only leaves that picture "not uploaded" (the result page
 * shows it, and the server's sweep settles it). It returns the id.
 */
export async function saveSession(d: SaveDeps): Promise<string> {
  const saved = await d.create();
  if (saved.key_frames.length > 0) {
    d.onStep({ kind: "pictures", id: saved.id });
    for (const u of saved.key_frames) {
      await d
        .cut(u.frame_index)
        .then((jpeg) => d.upload(u, jpeg, AbortSignal.timeout(UPLOAD_TIMEOUT_MS)))
        .catch(() => undefined);
    }
    d.onStep({ kind: "checking", id: saved.id });
    await d.check(saved.id).catch(() => undefined);
  }
  d.onStep({ kind: "saved", id: saved.id });
  return saved.id;
}
