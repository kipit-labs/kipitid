// Fills in pages/index.html, the template Vite built from site/, for each language: English there, French in fr/. No
// script reaches the browser.
import { copyFile, mkdir, readFile, rm, writeFile } from "node:fs/promises";

const at = (path) => new URL(`../${path}`, import.meta.url);
const { pages } = await import("../pages-ssr/entry-server.js");
const template = await readFile(at("pages/index.html"), "utf8");

for (const { lang, body, ...head } of pages) {
  const dir = lang === "en" ? "" : `${lang}/`;
  let html = template;
  for (const [key, text] of Object.entries({ "{{lang}}": lang, "{{url}}": `https://kipit-labs.github.io/kipitid/${dir}`, "{{title}}": head.title, "{{description}}": head.description, "<!--page-->": body })) {
    if (!html.includes(key)) throw new Error(`site/index.html has no ${key}`);
    html = html.replaceAll(key, () => text);
  }
  await mkdir(at(`pages/${dir}`), { recursive: true });
  await writeFile(at(`pages/${dir}index.html`), html);
}
await copyFile(at("site/og.png"), at("pages/og.png"));
await rm(at("pages-ssr"), { recursive: true });
