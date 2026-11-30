import { createSignal, For, Show } from "solid-js";
import { messages as m } from "../messages";
import {
  MAX_DETAILS,
  ModerationError,
  REASONS,
  sendReport,
  type Reason,
  type ReportTarget,
} from "../moderation";

const t = m.report;

/**
 * The Report form, written inline under the row it is about (owner's
 * choice, 2026-11-30). kind "profile": a coach reports an athlete's card
 * (id: the athlete's id). kind "request": an athlete reports a request they
 * got (id: the request's id) and picks the coach or the message.
 */
export function ReportForm(props: {
  formId: string;
  kind: "profile" | "request";
  id: string;
  name: string;
  csrf: string;
  onClose: () => void;
  onSent: () => void;
}) {
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");
  const [length, setLength] = createSignal(0);

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    // Solid applies signal writes on the next tick: read the form itself.
    const data = new FormData(e.currentTarget as HTMLFormElement);
    const target: ReportTarget =
      props.kind === "profile"
        ? "profile"
        : data.get("what") === "contact_request"
          ? "contact_request"
          : "coach";
    setBusy(true);
    setError("");
    try {
      await sendReport(
        {
          target,
          id: props.id,
          reason: String(data.get("reason") ?? "") as Reason,
          details: String(data.get("details") ?? ""),
        },
        props.csrf,
      );
      props.onSent();
    } catch (err) {
      if (err instanceof ModerationError && err.code === "already_reported") {
        props.onSent(); // the admin has it already: the same end state
        return;
      }
      setError(
        err instanceof ModerationError && err.reason ? err.reason : t.failed,
      );
      setBusy(false);
    }
  }

  const title = () =>
    (props.kind === "profile"
      ? t.titles.profile
      : t.titles.contact_request)(props.name);

  return (
    <form
      id={props.formId}
      class="request-form report-form"
      aria-labelledby={`${props.formId}-title`}
      onSubmit={(e) => void submit(e)}
    >
      <h2 id={`${props.formId}-title`} class="sheet__title">
        {title()}
      </h2>
      <Show when={props.kind === "request"}>
        <fieldset class="entry__field entry__choices report-form__what">
          <legend class="entry__label">{t.what}</legend>
          <label class="entry__choice">
            <input type="radio" name="what" value="coach" checked />
            {t.whatCoach}
          </label>
          <label class="entry__choice">
            <input type="radio" name="what" value="contact_request" />
            {t.whatMessage}
          </label>
        </fieldset>
      </Show>
      <label class="entry__field">
        <span class="entry__label">{t.reason}</span>
        <select name="reason" required>
          <option value="" />
          <For each={REASONS}>
            {(r) => <option value={r}>{t.reasons[r]}</option>}
          </For>
        </select>
      </label>
      <label class="entry__field request-form__message">
        <span class="entry__label">{t.details}</span>
        <span class="entry__hint" id={`${props.formId}-hint`}>
          {t.detailsHint}
        </span>
        <textarea
          name="details"
          rows="3"
          maxlength={MAX_DETAILS}
          aria-describedby={`${props.formId}-hint ${props.formId}-count`}
          onInput={(e) => setLength(e.currentTarget.value.length)}
        />
        <span
          class="entry__hint request-form__count"
          id={`${props.formId}-count`}
          aria-live="polite"
        >
          {length()} / {MAX_DETAILS}
        </span>
      </label>
      <p class="summary summary--fault" role="alert">
        {error()}
      </p>
      <div class="request-form__actions">
        <button
          type="submit"
          class="action action--primary"
          aria-busy={busy() ? "true" : "false"}
          disabled={busy()}
        >
          {busy() ? t.sending : t.send}
        </button>
        <button type="button" class="action" onClick={() => props.onClose()}>
          {t.cancel}
        </button>
      </div>
    </form>
  );
}

/** The quiet "Report" link that opens the form, or the line that says it was sent. */
export function ReportToggle(props: {
  formId: string;
  open: boolean;
  sent: boolean;
  onOpen: () => void;
}) {
  return (
    <Show
      when={!props.sent}
      fallback={
        <span class="report-sent" role="status">
          {t.sent}
        </span>
      }
    >
      <Show when={!props.open}>
        <button
          type="button"
          class="link-button report-link"
          aria-expanded="false"
          aria-controls={props.formId}
          onClick={() => props.onOpen()}
        >
          {t.open}
        </button>
      </Show>
    </Show>
  );
}
