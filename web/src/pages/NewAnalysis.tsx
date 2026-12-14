import { useNavigate } from "@solidjs/router";
import { createSignal, For, Loading, Match, onCleanup, Show, Switch } from "solid-js";
import {
  AnalysisError,
  checkKeyFrames,
  confidenceWord,
  createAnalysis,
  type Detection,
  detectShot,
  getShots,
  type Group,
  type Handedness,
  type Shot,
  uploadKeyFrame,
} from "../analyses";
import { type Me } from "../me";
import { messages as m } from "../messages";
import { PitchPlan } from "../plate/Plates";
import { cancellable, isBusy, move, saveSession, showsPlate, type Step } from "../analyze/flow";
import { drawSkeleton, inkFrom } from "../pose/skeleton";
import { useSession } from "../session";

/** /analyses/new: pick or record a clip, read it on the device, confirm the detected shot, save it. */
export function NewAnalysis() {
  const session = useSession();
  return (
    <section aria-labelledby="new-heading">
      <h1 id="new-heading" class="page__title">
        {m.newAnalysis.heading}
      </h1>
      <div class="with-plate">
        <div>
          <Loading fallback={<p class="summary" role="status" />}>
            <Show
              when={session.me()}
              fallback={
                <p class="intro">
                  {m.newAnalysis.signedOut} <a href="/signin">{m.nav.signIn}</a>
                </p>
              }
            >
              {(me) => (
                <Show when={me().user.role === "athlete"} fallback={<p class="intro">{m.newAnalysis.notAthlete}</p>}>
                  <ClipReader me={me()} />
                </Show>
              )}
            </Show>
          </Loading>
        </div>
        <aside class="side-plate" aria-labelledby="where-heading">
          <h2 id="where-heading" class="sheet__title">
            {m.plates.whereToStand}
          </h2>
          <PitchPlan />
          <p class="note">{m.plates.framing}</p>
        </aside>
      </div>
    </section>
  );
}

// The pose model is loaded once per page visit and reused for every clip.
let model: Promise<import("../pose/landmarker").Loaded> | undefined;

/** "Offered now: Fast bowling, side-on." from the shot list (shot gates). */
async function offeredLine(): Promise<string> {
  const shots = await getShots().catch((): Shot[] => []);
  const parts = shots.flatMap((s: Shot) =>
    (["side_on", "front_on"] as const).filter((v) => s.scored[v]).map((v) => `${s.name}, ${m.analysis.views[v]}`),
  );
  return parts.length > 0 ? m.newAnalysis.offered(parts.join("; ")) : m.newAnalysis.noneOffered;
}

function ClipReader(props: { me: Me }) {
  const navigate = useNavigate();
  const [step, setStep] = createSignal<Step>({ kind: "idle" });
  // The step the flow is in now. Solid shows a write only after the next
  // microtask, so the flow keeps its own copy for the step table check.
  let current: Step = { kind: "idle" };
  const go = (next: Step) => {
    current = move(current, next);
    setStep(current);
  };
  // The header of a new innings: what is filmed and the hand first; the
  // view and the shot come from the clip. There is no default group: a
  // wrong one would hide the right shot from detection.
  const [group, setGroup] = createSignal<Group | null>(null);
  const [hand, setHand] = createSignal<Handedness>("right");
  const [choice, setChoice] = createSignal("");
  let plate!: HTMLDivElement;
  let canvas!: HTMLCanvasElement;
  let abort: AbortController | undefined;
  let left = false; // the page was left: no more steps, no navigation
  // Resolves the confirm step: the shot the athlete confirmed, or null (cancelled).
  let decide: ((shot: string | null) => void) | undefined;
  // Resolves the unsent step: true for Try again, false when cancelled.
  let resend: ((again: boolean) => void) | undefined;
  onCleanup(() => {
    left = true;
    abort?.abort();
    decide?.(null);
  });

  /**
   * Sends one step's request. On a bad network the read clip is kept: the
   * page says what happened and waits for Try again (or Cancel: undefined).
   * Reading a clip takes up to a minute, so it is not thrown away.
   */
  async function send<T>(kind: "detecting" | "saving", request: () => Promise<T>, signal: AbortSignal) {
    for (;;) {
      go({ kind });
      try {
        return await request();
      } catch (err) {
        if (signal.aborted || !canResend(err)) throw err;
        go({ kind: "unsent", message: unsentMessage(err, kind) });
        const again = await new Promise<boolean>((resolve) => {
          resend = resolve;
          signal.addEventListener("abort", () => resolve(false), { once: true });
        });
        resend = undefined;
        if (!again) return undefined;
      }
    }
  }

  async function read(file: File) {
    abort?.abort();
    decide?.(null);
    const controller = new AbortController();
    abort = controller;
    const signal = controller.signal;
    go({ kind: "loading" });
    let video: HTMLVideoElement | undefined;
    let ClipError: typeof import("../pose/extract").ClipError | undefined;
    let closeClip: ((v: HTMLVideoElement) => void) | undefined;
    try {
      // The MediaPipe code (about 400 KB) and the reader load only now.
      const extract = await import("../pose/extract");
      ({ ClipError, closeClip } = extract);
      video = await extract.openClip(file);
      const { loadLandmarker } = await import("../pose/landmarker");
      model ??= loadLandmarker();
      // Cancel works while the model loads (B3); the load goes on and the
      // next clip reuses it.
      const loaded = await untilAborted(
        model.catch((err: unknown) => {
          model = undefined; // try again with the next clip
          throw err;
        }),
        signal,
      );

      // The live preview: the video frame being read, with the stick figure over it.
      plate.replaceChildren(video, canvas);
      plate.style.aspectRatio = `${video.videoWidth} / ${video.videoHeight}`;
      canvas.width = Math.min(960, video.videoWidth);
      canvas.height = Math.round((canvas.width * video.videoHeight) / video.videoWidth);
      const ctx = canvas.getContext("2d");
      const ink = inkFrom(plate);

      const { sequence } = await extract.extractPose(
        video,
        loaded,
        (p) => {
          go({ kind: "reading", done: p.done, total: p.total });
          if (ctx) drawSkeleton(ctx, p.frame, ink);
        },
        signal,
      );

      // Shot detection, then the athlete confirms or changes the shot. The
      // video stays open meanwhile: the key frames are cut after the save.
      const detection = await send(
        "detecting",
        () => detectShot(sequence, props.me.csrf_token, hand(), group() ?? "batting", signal),
        signal,
      );
      signal.throwIfAborted();
      if (!detection) return;
      if (!detection.guess) {
        const why = detection.candidates.find((c) => c.message)?.message ?? m.newAnalysis.noMatch;
        go({ kind: "nomatch", message: why, offered: await offeredLine() });
        return;
      }
      setChoice(detection.guess.code);
      go({ kind: "confirm", detection });
      const shot = await new Promise<string | null>((resolve) => {
        decide = resolve;
        signal.addEventListener("abort", () => resolve(null), { once: true });
      });
      decide = undefined;
      if (shot === null) {
        if (!left) go({ kind: "idle" });
        return;
      }

      const clip = video;
      const key = crypto.randomUUID(); // one save, however often it is sent
      const id = await send(
        "saving",
        () =>
          saveSession({
            create: () => createAnalysis(sequence, props.me.csrf_token, shot, hand(), key),
            cut: (frame) => extract.cutJpeg(clip, frame),
            upload: (u, jpeg, timeout) => uploadKeyFrame(u, jpeg, timeout),
            check: (saved) => checkKeyFrames(saved, props.me.csrf_token),
            onStep: (s) => !left && go(s),
          }),
        signal,
      );
      // Saved: the result page shows any picture that did not upload (B1).
      if (id && !left) navigate(`/analyses/${id}`);
      else if (!left) go({ kind: "idle" });
    } catch (err) {
      if (left) return;
      if (signal.aborted) {
        go({ kind: "idle" });
        return;
      }
      if (err instanceof AnalysisError && err.status === 422 && err.code === "no_shot_offered") {
        go({ kind: "nomatch", message: err.reason ?? m.newAnalysis.noMatch, offered: await offeredLine() });
        return;
      }
      go({ kind: "failed", message: messageFor(err, ClipError, current.kind === "saving") });
    } finally {
      if (video) closeClip?.(video);
      if (abort === controller) abort = undefined;
    }
  }

  function picked(e: Event & { currentTarget: HTMLInputElement }) {
    const file = e.currentTarget.files?.[0];
    e.currentTarget.value = ""; // the same file can be picked again
    if (file) void read(file);
  }

  const busy = () => isBusy(step());
  const confirming = () => {
    const s = step();
    return s.kind === "confirm" ? s.detection : undefined;
  };

  return (
    <>
      <p class="intro">{m.newAnalysis.intro}</p>
      <div class="innings">
        <fieldset class="entry__field entry__choices" disabled={busy()}>
          <legend class="entry__label">{m.newAnalysis.group}</legend>
          <For each={["batting", "pace", "spin"] as const}>
            {(g) => (
              <label class="entry__choice">
                <input type="radio" name="group" value={g} checked={group() === g} onChange={() => setGroup(g)} />
                {m.newAnalysis.groups[g]}
              </label>
            )}
          </For>
          <span class="entry__hint">{m.newAnalysis.groupHint}</span>
        </fieldset>
        <fieldset class="entry__field entry__choices" disabled={busy()}>
          <legend class="entry__label">{m.newAnalysis.hand}</legend>
          <For each={["right", "left"] as const}>
            {(h) => (
              <label class="entry__choice">
                <input type="radio" name="handedness" value={h} checked={hand() === h} onChange={() => setHand(h)} />
                {m.newAnalysis[h]}
              </label>
            )}
          </For>
          <span class="entry__hint">{m.newAnalysis.handHint}</span>
        </fieldset>
        <Show when={confirming()}>{(d) => <Confirm detection={d()} choice={choice()} onChoose={setChoice} />}</Show>
      </div>
      <Show when={confirming()}>
        <div class="pick">
          <button type="button" class="action action--primary" onClick={() => decide?.(choice())}>
            {m.newAnalysis.confirm}
          </button>
          <button type="button" class="action" onClick={() => abort?.abort()}>
            {m.newAnalysis.cancel}
          </button>
        </div>
      </Show>
      <Show when={!busy() && !group()}>
        <p class="note">{m.newAnalysis.groupFirst}</p>
      </Show>
      <Show when={!busy() && group()}>
        <div class="pick">
          <label class="action action--primary action--file">
            <input type="file" accept="video/*" capture="environment" class="sr-only" onChange={picked} />
            {m.newAnalysis.record}
          </label>
          <label class="action action--file">
            <input type="file" accept="video/*" class="sr-only" onChange={picked} />
            {m.newAnalysis.choose}
          </label>
        </div>
      </Show>
      <p class="note">{m.newAnalysis.privacy}</p>

      <div class="plate plate--live" ref={plate} hidden={!showsPlate.includes(step().kind)}>
        <canvas ref={canvas} aria-hidden="true" />
      </div>

      <Switch>
        <Match when={step().kind === "loading"}>
          <p class="summary" role="status">
            {m.newAnalysis.loadingModel}
          </p>
        </Match>
        <Match when={step().kind === "reading" && (step() as Extract<Step, { kind: "reading" }>)}>
          {(s) => (
            <div class="progress">
              <progress max={s().total} value={s().done} aria-label={m.newAnalysis.readingLabel} />
              <p class="summary" role="status">
                {m.newAnalysis.reading(s().done, s().total)}
              </p>
            </div>
          )}
        </Match>
        <Match when={step().kind === "detecting"}>
          <p class="summary" role="status">
            {m.newAnalysis.detecting}
          </p>
        </Match>
        <Match when={step().kind === "saving"}>
          <p class="summary" role="status">
            {m.newAnalysis.saving}
          </p>
        </Match>
        <Match when={step().kind === "pictures"}>
          <p class="summary" role="status">
            {m.newAnalysis.uploading}
          </p>
        </Match>
        <Match when={step().kind === "checking" || step().kind === "saved"}>
          <p class="summary" role="status">
            {m.newAnalysis.checking}
          </p>
        </Match>
        <Match when={step().kind === "unsent" && (step() as Extract<Step, { kind: "unsent" }>)}>
          {(s) => (
            <>
              <p class="summary summary--fault" role="alert">
                {s().message}
              </p>
              <button type="button" class="action action--primary" onClick={() => resend?.(true)}>
                {m.newAnalysis.tryAgain}
              </button>
            </>
          )}
        </Match>
        <Match when={step().kind === "nomatch" && (step() as Extract<Step, { kind: "nomatch" }>)}>
          {(s) => (
            <div role="alert">
              <p class="summary summary--fault">{s().message}</p>
              <p class="note">{s().offered}</p>
            </div>
          )}
        </Match>
        <Match when={step().kind === "failed" && (step() as Extract<Step, { kind: "failed" }>)}>
          {(s) => (
            <p class="summary summary--fault" role="alert">
              {s().message}
            </p>
          )}
        </Match>
      </Switch>
      <Show when={cancellable.includes(step().kind)}>
        <button type="button" class="action" onClick={() => abort?.abort()}>
          {m.newAnalysis.cancel}
        </button>
      </Show>
    </>
  );
}

/** Waits for `p`, or rejects with the abort reason as soon as `signal` aborts. */
function untilAborted<T>(p: Promise<T>, signal: AbortSignal): Promise<T> {
  if (signal.aborted) return Promise.reject(signal.reason);
  return new Promise((resolve, reject) => {
    const cancel = () => reject(signal.reason);
    signal.addEventListener("abort", cancel, { once: true });
    p.then(resolve, reject).finally(() => signal.removeEventListener("abort", cancel));
  });
}

/**
 * The detected shot, written into the innings header: the view, the shot
 * in ink with the confidence in words and a small number, and a select to
 * change it to another shot offered in this view (owner's choices, slice 6).
 */
function Confirm(props: { detection: Detection; choice: string; onChoose: (code: string) => void }) {
  const d = () => props.detection;
  const guess = () => d().guess!;
  const others = () => d().candidates.filter((c) => c.shot !== guess().code);
  const second = () => others().find((c) => c.distance !== null);
  const how = () => {
    const c = d().confidence;
    if (c === null) return m.newAnalysis.onlyOffered(m.analysis.views[d().view] ?? "");
    return m.newAnalysis.confidence(confidenceWord(c), c, second()?.name);
  };
  return (
    <>
      <div class="entry__field">
        <span class="entry__label">{m.newAnalysis.view}</span>
        <span class="entry__value">{m.analysis.views[d().view]}</span>
      </div>
      <div class="entry__field">
        <span class="entry__label">{m.newAnalysis.shot}</span>
        <span class="entry__value entry__value--ink" aria-live="polite">
          {d().candidates.find((c) => c.shot === props.choice)?.name ?? guess().name}
        </span>
        <span class="entry__hint">{props.choice === guess().code ? how() : m.newAnalysis.changed(guess().name)}</span>
        <Show when={others().length > 0}>
          <label class="entry__change">
            <span class="entry__hint">{m.newAnalysis.change}</span>
            <select name="shot" onChange={(e) => props.onChoose(e.currentTarget.value)}>
              <For each={d().candidates}>
                {(c) => (
                  <option value={c.shot} selected={c.shot === props.choice} disabled={c.distance === null}>
                    {c.distance === null ? `${c.name} ${m.newAnalysis.notFound}` : c.name}
                  </option>
                )}
              </For>
            </select>
          </label>
        </Show>
      </div>
    </>
  );
}

/** False when sending the same thing again cannot help: the server refused the clip itself, or the day's limit. */
function canResend(err: unknown) {
  if (!(err instanceof AnalysisError)) return true; // no answer: lost, or too slow
  return err.code !== "daily_limit" && ![400, 413, 422].includes(err.status);
}

function unsentMessage(err: unknown, kind: "detecting" | "saving") {
  const e = m.newAnalysis.errors;
  if (err instanceof AnalysisError) {
    if (err.status === 401) return e.signedOut;
    if (err.status === 429 && err.reason) return err.reason;
  }
  if (kind === "detecting") return e.notFoundYet;
  // With no answer at all the save may have reached the server.
  return err instanceof AnalysisError && err.status >= 500 ? e.save : e.unconfirmed;
}

function messageFor(err: unknown, ClipError: typeof import("../pose/extract").ClipError | undefined, saving: boolean): string {
  const e = m.newAnalysis.errors;
  if (ClipError && err instanceof ClipError) {
    switch (err.code) {
      case "too_short":
        return e.too_short(err.seconds);
      case "too_long":
        return e.too_long(err.seconds);
      default:
        return e[err.code];
    }
  }
  if (err instanceof AnalysisError) {
    if (err.status === 429) return (err.code === "detect_limit" || err.code === "save_limit") && err.reason ? err.reason : e.daily;
    if (err.status === 422 && err.reason) return err.reason; // the server's plain-English reason
    return e.save;
  }
  return saving ? e.save : e.model;
}
