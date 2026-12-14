import { expect, test } from "@playwright/test";

// Search setup on the built page and the real server: what a crawler that
// runs no script gets.

const SITE = "https://talent-bridge.livelyplant-beb9c42a.malaysiawest.azurecontainerapps.io";
const PUBLIC = [
  { path: "/", title: "Talent-Bridge", heading: "Your technique, scored against the pros" },
  { path: "/signin", title: "Sign in · Talent-Bridge", heading: "Sign in" },
  { path: "/settings", title: "Settings · Talent-Bridge", heading: "Settings" },
];

test("robots.txt blocks nothing and names the sitemap", async ({ request }) => {
  const res = await request.get("/robots.txt");
  expect(res.status()).toBe(200);
  expect(res.headers()["content-type"]).toContain("text/plain");
  const body = await res.text();
  expect(body).toContain("User-agent: *\nAllow: /\n");
  expect(body).not.toContain("Disallow");
  expect(body).toContain(`Sitemap: ${SITE}/sitemap.xml`);
});

test("sitemap.xml lists the public pages only", async ({ request }) => {
  const res = await request.get("/sitemap.xml");
  expect(res.status()).toBe(200);
  expect(res.headers()["content-type"]).toContain("xml");
  const urls = [...(await res.text()).matchAll(/<loc>([^<]*)<\/loc>/g)].map((m) => m[1]);
  expect(urls).toEqual(PUBLIC.map((p) => SITE + p.path));
});

test("each public page has its own title, description, preview tags and text in the HTML", async ({ request }) => {
  const descriptions = new Set<string>();
  for (const { path, title, heading } of PUBLIC) {
    const html = await (await request.get(path)).text();
    expect(html, path).toContain(`<title>${title}</title>`);
    expect(html, path).toContain(`<link rel="canonical" href="${SITE}${path}" />`);
    expect(html, path).toContain(`<meta property="og:url" content="${SITE}${path}" />`);
    expect(html, path).toContain(`<meta property="og:title" content="${title}" />`);
    expect(html, path).toContain(`<meta property="og:image" content="${SITE}/og.png" />`);
    expect(html, path).toContain(`>${heading}</h1>`);
    descriptions.add(/<meta name="description" content="([^"]+)"/.exec(html)![1]);
  }
  expect(descriptions.size).toBe(PUBLIC.length);
  expect(await (await request.get("/")).text()).toContain('<meta name="google-site-verification"');
  const image = await request.get("/og.png");
  expect(image.status()).toBe(200);
  expect(image.headers()["content-type"]).toBe("image/png");
});

test("the app replaces the served text: no page shows it twice", async ({ page }) => {
  for (const { path, heading } of PUBLIC) {
    await page.goto(path);
    await expect(page.getByRole("navigation", { name: "Main" }), path).toBeVisible();
    await expect(page.getByRole("heading", { level: 1 }), path).toHaveCount(1);
    await expect(page.getByRole("heading", { level: 1 }), path).toHaveText(heading);
  }
});
