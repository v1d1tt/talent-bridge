import { expect, test, type Page } from "@playwright/test";
import { unexpected } from "./console";

// The athlete's history (slice 8) on the real server. A new athlete opens
// the book on its first page; the pages with sessions are tested with the
// server's data in internal/history and with stubbed data in Vitest.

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
  const sub = `e2e-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  await page.goto("/signin");
  await page.getByRole("link", { name: "Sign in with Google" }).click();
  await page.getByLabel("Subject (Google user id)").fill(sub);
  await page.getByLabel("Email", { exact: true }).fill(`${sub}@example.com`);
  await page.getByLabel("Name", { exact: true }).fill("Kabir Das");
  await page.getByRole("button", { name: "Continue" }).click();
  await page.getByRole("radio", { name: /Athlete/ }).check();
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("navigation", { name: "Main" })).toContainText("Athlete");
}

test("a new athlete's history is the first innings, with a way to start", async ({ page }) => {
  await signInAsAthlete(page);
  await page.getByRole("link", { name: "History", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "History" })).toBeVisible();
  await expect(page.getByRole("heading", { level: 2, name: "First innings" })).toBeVisible();
  await page.getByRole("link", { name: "Analyse your first clip" }).click();
  await expect(page).toHaveURL(/\/analyses\/new$/);
});

test("signed out, the history asks to sign in", async ({ page }) => {
  // No history request is made, so nothing is refused in the console.
  await page.goto("/history");
  await expect(page.getByText("Sign in to see your history.")).toBeVisible();
});
