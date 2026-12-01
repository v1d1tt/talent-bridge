import { expect, test, type Browser, type Locator, type Page } from "@playwright/test";
import { unexpected } from "./console";

// Slice 11 on the real server: a coach reports an athlete from the scouting
// list, the admin hides the profile and it leaves the list at once; an
// athlete reports a coach from a contact request, the admin bans the coach,
// who is signed out at once and refused at sign-in until the unban.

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

type Who = { sub: string; email: string; name: string };

function person(name: string): Who {
  const sub = `e2e-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  return { sub, email: `${sub}@example.com`, name };
}

/** Goes through the fake Google sign-in as who. */
async function googleSignIn(page: Page, who: Who) {
  await page.goto("/signin");
  await page.getByRole("link", { name: "Sign in with Google" }).click();
  await page.getByLabel("Subject (Google user id)").fill(who.sub);
  await page.getByLabel("Email", { exact: true }).fill(who.email);
  await page.getByLabel("Name", { exact: true }).fill(who.name);
  await page.getByRole("button", { name: "Continue" }).click();
}

async function signIn(browser: Browser, role: "Athlete" | "Coach" | "Admin", who: Who) {
  const page = watch(await (await browser.newContext()).newPage());
  await googleSignIn(page, who);
  if (role !== "Admin") {
    await page.getByRole("radio", { name: new RegExp(role) }).check();
    await page.getByRole("button", { name: "Continue" }).click();
  }
  await expect(page.getByRole("navigation", { name: "Main" })).toContainText(role);
  return page;
}

/** An adult profile in Ladakh, discoverable, through the API. */
async function makeDiscoverable(page: Page, displayName: string) {
  const status = await page.evaluate(async (displayName) => {
    const me = await (await fetch("/api/me")).json();
    const headers = { "Content-Type": "application/json", "X-CSRF-Token": me.csrf_token };
    const save = await fetch("/api/profile", {
      method: "PUT",
      headers,
      body: JSON.stringify({
        display_name: displayName, age_band: "23_plus", region: "ladakh", handedness: "right", bio: "Seam.",
        contact: { email: "", phone: "+919812345678", note: "" }, key_frame_ids: [],
      }),
    });
    const on = await fetch("/api/profile/discoverable", { method: "PUT", headers, body: JSON.stringify({ discoverable: true }) });
    return [save.status, on.status];
  }, displayName);
  expect(status).toEqual([200, 200]);
}

/** The athlete's row on the coach's list (Ladakh, 23+), paging until it shows; null when it is not there. */
async function findRow(coach: Page, athleteName: string): Promise<Locator | null> {
  await coach.goto("/scouting?region=ladakh&age_band=23_plus");
  await expect(coach.getByRole("heading", { level: 1, name: "Scouting list" })).toBeVisible();
  const row = coach.getByRole("row", { name: new RegExp(`^${athleteName}`) });
  const more = coach.getByRole("button", { name: "More athletes" });
  await expect(coach.getByRole("table").or(coach.getByText(/No athlete/))).toBeVisible();
  for (let i = 0; i < 100; i++) {
    if (await row.isVisible()) return row;
    if (!(await more.isVisible())) return null;
    // Wait until the next page is in. While it loads, the button is renamed
    // ("Loading…") and busy, so a wait on "More athletes" alone ends too
    // early or finds no button. Done = more rows, or no button busy and no
    // "More athletes" (after the last page). Not "more or the row": this
    // helper also proves a hidden athlete is absent, and then no row shows.
    const rows = await coach.getByRole("row").count();
    const busy = coach.locator('button[aria-busy="true"]');
    await more.click();
    await expect
      .poll(async () => (await coach.getByRole("row").count()) > rows || ((await busy.count()) === 0 && !(await more.isVisible())))
      .toBe(true);
    await expect(busy).toHaveCount(0);
  }
  return null;
}

/** The report's row in the admin's queue, paging until it shows. */
async function queueRow(admin: Page, subjectName: string): Promise<Locator> {
  await admin.goto("/admin/reports");
  await expect(admin.getByRole("heading", { level: 1, name: "Reports" })).toBeVisible();
  const row = admin.getByRole("row").filter({ hasText: subjectName });
  const more = admin.getByRole("button", { name: "Show more reports" });
  await expect(admin.getByText(/open\.$/)).toBeVisible();
  for (let i = 0; i < 100 && !(await row.first().isVisible()); i++) {
    await more.click();
    await expect(more.or(row.first())).toBeVisible();
  }
  await expect(row.first()).toBeVisible();
  return row.first();
}

test("coach reports an athlete; the admin hides the profile and it leaves the list at once", async ({ browser }) => {
  const tag = Math.random().toString(36).slice(2, 8);
  const athleteName = `Dorje ${tag}`;
  const athlete = await signIn(browser, "Athlete", person("Dorje Wangchuk"));
  await makeDiscoverable(athlete, athleteName);
  const coach = await signIn(browser, "Coach", person(`Scout ${tag}`));

  const row = await findRow(coach, athleteName);
  expect(row).not.toBeNull();
  await row!.getByRole("button", { name: "Report" }).click();
  const form = coach.getByRole("form", { name: `Report ${athleteName}'s profile` });
  await form.getByLabel("Reason").selectOption("impersonation");
  await form.getByLabel(/More details/).fill(`<b>Not</b> the real ${tag}`);
  await form.getByRole("button", { name: "Send report" }).click();
  await expect(row!).toContainText("Reported. The admin will review it.");

  const admin = await signIn(browser, "Admin", { sub: `e2e-admin-${tag}`, email: "admin@example.com", name: "Owner" });
  await expect(admin.getByRole("link", { name: /^Reports, \d+ open$/ })).toBeVisible();
  const report = await queueRow(admin, athleteName);
  await expect(report).toContainText("Pretends to be someone else");
  // The reporter's words stay text.
  await expect(report).toContainText(`<b>Not</b> the real ${tag}`);
  await report.getByRole("button", { name: "Hide profile" }).click();
  await expect(admin.getByRole("row").filter({ hasText: athleteName }).getByRole("button", { name: "Unhide" })).toBeVisible();
  await expect(admin.getByRole("table").last()).toContainText("Hid the profile");

  expect(await findRow(coach, athleteName)).toBeNull();
  await athlete.goto("/profile");
  await expect(athlete.getByText("An admin hid your profile from the scouting list.", { exact: false })).toBeVisible();
  // The status line says hidden too, never "Discoverable: coaches can find your profile."
  await expect(athlete.getByText("Hidden: coaches cannot find your profile.")).toBeVisible();
  await expect(athlete.getByText("Discoverable: coaches can find your profile.")).toHaveCount(0);

  await admin.getByRole("row").filter({ hasText: athleteName }).getByRole("button", { name: "Unhide" }).click();
  await expect(admin.getByRole("table").last()).toContainText("Unhid the profile");
  expect(await findRow(coach, athleteName)).not.toBeNull();

  for (const p of [athlete, coach, admin]) {
    noErrors(p);
    await p.context().close();
  }
});

test("athlete reports a coach; the admin bans the coach, who is signed out and refused until the unban", async ({ browser }) => {
  const tag = Math.random().toString(36).slice(2, 8);
  const athleteName = `Pema ${tag}`;
  const coachWho = person(`Coach ${tag}`);
  const athlete = await signIn(browser, "Athlete", person("Pema Lhamo"));
  await makeDiscoverable(athlete, athleteName);
  const coach = await signIn(browser, "Coach", coachWho);

  const row = await findRow(coach, athleteName);
  expect(row).not.toBeNull();
  await row!.getByRole("button", { name: "Request contact" }).click();
  const req = coach.getByRole("form", { name: `Contact request to ${athleteName}` });
  await req.getByLabel("Message").fill("Send me your number now.");
  await req.getByRole("button", { name: "Send request" }).click();
  await expect(row!).toContainText("Request sent");

  await athlete.goto("/requests");
  const entry = athlete.getByRole("listitem").filter({ hasText: coachWho.name });
  await entry.getByRole("button", { name: "Report" }).click();
  const form = athlete.getByRole("form", { name: `Report the request from ${coachWho.name}` });
  await form.getByLabel("The coach").check();
  await form.getByLabel("Reason").selectOption("harassment");
  await form.getByRole("button", { name: "Send report" }).click();
  await expect(entry).toContainText("Reported. The admin will review it.");

  const admin = await signIn(browser, "Admin", { sub: `e2e-admin-${tag}`, email: "admin@example.com", name: "Owner" });
  const report = await queueRow(admin, coachWho.name);
  await expect(report).toContainText("Send me your number now.");
  await report.getByRole("button", { name: "Ban user" }).click();
  await expect(report).toContainText(`Ban ${coachWho.name}?`);
  await report.getByRole("button", { name: "Yes, ban" }).click();
  const banned = admin.getByRole("row").filter({ hasText: coachWho.email });
  await expect(banned.getByRole("button", { name: "Unban" })).toBeVisible();

  // Signed out at once: the next page load finds no session.
  await coach.goto("/requests");
  await expect(coach.getByText("Sign in to see your contact requests.")).toBeVisible();
  // The pending request was withdrawn.
  await athlete.goto("/requests");
  await expect(athlete.getByRole("listitem").filter({ hasText: coachWho.name })).toContainText("Withdrawn");
  // Refused at sign-in.
  await googleSignIn(coach, coachWho);
  await expect(coach.getByText("This account cannot sign in. The admin blocked it.")).toBeVisible();

  await banned.getByRole("button", { name: "Unban" }).click();
  await expect(admin.getByRole("table").last()).toContainText("Unbanned");
  await googleSignIn(coach, coachWho);
  await expect(coach.getByRole("navigation", { name: "Main" })).toContainText("Coach");

  for (const p of [athlete, coach, admin]) {
    noErrors(p);
    await p.context().close();
  }
});

test("signed out and as a coach, the reports page refuses", async ({ browser, page }) => {
  watch(page);
  await page.goto("/admin/reports");
  await expect(page.getByText("Sign in as the admin to see reports.")).toBeVisible();
  const coach = await signIn(browser, "Coach", person("Ravi Shah"));
  await coach.goto("/admin/reports");
  await expect(coach.getByText("Only the admin can see reports.")).toBeVisible();
  noErrors(page);
  noErrors(coach);
  await coach.context().close();
});
