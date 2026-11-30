import { expect, test, type Page } from "@playwright/test";
import { unexpected } from "./console";
import { friendClip, openLegSpinGate } from "./gates";

// Deleting an analysis: the athlete opens it from the profile's key frame
// picker, deletes it with a second click, and its pictures and rows are
// gone. The analysis is made through the API (a stored pose sequence of
// the friend's clip, scored as leg spin, and synthetic JPEGs), so the test
// needs no pose model.

const errors = new WeakMap<object, string[]>();

test.beforeEach(async ({ page }) => {
  const list: string[] = [];
  errors.set(page, list);
  page.on("console", (msg) => msg.type() === "error" && list.push(msg.text()));
  page.on("pageerror", (err) => list.push(err.message));
});

test.afterEach(async ({ page }) => {
  expect(unexpected(errors.get(page) ?? [])).toEqual([]);
});

async function signInAsAthlete(page: Page) {
  const sub = `e2e-del-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  await page.goto("/signin");
  await page.getByRole("link", { name: "Sign in with Google" }).click();
  await page.getByLabel("Subject (Google user id)").fill(sub);
  await page.getByLabel("Email", { exact: true }).fill(`${sub}@example.com`);
  await page.getByLabel("Name", { exact: true }).fill("Delete Tester");
  await page.getByRole("button", { name: "Continue" }).click();
  await page.getByRole("radio", { name: /Athlete/ }).check();
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("navigation", { name: "Main" })).toContainText("Athlete");
}

/** Saves an analysis with its 3 key frames uploaded (one per phase); returns its id and picture URLs. */
async function syntheticAnalysis(page: Page): Promise<{ id: string; pictures: string[] }> {
  return page.evaluate(async (pose_sequence) => {
    const me = await (await fetch("/api/me")).json();
    const res = await fetch("/api/analyses", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": me.csrf_token },
      body: JSON.stringify({ shot: "leg_spin", handedness: "right", pose_sequence }),
    });
    const body = await res.json();
    const pictures: string[] = [];
    for (const k of body.key_frames) {
      const c = document.createElement("canvas");
      c.width = 320;
      c.height = 180;
      const x = c.getContext("2d")!;
      x.fillStyle = "#c8d4dd";
      x.fillRect(0, 0, 320, 180);
      x.fillStyle = "#1c2430";
      x.fillText("synthetic still", 20, 160);
      const jpeg = await new Promise<Blob>((r) => c.toBlob((b) => r(b!), "image/jpeg", 0.8));
      await fetch(k.upload_url, { method: "PUT", headers: { "x-ms-blob-type": "BlockBlob", "Content-Type": "image/jpeg" }, body: jpeg });
    }
    const checked = await (
      await fetch(`/api/analyses/${body.id}/key-frames/check`, { method: "POST", headers: { "X-CSRF-Token": me.csrf_token } })
    ).json();
    for (const k of checked.key_frames) pictures.push(k.url);
    return { id: body.id as string, pictures };
  }, friendClip("friend-b"));
}

test("an athlete deletes an analysis, and its key frame pictures go with it", async ({ page, browser }) => {
  await signInAsAthlete(page);
  await openLegSpinGate(browser, page);
  const { id, pictures } = await syntheticAnalysis(page);
  expect(pictures.filter(Boolean)).toHaveLength(3);

  // The profile's key frame picker links each still to its analysis.
  await page.goto("/profile");
  await page.getByRole("link", { name: "Open analysis" }).first().click();
  await expect(page).toHaveURL(new RegExp(`/analyses/${id}$`));

  await page.getByRole("button", { name: "Delete this analysis" }).click();
  await expect(page.getByText("This cannot be undone.")).toBeVisible();
  await page.getByRole("button", { name: "Cancel" }).click();
  await page.getByRole("button", { name: "Delete this analysis" }).click();
  await page.getByRole("button", { name: "Yes, delete it" }).click();
  await expect(page.getByText("The analysis is deleted.")).toBeVisible();

  // Checked from the test runner: a browser cannot read a cross-origin 404 from Blob Storage.
  expect((await page.request.get(`/api/analyses/${id}`)).status()).toBe(404);
  for (const u of pictures) expect((await page.request.get(u)).status()).toBe(404);

  await page.goto("/profile");
  await expect(page.getByRole("link", { name: "Open analysis" })).toHaveCount(0);
});
