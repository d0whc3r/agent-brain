import { randomBytes } from "node:crypto";
import { constants } from "node:fs";
import { link, mkdir, open as openFile, readdir, rename, rm, writeFile } from "node:fs/promises";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { changeFields, formatPremise, parseFrontmatter, splitFrontmatter } from "./frontmatter.mjs";
import { checkPremise } from "./premise-check.mjs";
import { loadConfig, validScope } from "./scope.mjs";

export { statuses, strengths } from "./premise-check.mjs";

// defaultRoot is the repo that holds this file when BRAIN_ROOT is unset.
const defaultRoot = fileURLToPath(new URL("..", import.meta.url));
// defaultHome holds the data of the user when BRAIN_HOME is unset: brain.config.json, memory,
// the standing DoDs, and the flows and skills of the user. The checkout holds only code.
const defaultHome = join(homedir(), ".local", "share", "agent-brain", "home");

const idPattern = /^[a-z0-9]+(-[a-z0-9]+)*$/u;

export function brainRoot() {
  if (process.env.BRAIN_ROOT) {
    return process.env.BRAIN_ROOT;
  }
  return defaultRoot;
}

export function brainHome() {
  if (process.env.BRAIN_HOME) {
    return process.env.BRAIN_HOME;
  }
  return defaultHome;
}

export async function open(root) {
  for (const dir of ["premises", "dropped"]) {
    await mkdir(join(root, "memory", dir), { recursive: true, mode: 0o755 });
  }
  return new Store(root);
}

export class Store {
  // ponytail: the lock is per process; two processes can still interleave on one id.
  #queues = new Map();

  constructor(root) {
    this.root = root;
  }

  // locked runs fn after every earlier locked call on the same note.
  async #locked(id, fn) {
    const key = noteName(id);
    const previous = this.#queues.get(key);
    const { promise: done, resolve } = Promise.withResolvers();
    this.#queues.set(key, done);
    try {
      await previous;
      return await fn();
    } finally {
      resolve();
      if (this.#queues.get(key) === done) {
        this.#queues.delete(key);
      }
    }
  }

  // list returns premises with the status, active by default; null includes active and candidate in one scan.
  // A repo filter keeps premises for that repo or "*".
  // A scope filter keeps premises of that scope or "*". The empty scope ("") is a repo
  // that belongs to no scope: only premises that hold in every scope and every repo apply.
  async list(repo = "", scope = null, status = "active") {
    if (scope && !validScope(scope, loadConfig(this.root))) {
      throw new Error(`unknown scope ${JSON.stringify(scope)}`);
    }
    const { premises, problems } = await this.scan();
    for (const problem of problems) {
      process.stderr.write(`skip ${problem.file}: ${problem.reason}\n`);
    }
    return selectPremises(premises, { repo, scope, status });
  }

  // scan reads every .md note in memory/premises. It returns the valid premises, and the file and
  // reason of each note that add or update would reject. Obsidian can drop other notes here, and a
  // hand edit can break a premise, so one bad note does not hide every premise.
  async scan() {
    const dir = join(this.root, "memory", "premises");
    // A broken config fails the scan, so it does not mark every premise invalid.
    const config = loadConfig(this.root);
    const premises = [];
    const problems = [];
    for (const entry of await readdir(dir, { withFileTypes: true })) {
      if (entry.isDirectory() || !entry.name.endsWith(".md")) {
        continue;
      }
      try {
        premises.push(await readEntry(dir, entry.name, config));
      } catch (err) {
        // A YAML error ends its first line with ":" before the source excerpt.
        problems.push({ file: entry.name, reason: err.message.split("\n")[0].replace(/:$/u, "") });
      }
    }
    return { premises, problems };
  }

  // read returns the text of a premise file. A missing file throws a not-found error.
  async read(id) {
    return readNote(this.filePath("premises", id), id);
  }

  // get returns the premise fields and the body: the note text after the frontmatter, trimmed.
  // It does not check the fields, so show still reaches a note that list skips.
  async get(id) {
    const document = await this.read(id);
    const { body } = splitFrontmatter(document.replaceAll("\r\n", "\n"));
    return { ...parseFrontmatter(document), id, body: body.trim() };
  }

  async add(input) {
    const premise = normalize(input);
    checkPremise(premise, loadConfig(this.root));
    if (premise.id === "") {
      premise.id = slug(premise.text);
    }
    validateID(premise.id);
    const path = this.filePath("premises", premise.id);
    try {
      await writeDocument(path, formatPremise(premise), true);
    } catch (err) {
      if (err.code !== "EEXIST") {
        throw err;
      }
      const message = `premise ${JSON.stringify(premise.id)} exists. Use update, or pass --id`;
      throw Object.assign(new Error(message, { cause: err }), { code: "EEXIST" });
    }
    return premise;
  }

  // update changes only the fields that input sets.
  async update(id, input) {
    return this.#locked(id, () => this.#update(id, input));
  }

  async #update(id, input) {
    const document = await this.read(id);
    const premise = parseFrontmatter(document);
    const changes = { id };
    for (const key of ["text", "strength", "scope", "repos", "status", "source", "seen"]) {
      if (input[key] !== undefined) {
        premise[key] = input[key];
        changes[key] = input[key];
      }
    }
    premise.id = id;
    premise.repos = Array.isArray(premise.repos) ? premise.repos.slice() : [];
    premise.seen = Array.isArray(premise.seen) ? premise.seen.slice() : [];
    checkPremise(premise, loadConfig(this.root));
    await writeDocument(this.filePath("premises", id), changeFields(document, changes));
    return premise;
  }

  // see appends one occurrence of the rule to seen. The sv locale prints the local date as YYYY-MM-DD.
  async see(id, { date = new Date().toLocaleDateString("sv"), repo, origin }) {
    return this.#locked(id, async () => {
      const premise = await this.get(id);
      return this.#update(id, { seen: [...premise.seen, `${date} ${repo} ${origin}`] });
    });
  }

  // delete moves a note to dropped/. It takes an id, or the file name of a note that check
  // reports, such as Untitled.md, so it reaches every note that list skips. It returns the
  // premise fields, or null for a note whose frontmatter does not parse.
  async delete(id) {
    return this.#locked(id, () => this.#delete(id));
  }

  async #delete(id) {
    const name = noteName(id);
    const path = join(this.root, "memory", "premises", name);
    const document = await readNote(path, id);
    const stem = name.slice(0, -".md".length);
    const premise = parseOrNull(document);
    // A note whose frontmatter does not parse moves unchanged.
    const archived = premise ? changeFields(document, { id: stem, status: "dropped" }) : document;
    try {
      await writeDocument(join(this.root, "memory", "dropped", name), archived, true);
    } catch (err) {
      if (err.code !== "EEXIST") {
        throw err;
      }
      // A reused id keeps both archived versions.
      const version = `${stem}-${randomBytes(8).toString("hex")}.md`;
      await writeDocument(join(this.root, "memory", "dropped", version), archived, true);
    }
    await rm(path);
    return premise && { ...premise, id: stem };
  }

  // Search includes candidates for repeat detection. Filters have the same meaning as list.
  async search(query, { repo = "", scope = null, status = null } = {}) {
    const all = await this.list(repo, scope, status);
    const needle = query.toLowerCase();
    return all.filter((premise) => premise.id.includes(needle) || premise.text.toLowerCase().includes(needle));
  }

  filePath(dir, id) {
    validateID(id);
    return join(this.root, "memory", dir, `${id}.md`);
  }
}

function normalize(input) {
  return {
    id: input.id ?? "",
    text: input.text ?? "",
    strength: input.strength ?? "",
    scope: input.scope ?? "",
    repos: Array.isArray(input.repos) ? input.repos.slice() : [],
    status: input.status ? input.status : "active",
    source: input.source ?? "",
    seen: Array.isArray(input.seen) ? input.seen.slice() : [],
  };
}

// readNote returns the text of the note at path. A missing file throws a not-found error.
// O_NOFOLLOW refuses a symbolic link, which can point outside the brain home.
async function readNote(path, id) {
  let file;
  try {
    file = await openFile(path, constants.O_RDONLY | constants.O_NOFOLLOW);
  } catch (err) {
    throw noteError(err, id);
  }
  try {
    return await file.readFile("utf8");
  } finally {
    await file.close();
  }
}

function noteError(err, id) {
  const messages = { ENOENT: "not found", ELOOP: "is a symbolic link. Replace it with the file" };
  if (!messages[err.code]) {
    return err;
  }
  const message = `premise ${JSON.stringify(id)} ${messages[err.code]}: ${err.message}`;
  return Object.assign(new Error(message, { cause: err }), { code: err.code });
}

// noteName returns the file name of an id, or a .md file name with no path in it.
function noteName(id) {
  if (idPattern.test(id)) {
    return `${id}.md`;
  }
  if (!id.endsWith(".md") || id === ".md" || /[\\/]/u.test(id)) {
    throw new Error(`invalid id ${JSON.stringify(id)}`);
  }
  return id;
}

function parseOrNull(document) {
  try {
    return parseFrontmatter(document);
  } catch {
    return null;
  }
}

// readEntry returns the premise in the note name of dir. It throws when add or update would reject it.
async function readEntry(dir, name, config) {
  const id = name.slice(0, -".md".length);
  validateID(id);
  const premise = { ...parseFrontmatter(await readNote(join(dir, name), id)), id };
  checkPremise(premise, config);
  return premise;
}

function validateID(id) {
  if (!idPattern.test(id)) {
    throw new Error(`invalid id ${JSON.stringify(id)}`);
  }
}

function slug(text) {
  const id = text
    .normalize("NFD")
    .replaceAll(/\p{M}/gu, "")
    .toLowerCase()
    .replaceAll(/[^a-z0-9]+/gu, "-")
    .slice(0, 80)
    .replaceAll(/^-|-$/gu, "");
  if (id === "") {
    throw new Error("cannot make an id from the text. Pass --id");
  }
  return id;
}

// selectPremises applies the filters of list to premises that a scan already read.
export function selectPremises(premises, { repo = "", scope = null, status = "active" } = {}) {
  const out = premises.filter(
    (p) => (status === null || p.status === status) && matchesRepo(p, repo) && matchesScope(p, scope),
  );
  // File names are unique, so no two ids are equal.
  return out.toSorted((a, b) => (a.id < b.id ? -1 : 1));
}

function matchesScope(premise, scope) {
  if (scope === null) {
    return true;
  }
  if (premise.scope === "*") {
    return scope !== "" || premise.repos.includes("*");
  }
  return premise.scope === scope;
}

function matchesRepo(premise, repo) {
  return repo === "" || premise.repos.some((name) => name === repo || name === "*");
}

// Linking a complete temp file creates a premise without replacing another writer's file.
async function writeDocument(path, text, create = false) {
  const dir = dirname(path);
  await mkdir(dir, { recursive: true, mode: 0o755 });
  const tmp = join(dir, `.premise-${randomBytes(8).toString("hex")}`);
  try {
    await writeFile(tmp, text, { mode: 0o644 });
    if (create) {
      await link(tmp, path);
    } else {
      await rename(tmp, path);
    }
  } finally {
    await rm(tmp, { force: true });
  }
}
