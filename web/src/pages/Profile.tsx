import type { JSX } from "@solidjs/web";
import { createMemo, createSignal, Errored, For, Loading, Show } from "solid-js";
import { type Me } from "../me";
import { messages as m } from "../messages";
import {
  deleteProfile,
  getPreview,
  getProfile,
  giveConsent,
  ProfileError,
  saveProfile,
  setDiscoverable,
  withdrawConsent,
  type CoachView,
  type OwnProfile,
  type Region,
} from "../profile";
import { useSession } from "../session";
import { Picture } from "../components/Picture";

const t = m.profile;
const MAX_KEY_FRAMES = 6;
const MAX_BIO = 500;

/** Shows its children only to an athlete; everyone else gets a plain reason. */
function AthleteOnly(props: { children: (me: Me) => JSX.Element }) {
  const session = useSession();
  return (
    <Loading fallback={<p class="summary" role="status" />}>
      <Show
        when={session.me()}
        fallback={
          <p class="intro">
            {t.signedOut} <a href="/signin">{m.nav.signIn}</a>
          </p>
        }
      >
        {(me) => (
          <Show when={me().user.role === "athlete"} fallback={<p class="intro">{t.notAthlete}</p>}>
            {props.children(me())}
          </Show>
        )}
      </Show>
    </Loading>
  );
}

/** /profile: the athlete's own page of the book, with a coach's-eye preview. */
export function Profile() {
  return (
    <section aria-labelledby="profile-heading">
      <h1 id="profile-heading" class="page__title">
        {t.heading}
      </h1>
      <AthleteOnly>{(me) => <ProfileBook me={me} />}</AthleteOnly>
    </section>
  );
}

type Tab = "edit" | "preview";
const TABS: Tab[] = ["edit", "preview"];

function ProfileBook(props: { me: Me }) {
  const [attempt, setAttempt] = createSignal(0);
  const loaded = createMemo(() => {
    attempt();
    return getProfile();
  });
  // Every change answers with the whole profile; the newest answer wins.
  const [latest, setLatest] = createSignal<OwnProfile>();
  const p = () => latest() ?? loaded();
  const [tab, setTab] = createSignal<Tab>("edit");

  return (
    <Errored
      fallback={(_, reset) => (
        <>
          <p class="summary summary--fault" role="alert">
            {t.failed}
          </p>
          <button type="button" class="action" onClick={() => (setAttempt((n) => n + 1), reset())}>
            {t.retry}
          </button>
        </>
      )}
    >
      <Loading fallback={<p class="summary" role="status">{t.loading}</p>}>
        <p class="profile-state" role="status">
          {/* Hidden by an admin wins: the profile is not findable whatever the switch says. */}
          <span class="tag">{p().hidden ? t.hiddenTag : p().discoverable ? t.on : t.off}</span>{" "}
          {p().hidden ? t.stateHidden : p().discoverable ? t.stateOn : t.stateOff}
          <Show when={!p().saved}>
            {" "}
            <span class="profile-state__note">{t.notSaved}</span>
          </Show>
          <Show when={p().hidden}>
            {" "}
            <span class="profile-state__hidden">{t.hidden}</span>
          </Show>
        </p>
        <Tabs tab={tab()} onPick={setTab} />
        <div role="tabpanel" id="profile-panel-edit" aria-labelledby="profile-tab-edit" hidden={tab() !== "edit"}>
          <EditForm p={p()} me={props.me} onChange={setLatest} />
          <Discoverable p={p()} me={props.me} onChange={setLatest} />
          <DeleteProfile p={p()} me={props.me} onChange={setLatest} />
        </div>
        <Show when={tab() === "preview"}>
          <div role="tabpanel" id="profile-panel-preview" aria-labelledby="profile-tab-preview">
            <Preview discoverable={p().discoverable} />
          </div>
        </Show>
      </Loading>
    </Errored>
  );
}

/** Two tabs (WAI-ARIA tabs pattern): arrow keys, Home and End move between them. */
function Tabs(props: { tab: Tab; onPick: (t: Tab) => void }) {
  const buttons: Partial<Record<Tab, HTMLButtonElement>> = {};
  function key(e: KeyboardEvent) {
    const i = TABS.indexOf(props.tab);
    const next =
      e.key === "ArrowRight" ? TABS[(i + 1) % TABS.length] : e.key === "ArrowLeft" ? TABS[(i + TABS.length - 1) % TABS.length] : e.key === "Home" ? TABS[0] : e.key === "End" ? TABS[TABS.length - 1] : undefined;
    if (!next) return;
    e.preventDefault();
    props.onPick(next);
    buttons[next]?.focus();
  }
  return (
    <div class="tabs" role="tablist" aria-label={t.tabsLabel} onKeyDown={key}>
      <For each={TABS}>
        {(name) => (
          <button
            ref={(el) => (buttons[name] = el)}
            type="button"
            role="tab"
            id={`profile-tab-${name}`}
            class="tabs__tab"
            aria-selected={props.tab === name ? "true" : "false"}
            aria-controls={`profile-panel-${name}`}
            tabindex={props.tab === name ? 0 : -1}
            onClick={() => props.onPick(name)}
          >
            {t.tabs[name]}
          </button>
        )}
      </For>
    </div>
  );
}

/** What a step of a change shows: nothing, busy, done, or the server's reason. */
type Step = { kind: "idle" } | { kind: "busy" } | { kind: "done" } | { kind: "failed"; message: string };

function reasonOf(err: unknown, fallback: string): string {
  return err instanceof ProfileError && err.reason ? err.reason : fallback;
}

const dateOf = (iso: string) => new Date(iso).toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" });
// Key frame captions also give the time: several analyses on one day are common.
const whenOf = (iso: string) =>
  new Date(iso).toLocaleString("en-GB", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });

function EditForm(props: { p: OwnProfile; me: Me; onChange: (p: OwnProfile) => void }) {
  const [step, setStep] = createSignal<Step>({ kind: "idle" });
  // The saved values until the athlete changes them. (Props are read only
  // inside these accessors: the profile may still be loading.)
  const [picked, setPicked] = createSignal<string[]>();
  const chosen = () => picked() ?? props.p.key_frame_ids;
  const [typedBio, setTypedBio] = createSignal<number>();
  const bioLength = () => typedBio() ?? props.p.bio.length;

  function toggle(id: string, on: boolean) {
    const c = chosen().filter((x) => x !== id);
    setPicked(on ? [...c, id] : c);
  }

  async function save(e: SubmitEvent & { currentTarget: HTMLFormElement }) {
    e.preventDefault();
    // Read the values from the form at submit time (Solid 2 applies signal
    // writes on the next tick; the form holds the current values).
    const f = new FormData(e.currentTarget);
    const s = (k: string) => String(f.get(k) ?? "");
    setStep({ kind: "busy" });
    try {
      const saved = await saveProfile(
        {
          display_name: s("display_name"),
          age_band: s("age_band"),
          region: s("region"),
          handedness: s("handedness"),
          bio: s("bio"),
          contact: { email: s("email"), phone: s("phone"), note: s("note") },
          key_frame_ids: f.getAll("key_frame").map(String),
        },
        props.me.csrf_token,
      );
      props.onChange(saved);
      setPicked(undefined);
      setStep({ kind: "done" });
    } catch (err) {
      setStep({ kind: "failed", message: reasonOf(err, t.failedSave) });
    }
  }

  const groups = () =>
    (["state", "union_territory", "outside_india"] as const).map((kind) => ({
      kind,
      regions: props.p.options.regions.filter((r: Region) => r.kind === kind),
    }));

  return (
    <form class="entry profile-form" onSubmit={save} aria-describedby="profile-save-status">
      <h2 class="sheet__title">{t.cardHeading}</h2>
      <p class="note profile-form__intro">{t.cardIntro}</p>

      <label class="entry__field">
        <span class="entry__label">{t.displayName}</span>
        <input name="display_name" type="text" required maxlength={40} autocomplete="nickname" value={props.p.display_name} />
        <span class="entry__hint">{t.displayNameHint}</span>
      </label>

      <label class="entry__field">
        <span class="entry__label">{t.ageBand}</span>
        <select name="age_band">
          <option value="" selected={!props.p.age_band}>
            {t.pick}
          </option>
          <For each={props.p.options.age_bands}>
            {(b) => (
              <option value={b.code} selected={props.p.age_band === b.code}>
                {b.name}
              </option>
            )}
          </For>
        </select>
        <span class="entry__hint">{t.ageBandHint}</span>
      </label>

      <label class="entry__field">
        <span class="entry__label">{t.region}</span>
        <select name="region">
          <option value="" selected={!props.p.region}>
            {t.pick}
          </option>
          <For each={groups()}>
            {(g) => (
              <optgroup label={t.regionGroups[g.kind]}>
                <For each={g.regions}>
                  {(r) => (
                    <option value={r.code} selected={props.p.region === r.code}>
                      {r.name}
                    </option>
                  )}
                </For>
              </optgroup>
            )}
          </For>
        </select>
      </label>

      <fieldset class="entry__field entry__choices">
        <legend class="entry__label">{t.handedness}</legend>
        <For each={["right", "left", ""] as const}>
          {(h) => (
            <label class="entry__choice">
              <input type="radio" name="handedness" value={h} checked={(props.p.handedness ?? "") === h} />
              {h ? t.hands[h] : t.notGiven}
            </label>
          )}
        </For>
      </fieldset>

      <label class="entry__field">
        <span class="entry__label">{t.bio}</span>
        <textarea
          name="bio"
          rows={4}
          maxlength={MAX_BIO}
          value={props.p.bio}
          onInput={(e) => setTypedBio(e.currentTarget.value.length)}
        />
        <span class="entry__hint">{t.bioHint(bioLength(), MAX_BIO)}</span>
      </label>

      <fieldset class="entry__field frames">
        <legend class="entry__label">{t.framesHeading}</legend>
        <span class="entry__hint">
          <Show when={props.p.key_frame_choices.length > 0} fallback={props.p.key_frames_on ? t.framesNone : t.framesOff}>
            {t.framesIntro} {t.framesCount(chosen().length, MAX_KEY_FRAMES)}.
          </Show>
        </span>
        <Show when={props.p.key_frame_choices.length > 0}>
          <span class="entry__hint frames__warning">{t.framesOwnOnly}</span>
        </Show>
        <Show when={props.p.key_frames_on && props.p.key_frame_choices.length === 0}>
          <p class="frames__empty">
            <a href="/analyses/new">{t.newAnalysis}</a>
          </p>
        </Show>
        <Show when={props.p.key_frame_choices.length > 0}>
          <ul class="frames__grid">
            <For each={props.p.key_frame_choices}>
              {(k) => {
                const on = () => chosen().includes(k.id);
                return (
                  <li class={{ frame: true, "frame--on": on() }}>
                    <label class="frame__label">
                      <Picture src={k.url} alt={t.frameAlt(whenOf(k.analysis_created_at))} width="320" height="180" lazy />
                      <span class="frame__tick">
                        <input
                          type="checkbox"
                          name="key_frame"
                          value={k.id}
                          checked={on()}
                          disabled={!on() && chosen().length >= MAX_KEY_FRAMES}
                          onChange={(e) => toggle(k.id, e.currentTarget.checked)}
                        />
                        {whenOf(k.analysis_created_at)}
                      </span>
                    </label>
                    <a class="frame__open" href={`/analyses/${k.analysis_id}`}>
                      {t.frameOpen}
                    </a>
                  </li>
                );
              }}
            </For>
          </ul>
          <Show when={chosen().length >= MAX_KEY_FRAMES}>
            <span class="entry__hint">{t.frameFull(MAX_KEY_FRAMES)}</span>
          </Show>
        </Show>
      </fieldset>

      <h2 class="sheet__title sheet__title--next">{t.contactHeading}</h2>
      <p class="note profile-form__intro">{t.contactIntro}</p>

      <label class="entry__field">
        <span class="entry__label">{t.email}</span>
        <input name="email" type="email" maxlength={254} autocomplete="email" value={props.p.contact.email} />
      </label>
      <label class="entry__field">
        <span class="entry__label">{t.phone}</span>
        <input name="phone" type="tel" maxlength={24} autocomplete="tel" inputmode="tel" value={props.p.contact.phone} />
        <span class="entry__hint">{t.phoneHint}</span>
      </label>
      <label class="entry__field">
        <span class="entry__label">{t.note}</span>
        <input name="note" type="text" maxlength={200} autocomplete="off" value={props.p.contact.note} />
        <span class="entry__hint">{t.noteHint}</span>
      </label>

      <div class="profile-form__save">
        <button type="submit" class="action action--primary" disabled={step().kind === "busy"} aria-busy={step().kind === "busy" ? "true" : "false"}>
          {step().kind === "busy" ? t.saving : t.save}
        </button>
        <p id="profile-save-status" class={{ summary: true, "summary--fault": step().kind === "failed" }} role="status">
          {(() => {
            const s = step();
            return s.kind === "done" ? t.saved : s.kind === "failed" ? s.message : "";
          })()}
        </p>
      </div>
    </form>
  );
}

/** The discoverable switch and, under 18, guardian consent. Each acts at once. */
function Discoverable(props: { p: OwnProfile; me: Me; onChange: (p: OwnProfile) => void }) {
  const [step, setStep] = createSignal<Step>({ kind: "idle" });
  const busy = () => step().kind === "busy";

  async function run(action: () => Promise<OwnProfile>, fallback: string) {
    setStep({ kind: "busy" });
    try {
      props.onChange(await action());
      setStep({ kind: "idle" });
    } catch (err) {
      setStep({ kind: "failed", message: reasonOf(err, fallback) });
    }
  }

  function consent(e: SubmitEvent & { currentTarget: HTMLFormElement }) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    void run(() => giveConsent(String(f.get("guardian_email") ?? ""), f.get("agreed") === "on", props.me.csrf_token), t.failedSave);
  }

  return (
    <section class="discover" aria-labelledby="discover-heading">
      <h2 id="discover-heading" class="sheet__title">
        {t.discoverHeading}
      </h2>
      <p class="note">{t.discoverIntro}</p>

      <Show when={props.p.consent_needed}>
        <div class="consent">
          <h3 class="consent__title">{t.consentHeading}</h3>
          <Show
            when={props.p.guardian_consent}
            fallback={
              <form class="consent__form" onSubmit={consent}>
                <p class="note">{t.consentIntro}</p>
                <label class="entry__choice consent__tick">
                  <input type="checkbox" name="agreed" required />
                  {t.consentTick}
                </label>
                <label class="entry__field">
                  <span class="entry__label">{t.guardianEmail}</span>
                  <input name="guardian_email" type="email" required maxlength={254} autocomplete="off" />
                  <span class="entry__hint">{t.guardianEmailHint}</span>
                </label>
                <p class="entry__hint">{t.consentLimit}</p>
                <button type="submit" class="action action--primary" disabled={busy()}>
                  {t.consentRecord}
                </button>
              </form>
            }
          >
            {(c) => (
              <>
                <p>
                  <span class="mark mark--ok" aria-hidden="true">
                    ·
                  </span>
                  {t.consentRecorded(c().guardian_email, dateOf(c().consented_at))}
                </p>
                <button type="button" class="action" disabled={busy()} onClick={() => void run(() => withdrawConsent(props.me.csrf_token), t.failedSave)}>
                  {t.consentWithdraw}
                </button>
                <p class="entry__hint">{t.consentWithdrawHint}</p>
              </>
            )}
          </Show>
        </div>
      </Show>

      <div class="discover__switch">
        <button
          type="button"
          class="action"
          aria-pressed={props.p.discoverable ? "true" : "false"}
          disabled={busy() || (!props.p.saved && !props.p.discoverable)}
          aria-busy={busy() ? "true" : "false"}
          onClick={() => void run(() => setDiscoverable(!props.p.discoverable, props.me.csrf_token), t.failedSave)}
        >
          {busy() ? t.turning : props.p.discoverable ? t.turnOff : t.turnOn}
        </button>
        <Show when={!props.p.saved}>
          <span class="entry__hint">{t.saveFirst}</span>
        </Show>
      </div>
      <p class="summary summary--fault" role="alert">
        {(() => {
          const s = step();
          return s.kind === "failed" ? s.message : "";
        })()}
      </p>
    </section>
  );
}

/** Deleting the profile: a second, explicit click confirms it (no modal). */
function DeleteProfile(props: { p: OwnProfile; me: Me; onChange: (p: OwnProfile) => void }) {
  const [step, setStep] = createSignal<Step | { kind: "confirm" }>({ kind: "idle" });

  async function remove() {
    setStep({ kind: "busy" });
    try {
      props.onChange(await deleteProfile(props.me.csrf_token));
      setStep({ kind: "done" });
    } catch (err) {
      setStep({ kind: "failed", message: reasonOf(err, t.failedDelete) });
    }
  }

  return (
    <Show when={props.p.saved || step().kind === "done"}>
      <section class="remove" aria-labelledby="delete-heading">
        <h2 id="delete-heading" class="sheet__title">
          {t.deleteHeading}
        </h2>
        <Show when={step().kind !== "done"} fallback={<p role="status">{t.deleted}</p>}>
          <p class="note">{t.deleteIntro}</p>
          <Show
            when={step().kind === "confirm" || step().kind === "busy"}
            fallback={
              <button type="button" class="action" onClick={() => setStep({ kind: "confirm" })}>
                {t.deleteStart}
              </button>
            }
          >
            <p class="remove__sure">{t.deleteSure}</p>
            <div class="remove__actions">
              <button
                type="button"
                class="action action--fault"
                disabled={step().kind === "busy"}
                aria-busy={step().kind === "busy" ? "true" : "false"}
                onClick={() => void remove()}
              >
                {step().kind === "busy" ? t.deleting : t.deleteConfirm}
              </button>
              <button type="button" class="action" disabled={step().kind === "busy"} onClick={() => setStep({ kind: "idle" })}>
                {t.deleteCancel}
              </button>
            </div>
          </Show>
          <p class="summary summary--fault" role="alert">
            {(() => {
              const s = step();
              return s.kind === "failed" ? s.message : "";
            })()}
          </p>
        </Show>
      </section>
    </Show>
  );
}

/** The card exactly as the server builds it for a coach. */
function Preview(props: { discoverable: boolean }) {
  const card = createMemo(() => getPreview());
  return (
    <section aria-labelledby="preview-heading" class="preview">
      <h2 id="preview-heading" class="sheet__title">
        {t.previewHeading}
      </h2>
      <p class="note">{t.previewIntro}</p>
      <Errored
        fallback={(err) => (
          <p class={{ summary: true, "summary--fault": !(err instanceof ProfileError && err.code === "save_first") }} role="alert">
            {err instanceof ProfileError && err.code === "save_first" ? t.saveFirst : t.failed}
          </p>
        )}
      >
        <Loading fallback={<p class="summary" role="status">{t.previewLoading}</p>}>
          <Card v={card()} />
        </Loading>
      </Errored>
      <Show when={!props.discoverable}>
        <p class="note">{t.previewOff}</p>
      </Show>
      <p class="note preview__hidden">{t.previewHidden}</p>
    </section>
  );
}

function Card(props: { v: CoachView }) {
  return (
    <article class="card" aria-label={props.v.display_name}>
      <p class="card__name">{props.v.display_name}</p>
      <table class="ruled card__facts">
        <tbody>
          <tr>
            <th scope="row">{t.ageBand}</th>
            <td>{props.v.age_band?.name ?? t.unknown}</td>
          </tr>
          <tr>
            <th scope="row">{t.region}</th>
            <td>{props.v.region?.name ?? t.unknown}</td>
          </tr>
          <tr>
            <th scope="row">{t.handedness}</th>
            <td>{props.v.handedness ? t.hands[props.v.handedness] : t.unknown}</td>
          </tr>
        </tbody>
      </table>
      <p class="card__bio">{props.v.bio || t.previewNoBio}</p>
      <Show when={props.v.key_frames.length > 0} fallback={<p class="note">{t.previewNone}</p>}>
        <ul class="stills">
          <For each={props.v.key_frames}>
            {(k, i) => (
              <li class="still">
                <Picture src={k.url} alt={t.previewFrame(i() + 1)} width="320" height="180" />
              </li>
            )}
          </For>
        </ul>
      </Show>
    </article>
  );
}
