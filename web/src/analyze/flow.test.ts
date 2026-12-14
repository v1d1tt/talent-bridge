import { describe, expect, test, vi } from "vitest";
import type { Upload } from "../analyses";
import { cancellable, isBusy, type Kind, move, moves, resting, saveSession, showsPlate, type Step, UPLOAD_TIMEOUT_MS } from "./flow";

const kinds = Object.keys(moves) as Kind[];
const stepOf = (kind: Kind): Step => ({ kind }) as Step;

// Every (from, to) pair: the allowed ones, and that all others are refused.
describe("the clip flow's step table", () => {
  const allowed: Record<Kind, Kind[]> = {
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

  test.each(kinds)("from %s", (from) => {
    for (const to of kinds) {
      const ok = allowed[from].includes(to);
      if (ok) expect(move(stepOf(from), stepOf(to))).toEqual(stepOf(to));
      else expect(() => move(stepOf(from), stepOf(to)), `${from} -> ${to}`).toThrow(/not allowed/);
    }
  });

  test("once saved, no step can say 'failed' or go back to idle (B1)", () => {
    for (const from of ["pictures", "checking", "saved"] as Kind[]) {
      expect(moves[from]).not.toContain("failed");
      expect(moves[from]).not.toContain("idle");
    }
  });

  test("busy, plate and cancel come from the same table", () => {
    expect(kinds.filter((k) => !isBusy(stepOf(k)))).toEqual(resting);
    // A new clip can start only from a resting step.
    expect(kinds.filter((k) => moves[k].includes("loading")).sort()).toEqual([...resting].sort());
    // Cancel goes back to idle.
    for (const k of cancellable) expect(moves[k]).toContain("idle");
    for (const k of showsPlate) expect(isBusy(stepOf(k))).toBe(true);
  });
});

const upload = (frame_index: number): Upload => ({ frame_index, upload_url: `https://blob/${frame_index}`, expires_at: "" });

describe("saveSession", () => {
  const deps = (over: Partial<Parameters<typeof saveSession>[0]> = {}) => {
    const steps: Step[] = [];
    return {
      steps,
      d: {
        create: () => Promise.resolve({ id: "a1", key_frames: [upload(10), upload(20)] }),
        cut: () => Promise.resolve(new Blob(["jpeg"])),
        upload: () => Promise.resolve(),
        check: () => Promise.resolve({}),
        onStep: (s: Step) => steps.push(s),
        ...over,
      },
    };
  };

  test("saves, uploads, checks, and ends saved", async () => {
    const { d, steps } = deps();
    await expect(saveSession(d)).resolves.toBe("a1");
    expect(steps.map((s) => s.kind)).toEqual(["pictures", "checking", "saved"]);
  });

  // B1: the analysis is stored once the server answers 201. A failed check
  // used to show "The analysis was not saved", and a retry made a duplicate.
  test("a failed check after the save still ends saved", async () => {
    const { d, steps } = deps({ check: () => Promise.reject(new TypeError("Failed to fetch")) });
    await expect(saveSession(d)).resolves.toBe("a1");
    expect(steps.at(-1)).toEqual({ kind: "saved", id: "a1" });
  });

  test("a failed cut or upload skips that picture only", async () => {
    const uploaded: number[] = [];
    const { d } = deps({
      cut: (i) => (i === 10 ? Promise.reject(new Error("stalled")) : Promise.resolve(new Blob(["x"]))),
      upload: (u) => (uploaded.push(u.frame_index), Promise.resolve()),
    });
    await expect(saveSession(d)).resolves.toBe("a1");
    expect(uploaded).toEqual([20]);
  });

  // B4: an upload that never answers ends at the time limit.
  test("each upload gets a time-limit signal", async () => {
    const spy = vi.spyOn(AbortSignal, "timeout");
    const signals: AbortSignal[] = [];
    const { d } = deps({ upload: (_u, _j, signal) => (signals.push(signal), Promise.resolve()) });
    await saveSession(d);
    expect(signals).toHaveLength(2);
    expect(spy).toHaveBeenCalledWith(UPLOAD_TIMEOUT_MS);
    spy.mockRestore();
  });

  test("an error of the save itself is thrown: nothing was stored", async () => {
    const { d, steps } = deps({ create: () => Promise.reject(new Error("500")) });
    await expect(saveSession(d)).rejects.toThrow("500");
    expect(steps).toEqual([]);
  });

  test("no key frames: straight to saved", async () => {
    const { d, steps } = deps({ create: () => Promise.resolve({ id: "a2", key_frames: [] }) });
    await expect(saveSession(d)).resolves.toBe("a2");
    expect(steps).toEqual([{ kind: "saved", id: "a2" }]);
  });
});
