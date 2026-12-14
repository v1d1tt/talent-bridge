// Writes the HTML of the three public pages after `vite build`: each has its
// own title, description, link preview tags (Open Graph) and the page's real
// text, so a search bot that runs no script reads it. The app replaces the
// text when it starts (src/main.tsx). The Go server sends home.html for "/",
// signin.html for /signin and settings.html for /settings; every other page
// gets index.html.
import { readFile, writeFile } from "node:fs/promises";
import { messages as m } from "../src/messages.ts";

// The live address. robots.txt and sitemap.xml (public/) name it too.
const SITE = "https://talent-bridge.livelyplant-beb9c42a.malaysiawest.azurecontainerapps.io";

const esc = (s) => s.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");

const pages = [
  {
    file: "home.html",
    path: "/",
    title: m.appName,
    description: m.pageDescriptions.home,
    body: [
      `<h1 class="page__title home__title">${esc(m.home.heading)}</h1>`,
      `<p class="home__lede">${esc(m.home.intro)}</p>`,
      `<p><a href="/signin">${esc(m.home.signInToStart)}</a></p>`,
      `<ol class="ruled-list home__steps">${m.home.steps.map((s) => `<li>${esc(s)}</li>`).join("")}</ol>`,
    ],
  },
  {
    file: "signin.html",
    path: "/signin",
    title: `Sign in · ${m.appName}`,
    description: m.pageDescriptions.signIn,
    body: [
      `<h1 class="page__title">${esc(m.signIn.heading)}</h1>`,
      `<p class="intro">${esc(m.signIn.intro)}</p>`,
      `<p><a href="/auth/google/start">${esc(m.signIn.google)}</a></p>`,
      `<p class="note">${esc(m.signIn.privacy)}</p>`,
    ],
  },
  {
    file: "settings.html",
    path: "/settings",
    title: `${m.settings.heading} · ${m.appName}`,
    description: m.pageDescriptions.settings,
    body: [`<h1 class="page__title">${esc(m.settings.heading)}</h1>`, `<p class="intro">${esc(m.pageDescriptions.settings)}</p>`],
  },
];

/** Replaces exactly one match; a change to index.html that this no longer fits fails the build. */
function swap(html, pattern, text) {
  if (!pattern.test(html)) throw new Error(`pages: index.html has no ${pattern}`);
  return html.replace(pattern, () => text);
}

const shell = await readFile("dist/index.html", "utf8");
for (const p of pages) {
  const url = SITE + p.path;
  const tags = [
    `<title>${esc(p.title)}</title>`,
    `<link rel="canonical" href="${url}" />`,
    `<meta property="og:type" content="website" />`,
    `<meta property="og:site_name" content="${esc(m.appName)}" />`,
    `<meta property="og:title" content="${esc(p.title)}" />`,
    `<meta property="og:description" content="${esc(p.description)}" />`,
    `<meta property="og:url" content="${url}" />`,
    `<meta property="og:image" content="${SITE}/og.png" />`,
    `<meta property="og:image:width" content="1200" />`,
    `<meta property="og:image:height" content="630" />`,
    `<meta property="og:image:alt" content="${esc(m.pageDescriptions.preview)}" />`,
    `<meta name="twitter:card" content="summary_large_image" />`,
  ].join("\n    ");
  let html = swap(shell, /<title>[^<]*<\/title>/, tags);
  html = swap(html, /<meta\s+name="description"\s+content="[^"]*"\s*\/>/, `<meta name="description" content="${esc(p.description)}" />`);
  html = swap(html, /<div id="app"><\/div>/, `<div id="app"><main class="page">${p.body.join("")}</main></div>`);
  await writeFile(`dist/${p.file}`, html);
}
