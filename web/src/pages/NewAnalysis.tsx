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
  type Handedness,
  type Shot,
  uploadKeyFrame,
} from "../analyses";
import { type Me } from "../me";
import { messages as m } from "../messages";
import { drawSkeleton, inkFrom } from "../pose/skeleton";
import { useSession } from "../session";

/** /analyses/new: pick or record a clip, read it on the device, confirm the detected shot, save it. */
export function NewAnalysis() {
  const session = useSession();
  return (
    <section class="sheet" aria-labelledby="new-heading">
      <h1 id="new-heading" class="page__title">
        {m.newAnalysis.heading}
      </h1>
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
    </section>
  );
}

/**
 * The steps of one clip. Each step is one state; the page shows exactly
 * what the current state says.
 */
type Step =
  | { kind: "idle" }
  | { kind: "loading" }
  | { kind: "reading"; done: number; total: number }
  | { kind: "detecting" }
  | { kind: "confirm"; detection: Detection }
  | { kind: "saving"; what: "numbers" | "pictures" | "checking" }
  | { kind: "nomatch"; message: string; offered: string }
  | { kind: "failed"; message: string };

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
  // The header of a new innings: the hand first; the view and the shot come from the clip.
  const [hand, setHand] = createSignal<Handedness>("right");
  const [choice, setChoice] = createSignal("");
  let plate!: HTMLDivElement;
  let canvas!: HTMLCanvasElement;
  let abort: AbortController | undefined;
  // Resolves the confirm step: the shot the athlete confirmed, or null (cancelled).
  let decide: ((shot: string | null) => void) | undefined;
  onCleanup(() => {
    abort?.abort();
    decide?.(null);
  });

  async function read(file: File) {
    abort?.abort();
    decide?.(null);
    const controller = new AbortController();
    abort = controller;
    setStep({ kind: "loading" });
    // The MediaPipe code (about 400 KB) and the reader load only now.
    const { ClipError, closeClip, cutJpeg, extractPose, openClip } = await import("../pose/extract");
    let video: HTMLVideoElement | undefined;
    try {
      video = await openClip(file);
      const { loadLandmarker } = await import("../pose/landmarker");
      model ??= loadLandmarker();
      const loaded = await model.catch((err: unknown) => {
        model = undefined; // try again with the next clip
        throw err;
      });

      // The live preview: the video frame being read, with the stick figure over it.
      plate.replaceChildren(video, canvas);
      plate.style.aspectRatio = `${video.videoWidth} / ${video.videoHeight}`;
      canvas.width = Math.min(960, video.videoWidth);
      canvas.height = Math.round((canvas.width * video.videoHeight) / video.videoWidth);
      const ctx = canvas.getContext("2d");
      const ink = inkFrom(plate);

      const { sequence } = await extractPose(
        video,
        loaded,
        (p) => {
          setStep({ kind: "reading", done: p.done, total: p.total });
          if (ctx) drawSkeleton(ctx, p.frame, ink);
        },
        controller.signal,
      );

      // Shot detection, then the athlete confirms or changes the shot. The
      // video stays open meanwhile: the key frames are cut after the save.
      setStep({ kind: "detecting" });
      const detection = await detectShot(sequence, props.me.csrf_token, hand());
      if (controller.signal.aborted) {
        setStep({ kind: "idle" });
        return;
      }
      if (!detection.guess) {
        const why = detection.candidates.find((c) => c.message)?.message ?? m.newAnalysis.noMatch;
        setStep({ kind: "nomatch", message: why, offered: await offeredLine() });
        return;
      }
      setChoice(detection.guess.code);
      setStep({ kind: "confirm", detection });
      const shot = await new Promise<string | null>((resolve) => {
        decide = resolve;
        controller.signal.addEventListener("abort", () => resolve(null), { once: true });
      });
      decide = undefined;
      if (shot === null) {
        setStep({ kind: "idle" });
        return;
      }

      setStep({ kind: "saving", what: "numbers" });
      const saved = await createAnalysis(sequence, props.me.csrf_token, shot, hand());
      if (saved.key_frames.length > 0) {
        setStep({ kind: "saving", what: "pictures" });
        for (const upload of saved.key_frames) {
          // A failed picture does not stop the others; the result page shows it as not uploaded.
          await cutJpeg(video, upload.frame_index)
            .then((jpeg) => uploadKeyFrame(upload, jpeg))
            .catch(() => undefined);
        }
        setStep({ kind: "saving", what: "checking" });
        await checkKeyFrames(saved.id, props.me.csrf_token);
      }
      navigate(`/analyses/${saved.id}`);
    } catch (err) {
      if (controller.signal.aborted) {
        setStep({ kind: "idle" });
        return;
      }
      if (err instanceof AnalysisError && err.status === 422 && err.code === "no_shot_offered") {
        setStep({ kind: "nomatch", message: err.reason ?? m.newAnalysis.noMatch, offered: await offeredLine() });
        return;
      }
      setStep({ kind: "failed", message: messageFor(err, ClipError, step().kind === "saving") });
    } finally {
      if (video) closeClip(video);
      if (abort === controller) abort = undefined;
    }
  }

  function picked(e: Event & { currentTarget: HTMLInputElement }) {
    const file = e.currentTarget.files?.[0];
    e.currentTarget.value = ""; // the same file can be picked again
    if (file) void read(file);
  }

  const busy = () => !["idle", "nomatch", "failed"].includes(step().kind);
  const confirming = () => {
    const s = step();
    return s.kind === "confirm" ? s.detection : undefined;
  };

  return (
    <>
      <p class="intro">{m.newAnalysis.intro}</p>
      <div class="innings">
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
      <Show when={!busy()}>
        <div class="pick">
          <label class="action action--file">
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

      <div class="plate plate--live" ref={plate} hidden={!["reading", "detecting", "confirm", "saving"].includes(step().kind)}>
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
        <Match when={step().kind === "saving" && (step() as Extract<Step, { kind: "saving" }>)}>
          {(s) => (
            <p class="summary" role="status">
              {s().what === "numbers"
                ? m.newAnalysis.saving
                : s().what === "pictures"
                  ? m.newAnalysis.uploading
                  : m.newAnalysis.checking}
            </p>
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
      <Show when={step().kind === "reading"}>
        <button type="button" class="action" onClick={() => abort?.abort()}>
          {m.newAnalysis.cancel}
        </button>
      </Show>
    </>
  );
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

function messageFor(err: unknown, ClipError: typeof import("../pose/extract").ClipError, saving: boolean): string {
  const e = m.newAnalysis.errors;
  if (err instanceof ClipError) {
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
    if (err.status === 429) return err.code === "detect_limit" && err.reason ? err.reason : e.daily;
    if (err.status === 422 && err.reason) return err.reason; // the server's plain-English reason
    return e.save;
  }
  return saving ? e.save : e.model;
}
