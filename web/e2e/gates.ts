import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { expect, type Browser, type Page } from "@playwright/test";

/** A pose sequence fixture (fixtures/refs/<name>.json). */
export function friendClip(name: string): unknown {
  return JSON.parse(readFileSync(fileURLToPath(new URL(`./fixtures/refs/${name}.json`, import.meta.url)), "utf8"));
}

/**
 * Opens the leg spin side-on gate in the test database, as the admin
 * would: three references through the real admin API. They are the pose
 * sequences of three different indoor clips of the owner's friend (public
 * with consent): this test's own clip (friend-a, read once by this page's
 * pose code) and the two athlete fixtures of the scoring tests. Leg spin,
 * because its side-on stride rule (1.2 torso lengths) fits his short
 * action; the leave-one-pro-out scores are 78, 64 and 31 (gate: 25).
 */
export async function openLegSpinGate(browser: Browser, athlete: Page) {
  // Open already (an earlier test, or an earlier run on this database)? The
  // signed-in athlete's shot list says so, with no extra sign-in: the
  // sign-in routes allow 20 requests a minute per IP.
  const shots = await (await athlete.request.get("/api/shots")).json();
  if (shots.some((s: { code: string; scored: { side_on: boolean } }) => s.code === "leg_spin" && s.scored.side_on)) return;
  const ctx = await browser.newContext();
  const page = await ctx.newPage();
  const sub = `e2e-admin-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  await page.goto("/signin");
  await page.getByRole("link", { name: "Sign in with Google" }).click();
  await page.getByLabel("Subject (Google user id)").fill(sub);
  await page.getByLabel("Email", { exact: true }).fill("admin@example.com");
  await page.getByLabel("Name", { exact: true }).fill("Gate Opener");
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("navigation", { name: "Main" })).toContainText("Admin");
  const me = await (await page.request.get("/api/me")).json();
  for (const [file, player] of [
    ["friend-a", "Test clip A (synthetic set)"],
    ["friend-b", "Test clip B (synthetic set)"],
    ["friend-c", "Test clip C (synthetic set)"],
  ]) {
    const seq = friendClip(file);
    const res = await page.request.post("/api/admin/references", {
      headers: { "X-CSRF-Token": me.csrf_token },
      data: { shot: "leg_spin", view: "side_on", player, handedness: "right", source: "e2e fixture", pose_sequence: seq },
    });
    expect(res.status(), await res.text()).toBe(201);
  }
  await ctx.close();
}

