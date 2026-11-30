import { expect, test, type Page } from "@playwright/test";
import { unexpected } from "./console";

// Deleting an analysis: the athlete opens it from the profile's key frame
// picker, deletes it with a second click, and its pictures and rows are
// gone. The analysis is made through the API (synthetic pose, synthetic
// JPEGs), so the test needs no pose model.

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

/** Saves a synthetic analysis with 2 uploaded key frames; returns its id and picture URLs. */
async function syntheticAnalysis(page: Page): Promise<{ id: string; pictures: string[] }> {
  return page.evaluate(async () => {
    const me = await (await fetch("/api/me")).json();
    const frames = Array.from({ length: 60 }, (_, f) =>
      Array.from({ length: 33 }, (_, l) => [0.4 + 0.004 * f, 0.1 + 0.02 * l, 0.95, 0.01 * (l % 7), -0.6 + 0.04 * l, 0.02]),
    );
    const res = await fetch("/api/analyses", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": me.csrf_token },
      body: JSON.stringify({
        shot: "pull",
        handedness: "right",
        pose_sequence: { fps: 30, width: 1280, height: 720, frames },
        key_frames: [{ frame_index: 10 }, { frame_index: 30 }],
      }),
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
  });
}

test("an athlete deletes an analysis, and its key frame pictures go with it", async ({ page }) => {
  await signInAsAthlete(page);
  const { id, pictures } = await syntheticAnalysis(page);
  expect(pictures.filter(Boolean)).toHaveLength(2);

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
