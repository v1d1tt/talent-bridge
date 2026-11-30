// The coach's part of a scored result page (docs/design/ui-direction.md):
// the "Fix first" note and the other faults, each with the drills that help.
// There is no schedule: the athlete decides when to practise (owner,
// 2026-11-30). The coach agent's words are in blue ballpoint ink; the
// standard template note (the fallback) is in print ink, with a label.
import { createSignal, For, Match, Show, Switch, untrack } from "solid-js";
import type { Analysis } from "../analyses";
import { requestCoaching, type Coaching, type Drill } from "../coach";
import { messages as m } from "../messages";
import { fixFirst, type Fault } from "./sheet";

/**
 * The coach note on the page: writing -> ready | failed; failed -> writing
 * again on Try again. "failed" means the request did not answer (network,
 * 5xx, the runs used up): it is not the template note, which arrives as a
 * ready coaching with source "fallback".
 */
export type CoachState = { kind: "writing" } | { kind: "ready"; c: Coaching } | { kind: "failed" };

const code = (f: Fault) => `${f.phase}.${f.metric}`;

/**
 * Loads the coaching: the stored one, or (the first time a scored result
 * opens) the server runs the coach agent and stores it (owner's choice,
 * 2026-11-30). `retry` asks again after a failed request.
 */
export function useCoaching(analysis: () => Analysis) {
  // The analysis as it was when the page opened: its coaching is the start state.
  const a = untrack(analysis);
  const [state, setState] = createSignal<CoachState>(a.coaching ? { kind: "ready", c: a.coaching } : { kind: "writing" });
  const ask = () =>
    requestCoaching(a.id).then(
      (c) => setState({ kind: "ready", c }),
      () => setState({ kind: "failed" }),
    );
  if (!a.coaching) void ask(); // the start state is already "writing"
  const retry = () => {
    if (untrack(state).kind !== "failed") return;
    setState({ kind: "writing" });
    void ask();
  };
  return { state, retry };
}

/** The server's drills for one fault, under its note. */
function Drills(props: { drills: Drill[] }) {
  return (
    <Show when={props.drills.length > 0}>
      <div class="fault-drills">
        <p class="fault-drills__title">{m.analysis.drillsFor}</p>
        <ul class="fault-drills__list">
          <For each={props.drills}>
            {(d) => (
              <li>
                <strong class="fault-drills__name">{d.name}</strong>{" "}
                <span class="fault-drills__dose">{d.dose}</span>
                <p class="fault-drills__how">{d.description}</p>
              </li>
            )}
          </For>
        </ul>
      </div>
    </Show>
  );
}

/** The "Fix first" note and the other faults, in rank order, each with its drills. */
export function CoachNotes(props: { faults: Fault[]; state: CoachState; retry: () => void }) {
  const ready = () => (props.state.kind === "ready" ? props.state.c : undefined);
  const byAgent = () => ready()?.source === "agent";
  const standard = () => ready()?.source === "fallback";
  const failed = () => props.state.kind === "failed";
  const noteFor = (f: Fault) => (byAgent() ? ready()?.reply.others.find((o) => o.fault === code(f))?.note : undefined);
  const drillsFor = (f: Fault) => ready()?.drills?.find((d) => d.fault === code(f))?.drills ?? [];
  const first = () => props.faults[0];
  return (
    <>
      <section
        class={["coach-note", { "coach-note--print": standard() }]}
        aria-labelledby="fix-first"
        aria-busy={props.state.kind === "writing" ? "true" : "false"}
      >
        <Show when={failed()}>
          <p class="summary summary--fault" role="alert">
            {m.analysis.coachFailed}
          </p>
          <button type="button" class="action" onClick={() => props.retry()}>
            {m.analysis.coachRetry}
          </button>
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
                  <Match when={standard()}>
                    {/* The template's advice. */}
                    <p>{ready()?.reply.fix_first.note || note().advice}</p>
                  </Match>
                  <Match when={failed()}>
                    {/* The page's own words while the coach's note is missing. */}
                    <p>{note().advice}</p>
                  </Match>
                </Switch>
                <Show when={standard()}>
                  <p class="coach-note__label">{m.analysis.coachStandard}</p>
                </Show>
                <Drills drills={drillsFor(f())} />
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
                  <Drills drills={drillsFor(f)} />
                </li>
              );
            }}
          </For>
        </ol>
      </Show>
    </>
  );
}
