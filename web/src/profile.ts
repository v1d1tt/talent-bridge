// The browser side of the athlete's own profile (slice 9, ADR 0005): read
// and save the details, turn discoverable on or off, record or withdraw
// guardian consent, and read the card as a coach sees it.
import { RequestError } from "./me";

const CSRF_HEADER = "X-CSRF-Token";

export type Handedness = "right" | "left";
export type AgeBand = { code: string; name: string; under_18: boolean };
export type Region = { code: string; name: string; kind: "state" | "union_territory" | "outside_india" };

export type Contact = { email: string; phone: string; note: string };

/** The athlete's own view: the public card and the private part. */
export type OwnProfile = {
  saved: boolean;
  display_name: string;
  age_band: string | null;
  region: string | null;
  handedness: Handedness | null;
  bio: string;
  discoverable: boolean;
  /** The admin hid the profile from the scouting list (slice 11). */
  hidden: boolean;
  contact: Contact;
  key_frame_ids: string[];
  guardian_consent: { guardian_email: string; consented_at: string } | null;
  /** The saved age band is under 18. */
  consent_needed: boolean;
  key_frames_on: boolean;
  key_frame_choices: { id: string; analysis_id: string; analysis_created_at: string; url: string }[];
  options: { age_bands: AgeBand[]; regions: Region[] };
};

/** The card as a coach sees it. It has no contact details by design. */
export type CoachView = {
  athlete_id: string;
  display_name: string;
  age_band: { code: string; name: string } | null;
  region: { code: string; name: string } | null;
  handedness: Handedness | null;
  bio: string;
  key_frames: { url: string }[];
};

export type ProfileDetails = {
  display_name: string;
  age_band: string;
  region: string;
  handedness: string;
  bio: string;
  contact: Contact;
  key_frame_ids: string[];
};

/** A refused request; `message` is the server's plain-English reason, when it gave one. */
export class ProfileError extends RequestError {
  constructor(
    status: number,
    code: string,
    readonly reason?: string,
  ) {
    super(status, code);
    this.name = "ProfileError";
  }
}

async function send<T>(method: string, path: string, csrf?: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (csrf) headers[CSRF_HEADER] = csrf;
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const res = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
  const parsed: unknown = await res.json().catch(() => null);
  if (!res.ok) {
    const b = (typeof parsed === "object" && parsed) || {};
    throw new ProfileError(res.status, "error" in b ? String(b.error) : "unknown", "message" in b ? String(b.message) : undefined);
  }
  return parsed as T;
}

export const getProfile = () => send<OwnProfile>("GET", "/api/profile");
export const saveProfile = (d: ProfileDetails, csrf: string) => send<OwnProfile>("PUT", "/api/profile", csrf, d);
export const setDiscoverable = (on: boolean, csrf: string) =>
  send<OwnProfile>("PUT", "/api/profile/discoverable", csrf, { discoverable: on });
export const giveConsent = (guardianEmail: string, agreed: boolean, csrf: string) =>
  send<OwnProfile>("POST", "/api/profile/guardian-consent", csrf, { agreed, guardian_email: guardianEmail });
export const withdrawConsent = (csrf: string) => send<OwnProfile>("DELETE", "/api/profile/guardian-consent", csrf);
export const getPreview = () => send<CoachView>("GET", "/api/profile/preview");
export const deleteProfile = (csrf: string) => send<OwnProfile>("DELETE", "/api/profile", csrf);
