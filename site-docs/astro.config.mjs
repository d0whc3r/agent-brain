import { basename, posix } from "node:path";

import starlight from "@astrojs/starlight";
import { defineConfig } from "astro/config";

import { docsPath, pages, repository, sections, sourceBranch } from "./pages.mjs";

const slugsBySource = new Map(Array.from(pages, ([slug, source]) => [source, slug]));

function rewriteLink(node, context) {
  const source = pages.get(basename(context.fileURL?.pathname ?? "", ".md"));
  if (!source || /^(?:[a-z][a-z\d+.-]*:|[/#?])/i.test(node.url)) {
    return;
  }
  const [, path, suffix] = /^([^?#]*)(.*)$/.exec(node.url);
  const target = posix.join(posix.dirname(source), path);
  const slug = slugsBySource.get(target);
  const location = path.endsWith("/") ? "tree" : "blob";
  const url = slug
    ? `${docsPath}${slug === "index" ? "" : `${slug}/`}${suffix}`
    : `${repository}/${location}/${sourceBranch}/${target}${suffix}`;
  context.setField(node, "url", url);
}

export default defineConfig({
  site: "https://d0whc3r.github.io",
  base: docsPath,
  outDir: "../dist/pages/docs",
  trailingSlash: "always",
  integrations: [
    {
      name: "agent-brain-doc-links",
      hooks: {
        "astro:config:setup": ({ config }) => {
          config.markdown.processor.options.mdastPlugins.push({
            name: "agent-brain-doc-links",
            link: rewriteLink,
            definition: rewriteLink,
          });
        },
      },
    },
    starlight({
      title: "agent-brain Docs",
      description: "Install agent-brain, set up your brain home, and find commands and workflows.",
      logo: { light: "../site/logo.svg", dark: "../site/logo-dark.svg" },
      favicon: "../favicon.svg",
      // GitHub Pages serves the landing's 404 page across the project.
      disable404Route: true,
      social: [{ icon: "github", label: "GitHub", href: repository }],
      customCss: ["./src/docs.css"],
      sidebar: [
        { label: "Overview", slug: "" },
        ...sections.map(({ label, pages }) => ({ label, items: pages.map(([slug]) => slug) })),
        { label: "Back to website", link: "../" },
      ],
    }),
  ],
});
