import { expect, test, type Page } from "@playwright/test";
import { unexpected } from "./console";

// The athlete's profile (slice 9, ADR 0005) on the real server: save the
// card and the private contact details, try discoverable under 18 without
// guardian consent (refused), record consent, turn it on, check what a
// coach would see, then withdraw consent (discoverable turns off).

const errors = new WeakMap<object, string[]>();

test.beforeEach(async ({ page }) => {
  const list: string[] = [];
  errors.set(page, list);
  page.on("console", (msg) => msg.type() === "error" && list.push(msg.text()));
  page.on("pageerror", (err) => list.push(err.message));
});

test.afterEach(async ({ page }) => {
  // The refused "turn on" answers 422 on purpose; the browser logs that as a failed request.
  const expected = (e: string) => /status of 422/.test(e);
  expect(unexpected(errors.get(page) ?? []).filter((e) => !expected(e))).toEqual([]);
});

async function signInAsAthlete(page: Page): Promise<string> {
  const sub = `e2e-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  const email = `${sub}@example.com`;
  await page.goto("/signin");
  await page.getByRole("link", { name: "Sign in with Google" }).click();
  await page.getByLabel("Subject (Google user id)").fill(sub);
  await page.getByLabel("Email", { exact: true }).fill(email);
  await page.getByLabel("Name", { exact: true }).fill("Meera Iyer");
  await page.getByRole("button", { name: "Continue" }).click();
  await page.getByRole("radio", { name: /Athlete/ }).check();
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("navigation", { name: "Main" })).toContainText("Athlete");
  return email;
}

test("an athlete under 18 needs guardian consent before coaches can find them", async ({ page }) => {
  const googleEmail = await signInAsAthlete(page);
  await page.getByRole("link", { name: "Profile" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Your profile" })).toBeVisible();
  await expect(page.getByText("Not discoverable: coaches cannot find your profile.")).toBeVisible();
  await expect(page.getByLabel(/Display name/)).toHaveValue("Meera Iyer"); // from Google, a suggestion
  await expect(page.getByLabel(/^Email/)).toHaveValue(""); // the Google email is never filled in

  await page.getByLabel(/Display name/).fill("Meera I.");
  await page.getByRole("combobox", { name: /Age band/ }).selectOption("16_17");
  await page.getByRole("combobox", { name: /Region/ }).selectOption({ label: "Kerala" });
  await page.getByRole("radio", { name: "Left" }).check();
  await page.getByLabel(/About you/).fill("Left-arm seam. Club cricket in Kochi.");
  await page.getByLabel(/^Email/).fill("meera.contact@example.com");
  await page.getByLabel(/^Phone/).fill("+91 98765 43210");
  await page.getByLabel(/^Note/).fill("Kochi Cricket Club");
  await page.getByRole("button", { name: "Save profile" }).click();
  await expect(page.getByText("Saved.")).toBeVisible();
  await expect(page.getByLabel(/^Phone/)).toHaveValue("+919876543210");

  // Under 18 with no consent: the server refuses.
  await page.getByRole("button", { name: "Turn discoverable on" }).click();
  await expect(page.getByRole("region", { name: "Discoverable" }).getByRole("alert")).toContainText("You are under 18");
  await expect(page.getByText("Not discoverable: coaches cannot find your profile.")).toBeVisible();

  // Consent: the tick and the guardian's email.
  await page.getByRole("checkbox", { name: /My parent or guardian agrees/ }).check();
  await page.getByLabel(/Parent's or guardian's email/).fill("parent@example.com");
  await page.getByRole("button", { name: "Record consent" }).click();
  await expect(page.getByText(/Consent recorded on .* for parent@example.com\./)).toBeVisible();

  await page.getByRole("button", { name: "Turn discoverable on" }).click();
  await expect(page.getByText("Discoverable: coaches can find your profile.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Turn discoverable off" })).toBeVisible();

  // The preview is the coach-facing response: no contact detail, no email.
  const preview = page.waitForResponse("**/api/profile/preview");
  await page.getByRole("tab", { name: "Preview" }).click();
  const body = await (await preview).text();
  for (const secret of ["meera.contact@example.com", "919876543210", "Kochi Cricket Club", "parent@example.com", googleEmail]) {
    expect(body, `preview contains ${secret}`).not.toContain(secret);
  }
  const card = page.getByRole("article", { name: "Meera I." });
  await expect(card).toContainText("16-17");
  await expect(card).toContainText("Kerala");
  await expect(card).toContainText("Left");
  await expect(card).toContainText("Left-arm seam.");
  await expect(card).not.toContainText("meera.contact@example.com");

  // Keyboard: the tabs follow the arrow keys.
  await page.getByRole("tab", { name: "Preview" }).press("ArrowLeft");
  await expect(page.getByRole("tab", { name: "Edit" })).toBeFocused();
  await expect(page.getByRole("tab", { name: "Edit" })).toHaveAttribute("aria-selected", "true");

  // Withdrawing consent turns discoverable off at once.
  await page.getByRole("button", { name: "Withdraw consent" }).click();
  await expect(page.getByText("Not discoverable: coaches cannot find your profile.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Record consent" })).toBeVisible();

  // Deleting the profile needs a second, explicit click, and then nothing is saved.
  await page.getByRole("button", { name: "Delete my profile" }).click();
  await expect(page.getByText("This cannot be undone.")).toBeVisible();
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByRole("button", { name: "Delete my profile" })).toBeVisible();
  await page.getByRole("button", { name: "Delete my profile" }).click();
  await page.getByRole("button", { name: "Yes, delete my profile" }).click();
  await expect(page.getByText("Your profile is deleted.")).toBeVisible();
  await expect(page.getByText(/Not saved yet/)).toBeVisible();
  await expect(page.getByLabel(/^Phone/)).toHaveValue("");
  await expect(page.getByRole("combobox", { name: /Age band/ })).toHaveValue("");
});
