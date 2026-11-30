// The coach's part of a scored result page (docs/design/ui-direction.md):
// the "Fix first" note and the other faults, then the 4-week practice log.
// The coach agent's words are in blue ballpoint ink. The standard template
// note (the fallback) is in print ink, with a label that says so.
import { createSignal, For, Match, Show, Switch } from "solid-js";
import type { Analysis } from "../analyses";
import { requestCoaching, type Coaching, type Week } from "../coach";
import { messages as m } from "../messages";
import { fixFirst, METRIC_NAMES, PHASE_NAMES, type Fault } from "./sheet";

type State = { kind: "writing" } | { kind: "ready"; c: Coaching } | { kind: "failed" } | { kind: "none" };

/** The shots the drill catalogue covers (internal/coach CoachedShots). */
const COACHED_SHOTS = ["fast_bowling"];

const code = (f: Fault) => `${f.phase}.${f.metric}`;

/** "release.front_knee" -> "Front knee at release". */
export function faultName(faultCode: string): string {
  const [phase, metric] = faultCode.split(".");
  return `${METRIC_NAMES[metric] ?? metric} at ${(PHASE_NAMES[phase] ?? phase).toLowerCase()}`;
}

/**
 * Loads the coaching: the stored one, or (the first time a scored result
 * opens) the server runs the coach agent and stores it (owner's choice,
 * 2026-11-30).
 */
export function useCoaching(a: Analysis) {
  const coached = COACHED_SHOTS.includes(a.shot?.code ?? "");
  const [state, setState] = createSignal<State>(
    a.coaching ? { kind: "ready", c: a.coaching } : coached ? { kind: "writing" } : { kind: "none" },
  );
  if (!a.coaching && coached) {
    requestCoaching(a.id).then(
      (c) => setState({ kind: "ready", c }),
      () => setState({ kind: "failed" }),
    );
  }
  return state;
}

/** The "Fix first" note and the other faults, in rank order. */
export function CoachNotes(props: { faults: Fault[]; state: State }) {
  const ready = () => (props.state.kind === "ready" ? props.state.c : undefined);
  const byAgent = () => ready()?.source === "agent";
  const standard = () => props.state.kind === "failed" || ready()?.source === "fallback";
  const noteFor = (f: Fault) => (byAgent() ? ready()?.reply.others.find((o) => o.fault === code(f))?.note : undefined);
  const first = () => props.faults[0];
  return (
    <>
      <section
        class={["coach-note", { "coach-note--print": standard() }]}
        aria-labelledby="fix-first"
        aria-busy={props.state.kind === "writing" ? "true" : "false"}
      >
        <Show when={standard()}>
          <p class="coach-note__label">{m.analysis.coachStandard}</p>
        </Show>
        <Show when={byAgent() && ready()?.reply.summary}>{(s) => <p class="coach-note__lead ink-in">{s()}</p>}</Show>
        <Show
          when={first()}
          fallback={
            <h2 id="fix-first" class="coach-note__title">
              {m.analysis.noFaults}
            </h2>
          }
        >
          {(f) => {
            const note = () => fixFirst(f());
            return (
              <>
                <h2 id="fix-first" class="coach-note__title">
                  {m.analysis.fixFirst}: {note().title}
                </h2>
                <p class="coach-note__numbers">{note().numbers}</p>
                <Switch>
                  <Match when={props.state.kind === "writing"}>
                    <p class="coach-note__writing" role="status">
                      {m.analysis.coachWriting}
                    </p>
                  </Match>
                  <Match when={byAgent()}>
                    <p class="ink-in">{ready()?.reply.fix_first.note}</p>
                  </Match>
                  <Match when={standard() || props.state.kind === "none"}>
                    {/* The template's advice; the page's own words when the request failed. */}
                    <p>{ready()?.reply.fix_first.note ?? note().advice}</p>
                  </Match>
                </Switch>
              </>
            );
          }}
        </Show>
      </section>
      <Show when={props.faults.length > 1}>
        <h3 class="faults__title">{m.analysis.otherFaults}</h3>
        <ol class="faults">
          <For each={props.faults.slice(1)}>
            {(f) => {
              const note = () => fixFirst(f);
              return (
                <li>
                  <span class="mark mark--fault" aria-hidden="true">
                    ✗
                  </span>
                  <strong>{note().title}.</strong> {note().numbers}
                  <Show when={noteFor(f)}>{(n) => <p class="faults__coach ink-in">{n()}</p>}</Show>
                </li>
              );
            }}
          </For>
        </ol>
      </Show>
    </>
  );
}

/** The 4-week drill plan as a practice log: weeks as ruled columns (rows on a phone). */
export function PracticeLog(props: { state: State }) {
  const ready = () => (props.state.kind === "ready" ? props.state.c : undefined);
  const weekNote = (w: Week) =>
    ready()?.source === "agent" ? ready()?.reply.weeks.find((n) => n.week === w.week)?.note : undefined;
  return (
    <section class="practice-log" aria-labelledby="plan-heading" aria-busy={props.state.kind === "writing" ? "true" : "false"}>
      <h2 id="plan-heading" class="sheet__title">
        {m.analysis.planTitle}
      </h2>
      <Switch>
        <Match when={props.state.kind === "writing"}>
          <p class="note" role="status">
            {m.analysis.planWriting}
          </p>
        </Match>
        <Match when={props.state.kind === "failed"}>
          <p class="note">{m.analysis.planFailed}</p>
        </Match>
        <Match when={props.state.kind === "none"}>
          <p class="note">{m.analysis.planNone}</p>
        </Match>
        <Match when={ready()}>
          {(c) => (
            <>
              <p class="note">{m.analysis.planNote}</p>
              <ol class="practice-log__weeks">
                <For each={c().plan.weeks}>
                  {(w) => (
                    <li class="practice-log__week">
                      <h3 class="practice-log__head">{m.analysis.week(w.week)}</h3>
                      <Show when={w.focus.length > 0}>
                        <p class="practice-log__focus">
                          {m.analysis.worksOn} {w.focus.map(faultName).join("; ")}
                        </p>
                      </Show>
                      <ul class="practice-log__drills">
                        <For each={w.drills}>
                          {(d) => (
                            <li>
                              <strong class="practice-log__drill">{d.name}</strong>{" "}
                              <span class="practice-log__dose">{d.dose}</span>
                              <p class="practice-log__how">{d.description}</p>
                            </li>
                          )}
                        </For>
                      </ul>
                      <Show when={weekNote(w)}>{(n) => <p class="practice-log__note ink-in">{n()}</p>}</Show>
                    </li>
                  )}
                </For>
              </ol>
            </>
          )}
        </Match>
      </Switch>
    </section>
  );
}
