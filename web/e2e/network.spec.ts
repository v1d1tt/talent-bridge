import { fileURLToPath } from "node:url";
import { expect, test, type Page } from "@playwright/test";
import { openLegSpinGate } from "./gates";

// Bad network, on the real server (docs/testing/bad-network.md). The pass
// mark: a clear state, what the user typed or read is kept, they can try
// again, and nothing happens twice. Console errors are expected here (the
// requests are made to fail); an uncaught error in the page is not.

const clipPath = fileURLToPath(new URL("./fixtures/side-on.webm", import.meta.url));

const crashes = new WeakMap<object, string[]>();
test.beforeEach(({ page }) => {
  const list: string[] = [];
  crashes.set(page, list);
  page.on("pageerror", (err) => list.push(err.message));
});
test.afterEach(({ page }) => {
  expect(crashes.get(page) ?? []).toEqual([]);
});

/** Goes through the fake Google sign-in on a page that shows /signin. */
async function throughGoogle(page: Page, sub: string) {
  await page.getByRole("link", { name: "Sign in with Google" }).click();
  await page.getByLabel("Subject (Google user id)").fill(sub);
  await page.getByLabel("Email", { exact: true }).fill(`${sub}@example.com`);
  await page.getByLabel("Name", { exact: true }).fill("Network Tester");
  await page.getByRole("button", { name: "Continue" }).click();
}

async function signInAsAthlete(page: Page) {
  const sub = `e2e-net-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  await page.goto("/signin");
  await throughGoogle(page, sub);
  await page.getByRole("radio", { name: /Athlete/ }).check();
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("navigation", { name: "Main" })).toContainText("Athlete");
  return sub;
}

// Cases 1, 6, 7 and 8 on the one flow that costs the athlete the most to lose.
test("a lost reply and an ended sign-in during a save: nothing is read again, and one analysis is saved", async ({ page, context, browser }) => {
  test.setTimeout(180_000); // the pose model runs on the CPU in CI
  const sub = await signInAsAthlete(page);
  await openLegSpinGate(browser, page);
  await page.getByRole("link", { name: "New analysis", exact: true }).click();
  await page.getByRole("radio", { name: "Spin bowling" }).check();
  await page.getByLabel("Choose a clip").setInputFiles(clipPath);
  const confirm = page.getByRole("button", { name: "Confirm and score" });
  await expect(confirm).toBeVisible({ timeout: 150_000 });

  // 1. The server saves, and the reply never arrives (Wi-Fi to mobile data).
  let lose = true;
  await page.route("**/api/analyses", async (route) => {
    if (!lose) return route.fallback();
    lose = false;
    expect((await route.fetch()).status()).toBe(201);
    await route.abort("connectionfailed");
  });
  await confirm.click();
  const tryAgain = page.getByRole("button", { name: "Try again" });
  await expect(page.getByRole("alert")).toContainText("The server did not confirm the save.");
  await expect(tryAgain).toBeVisible();

  // 7. The sign-in ends while the page is open.
  await context.clearCookies();
  await tryAgain.click();
  await expect(page.getByText("You are signed out. Sign in again with the link at the top")).toBeVisible();
  const opened = page.waitForEvent("popup");
  await page.getByRole("link", { name: "Sign in again in a new tab" }).click();
  const other = await opened;
  await throughGoogle(other, sub);
  await expect(other.getByRole("navigation", { name: "Main" })).toContainText("Athlete");
  await other.close();

  // 6. The same save, a third time: the result opens, with its key frames.
  await tryAgain.click();
  await expect(page).toHaveURL(/\/analyses\/[0-9a-f-]{36}$/, { timeout: 60_000 });
  await expect(page.getByText("out of 100")).toBeVisible();
  const stills = page.getByRole("img", { name: /Still picture of frame/ });
  await expect(stills).toHaveCount(3);
  for (const img of await stills.all()) await expect(img).toHaveJSProperty("tagName", "IMG");
  const result = page.url();
  const history = await (await page.request.get("/api/history")).json();
  expect(history.shots.map((s: { sessions: number }) => s.sessions)).toEqual([1]);

  // 8. The pictures do not load: each keeps its place, with its description.
  await page.route("**/key-frames/**", (route) => (route.request().resourceType() === "image" ? route.abort() : route.fallback()));
  await page.goto(result);
  await expect(page.getByText("Picture did not load")).toHaveCount(3);
  await expect(page.getByRole("img", { name: /Still picture of frame/ })).toHaveCount(3);
});

// Case 2: every API answer takes 3 s, as on a weak 3G link.
test("on a slow link each page shows its shape at once and stays usable", async ({ page }) => {
  await signInAsAthlete(page);
  await page.route("**/api/**", async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 3_000));
    await route.fallback();
  });
  await page.goto("/");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible({ timeout: 2_000 });
  await expect(page.getByRole("link", { name: "Settings" })).toBeVisible({ timeout: 2_000 });
  await page.goto("/history");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible({ timeout: 2_000 });
  await expect(page.getByRole("link", { name: "Settings" })).toBeVisible({ timeout: 2_000 });
  await expect(page.getByRole("link", { name: "New analysis", exact: true })).toBeVisible({ timeout: 10_000 });
});

const PAGES = ["/history", "/profile", "/requests", "/analyses/00000000-0000-0000-0000-000000000000", "/analyses/new", "/settings"];

// Cases 3 and 9: the API answers with a network's login page, or with an error.
for (const [what, reply] of [
  ["a network login page that answers 200", { status: 200, contentType: "text/html", body: "<!doctype html><title>Hotel Wi-Fi</title>" }],
  ["a server error", { status: 500, contentType: "application/json", body: '{"error":"internal"}' }],
] as const) {
  test(`${what}: every page says something and none is blank`, async ({ page }) => {
    await signInAsAthlete(page);
    await page.route("**/api/**", (route) => (new URL(route.request().url()).pathname === "/api/me" ? route.fallback() : route.fulfill(reply)));
    for (const path of PAGES) {
      await page.goto(path);
      await expect(page.getByRole("heading", { level: 1 }), path).toBeVisible();
      if (path === "/analyses/new") {
        await expect(page.getByRole("radio", { name: "Spin bowling" }), path).toBeVisible();
        continue;
      }
      await expect(page.locator("main"), path).toContainText(/did not load|could not|not reachable|This did not load|Try again|Check again/);
    }
  });
}

test("a login page that answers 200 for /api/me too is 'server not reachable', not 'sign in'", async ({ page }) => {
  await page.route("**/api/me", (route) => route.fulfill({ status: 200, contentType: "text/html", body: "<!doctype html>" }));
  await page.goto("/history");
  await expect(page.getByRole("heading", { name: "Server not reachable" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Try again" })).toBeVisible();
});

// Case 10.
test("a link to something deleted says so and gives a way back", async ({ page }) => {
  await signInAsAthlete(page);
  await page.goto("/analyses/00000000-0000-0000-0000-000000000000");
  await expect(page.getByText("This analysis does not exist, or it is not yours.")).toBeVisible();
  await page.getByRole("link", { name: "See your history" }).click();
  await expect(page).toHaveURL(/\/history$/);
});
