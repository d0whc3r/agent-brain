import { parse, parseDocument, stringify } from "yaml";

// lineWidth 0 keeps each value on one line, so a long rule stays one line in Obsidian.
const yamlOptions = { lineWidth: 0 };

export function formatPremise(premise) {
  // An active premise from add has no occurrences to keep, and stringify skips undefined.
  const fields = premise.seen.length === 0 ? { ...premise, seen: undefined } : premise;
  return `---\n${stringify(fields, yamlOptions)}---\n`;
}

// changeFields sets only the changed fields. The YAML document keeps Obsidian metadata,
// comments, the body, and the line endings of the note.
export function changeFields(document, changes) {
  const newline = document.includes("\r\n") ? "\r\n" : "\n";
  const { yaml, rest } = splitFrontmatter(document.replaceAll("\r\n", "\n"));
  const doc = parseDocument(yaml);
  for (const [key, value] of Object.entries(changes)) {
    doc.set(key, value);
  }
  return `---\n${doc.toString(yamlOptions)}${rest}`.replaceAll("\n", newline);
}

// splitFrontmatter returns the YAML between the first two --- lines, the rest of the note
// from the closing --- line on, and the body after that line.
export function splitFrontmatter(text) {
  const lines = text.split("\n");
  if (lines[0].trim() !== "---") {
    throw new Error("missing frontmatter");
  }
  const end = lines.findIndex((line, i) => i > 0 && line.trim() === "---");
  if (end === -1) {
    throw new Error("missing frontmatter end");
  }
  return {
    yaml: lines.slice(1, end).join("\n"),
    rest: lines.slice(end).join("\n"),
    body: lines.slice(end + 1).join("\n"),
  };
}

// parseFrontmatter reads the premise fields and ignores any other key, such as Obsidian tags.
export function parseFrontmatter(data) {
  const fields = parse(splitFrontmatter(data.replaceAll("\r\n", "\n")).yaml) ?? {};
  return {
    id: scalar(fields.id),
    text: scalar(fields.text),
    strength: scalar(fields.strength),
    scope: scalar(fields.scope),
    repos: list(fields.repos),
    status: scalar(fields.status),
    source: scalar(fields.source),
    seen: list(fields.seen),
  };
}

// The premise checks compare strings, so YAML numbers and booleans become text.
function scalar(value) {
  return value === null || value === undefined ? "" : String(value);
}

function list(value) {
  if (value === null || value === undefined) {
    return [];
  }
  return (Array.isArray(value) ? value : [value]).map((item) => scalar(item));
}
