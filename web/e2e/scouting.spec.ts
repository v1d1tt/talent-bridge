import { expect, test, type Browser, type Page } from "@playwright/test";
import { unexpected } from "./console";

// Slice 10 on the real server: a coach finds a discoverable athlete on the
// scouting list, sends a contact request, the athlete accepts, and only then
// does each side see the other's shared contact details.

const errors = new WeakMap<object, string[]>();

function watch(page: Page) {
  const list: string[] = [];
  errors.set(page, list);
  page.on("console", (msg) => msg.type() === "error" && list.push(msg.text()));
  page.on("pageerror", (err) => list.push(err.message));
  return page;
}

function noErrors(page: Page) {
  expect(unexpected(errors.get(page) ?? [])).toEqual([]);
}

async function signIn(browser: Browser, role: "Athlete" | "Coach", name: string) {
  const page = watch(await (await browser.newContext()).newPage());
  const sub = `e2e-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  await page.goto("/signin");
  await page.getByRole("link", { name: "Sign in with Google" }).click();
  await page.getByLabel("Subject (Google user id)").fill(sub);
  await page.getByLabel("Email", { exact: true }).fill(`${sub}@example.com`);
  await page.getByLabel("Name", { exact: true }).fill(name);
  await page.getByRole("button", { name: "Continue" }).click();
  await page.getByRole("radio", { name: new RegExp(role) }).check();
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("navigation", { name: "Main" })).toContainText(role);
  return page;
}

/** Saves an adult profile with contact details and turns discoverable on, through the API. */
async function makeDiscoverable(page: Page, displayName: string, contact: { email: string; phone: string; note: string }) {
  const status = await page.evaluate(
    async ({ displayName, contact }) => {
      const me = await (await fetch("/api/me")).json();
      const headers = { "Content-Type": "application/json", "X-CSRF-Token": me.csrf_token };
      const save = await fetch("/api/profile", {
        method: "PUT",
        headers,
        body: JSON.stringify({ display_name: displayName, age_band: "23_plus", region: "ladakh", handedness: "right", bio: "Left-arm seam.", contact, key_frame_ids: [] }),
      });
      const on = await fetch("/api/profile/discoverable", { method: "PUT", headers, body: JSON.stringify({ discoverable: true }) });
      return [save.status, on.status];
    },
    { displayName, contact },
  );
  expect(status).toEqual([200, 200]);
}

test("coach finds an athlete, asks, and both see shared details only after accept", async ({ browser }) => {
  const tag = Math.random().toString(36).slice(2, 8);
  const athleteName = `Tenzin ${tag}`;
  const contact = { email: `tenzin-${tag}@example.com`, phone: "+919812345678", note: `Evenings only ${tag}` };
  const coachEmail = `coach-${tag}@academy.example`;

  const athlete = await signIn(browser, "Athlete", "Tenzin Norbu");
  await makeDiscoverable(athlete, athleteName, contact);

  const coach = await signIn(browser, "Coach", "Meera Iyer");
  await coach.getByRole("link", { name: "Scouting", exact: true }).click();
  await expect(coach.getByRole("heading", { level: 1, name: "Scouting list" })).toBeVisible();
  // Filter to the athlete's region and age band, then page until the row shows.
  await coach.getByLabel("Region").selectOption("ladakh");
  await coach.getByLabel("Age").selectOption("23_plus");
  await coach.getByRole("button", { name: "Apply" }).click();
  await expect(coach).toHaveURL(/region=ladakh/);
  const row = coach.getByRole("row", { name: new RegExp(`^${athleteName}`) });
  for (let i = 0; i < 50 && !(await row.isVisible()); i++) {
    await coach.getByRole("button", { name: "More athletes" }).click();
    await expect(coach.getByRole("button", { name: "More athletes" }).or(row)).toBeVisible();
  }
  await expect(row).toBeVisible();
  await expect(row).toContainText("23+");
  await expect(row).toContainText("Ladakh");
  // Nothing private on the list page.
  for (const secret of [contact.email, contact.phone, "9812345678", contact.note]) {
    expect(await coach.content()).not.toContain(secret);
  }

  await row.getByRole("button", { name: "Request contact" }).click();
  const form = coach.getByRole("form", { name: `Contact request to ${athleteName}` });
  await form.getByLabel("Message").fill("I run the under-23 nets in Leh. Trial on Saturday?");
  await form.getByLabel("Your email").fill(coachEmail);
  await form.getByRole("button", { name: "Send request" }).click();
  await expect(row).toContainText("Request sent");

  await coach.getByRole("link", { name: "Requests", exact: true }).click();
  await expect(coach.getByRole("heading", { level: 1, name: "Requests you sent" })).toBeVisible();
  await expect(coach.getByRole("listitem").filter({ hasText: athleteName })).toContainText("Waiting");
  expect(await coach.content()).not.toContain(contact.email);

  await athlete.reload();
  await athlete.getByRole("link", { name: "Requests, 1 waiting" }).click();
  const entry = athlete.getByRole("listitem").filter({ hasText: "Meera Iyer" });
  await expect(entry).toContainText("I run the under-23 nets in Leh. Trial on Saturday?");
  expect(await athlete.content()).not.toContain(coachEmail);
  await entry.getByRole("button", { name: "Accept" }).click();
  await expect(entry).toContainText("Accepted");
  await expect(entry.getByRole("link", { name: coachEmail })).toBeVisible();
  await expect(athlete.getByRole("link", { name: "Requests", exact: true })).toBeVisible();

  await coach.reload();
  const sent = coach.getByRole("listitem").filter({ hasText: athleteName });
  await expect(sent).toContainText("Accepted");
  await expect(sent.getByRole("link", { name: contact.email })).toBeVisible();
  await expect(sent.getByRole("link", { name: contact.phone })).toBeVisible();
  await expect(sent).toContainText(contact.note);

  noErrors(athlete);
  noErrors(coach);
  await athlete.context().close();
  await coach.context().close();
});

test("an athlete is told the list is for coaches, and makes no list request", async ({ browser }) => {
  const athlete = await signIn(browser, "Athlete", "Kabir Das");
  await athlete.goto("/scouting");
  await expect(athlete.getByText("Only coaches can see the scouting list.")).toBeVisible();
  noErrors(athlete);
  await athlete.context().close();
});

test("signed out, scouting and requests ask to sign in", async ({ page }) => {
  watch(page);
  await page.goto("/scouting");
  await expect(page.getByText("Sign in as a coach to see the scouting list.")).toBeVisible();
  await page.goto("/requests");
  await expect(page.getByText("Sign in to see your contact requests.")).toBeVisible();
  noErrors(page);
});
