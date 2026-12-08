import { copyFile, cp, mkdir, readFile, rm, writeFile } from "node:fs/promises";
import { basename } from "node:path";

import { pages, repository, sourceBranch } from "./pages.mjs";

const root = new URL("../", import.meta.url);
const content = new URL("./src/content/docs/", import.meta.url);
const artifact = new URL("dist/pages/", root);

await Promise.all([rm(content, { recursive: true, force: true }), rm(artifact, { recursive: true, force: true })]);
await Promise.all([mkdir(content, { recursive: true }), mkdir(artifact, { recursive: true })]);

for (const [slug, source] of pages) {
  const markdown = await readFile(new URL(source, root), "utf8");
  const heading = /^# (.+)\r?\n+/.exec(markdown);
  if (!heading) {
    throw new Error(`${source} must begin with a level-one heading`);
  }
  const title = JSON.stringify(heading[1]);
  const editUrl = `${repository}/edit/${sourceBranch}/${source}`;
  // Starlight provides the page outline. Keep the Markdown contents list for GitHub.
  const body = markdown
    .slice(heading[0].length)
    .replace(/^Contents:\r?\n\r?\n(?:- \[[^\r\n]+\]\(#[^\r\n)]+\)\r?\n)+\r?\n/m, "");
  await writeFile(new URL(`${slug}.md`, content), `---\ntitle: ${title}\neditUrl: ${editUrl}\n---\n\n${body}`);
}

await cp(new URL("site/", root), artifact, {
  recursive: true,
  filter(path) {
    const name = basename(path);
    return !name.startsWith(".") && !name.endsWith(".md");
  },
});
await copyFile(new URL("scripts/get.sh", root), new URL("install.sh", artifact));
