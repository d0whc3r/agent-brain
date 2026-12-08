export const docsPath = "/agent-brain/docs/";
export const repository = "https://github.com/d0whc3r/agent-brain";
export const sourceBranch = "master";

export const sections = [
  {
    label: "Guides",
    pages: [
      ["getting-started", "docs/getting-started.md"],
      ["use-cases", "docs/use-cases.md"],
      ["home", "docs/home.md"],
    ],
  },
  {
    label: "Reference",
    pages: [
      ["catalog", "docs/catalog.md"],
      ["integrations", "docs/integrations.md"],
      ["repo-skills", "docs/repo-skills.md"],
      ["flow-format", "flows/README.md"],
    ],
  },
];

export const pages = new Map([["index", "site-docs/index.md"], ...sections.flatMap(({ pages }) => pages)]);
