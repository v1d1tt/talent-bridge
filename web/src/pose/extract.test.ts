import { afterEach, describe, expect, test, vi } from "vitest";
import { ClipError, seek, SEEK_TIMEOUT_MS } from "./extract";

/** A video element stand-in whose decoder may never answer a seek. */
function fakeVideo(answers: boolean) {
  const v = new EventTarget() as EventTarget & { currentTime: number; readyState: number };
  let t = 0;
  Object.defineProperty(v, "currentTime", {
    get: () => t,
    set: (s: number) => {
      t = s;
      if (answers) setTimeout(() => v.dispatchEvent(new Event("seeked")), 5);
    },
  });
  v.readyState = 4;
  return v as unknown as HTMLVideoElement;
}

afterEach(() => vi.useRealTimers());

// State-machine pass, bug B2: a seek the decoder never answers used to hang
// "Reading frame n of m" (and "Saving the key frames…") for ever, and Cancel
// did nothing. A seek now ends: done, a time limit, or the cancel.
describe("seek", () => {
  test("resolves when the video answers", async () => {
    await expect(seek(fakeVideo(true), 0.5)).resolves.toBeUndefined();
  });

  test("a seek the video never answers fails after the time limit", async () => {
    vi.useFakeTimers();
    const done = seek(fakeVideo(false), 0.5);
    const check = expect(done).rejects.toEqual(new ClipError("stalled"));
    await vi.advanceTimersByTimeAsync(SEEK_TIMEOUT_MS + 1);
    await check;
  });

  test("Cancel ends a seek the video never answers", async () => {
    const controller = new AbortController();
    const done = seek(fakeVideo(false), 0.5, controller.signal);
    controller.abort();
    await expect(done).rejects.toMatchObject({ name: "AbortError" });
  });

  test("an already cancelled read does not seek", async () => {
    const controller = new AbortController();
    controller.abort();
    await expect(seek(fakeVideo(true), 0.5, controller.signal)).rejects.toMatchObject({ name: "AbortError" });
  });
});
