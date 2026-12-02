import {
  cp,
  lstat,
  mkdir,
  readFile,
  readdir,
  readlink,
  rename,
  rm,
  stat,
  symlink,
  unlink,
  writeFile,
} from "node:fs/promises";
import { dirname, join } from "node:path";

import { gitOrThrow, ifMissing } from "./io.mjs";
import { expandHome } from "./scope.mjs";

// A slug cannot contain a path separator, so the move stays inside root.
const namePattern = /^[a-z0-9]+(-[a-z0-9]+)*$/u;
// Brain skills carry this prefix, so a session shows which skill came from the brain.
export const brainPrefix = "brain-";
// Vendored third-party skills are linked under this prefix.
export const thirdPartyPrefix = "brain-tp-";

function skillError(message, code) {
  return Object.assign(new Error(message), { code });
}

function checkSkillName(name) {
  if (typeof name !== "string" || !namePattern.test(name)) {
    throw skillError(`bad skill name: ${name}`, "BAD_NAME");
  }
  if (!name.startsWith(brainPrefix) || name.startsWith(thirdPartyPrefix)) {
    throw skillError(`skill name needs the ${brainPrefix} prefix: ${name}`, "BAD_NAME");
  }
}

// skillMove checks the name and both paths, and returns the move from drafts to active.
async function skillMove(root, name) {
  checkSkillName(name);
  const draftRel = join("skills", "drafts", name);
  const activeRel = join("skills", "active", name);
  if (!(await ifMissing(lstat(join(root, draftRel)), null))?.isDirectory()) {
    throw skillError(`missing draft: ${name}`, "ENOENT");
  }
  if (await ifMissing(lstat(join(root, activeRel)), null)) {
    throw skillError(`active skill exists: ${name}`, "EXISTS");
  }
  const wasTracked = gitOrThrow(root, ["ls-files", "-z", "--", draftRel]).length > 0;
  return { name, draftRel, activeRel, wasTracked };
}

// acceptSkill moves a draft skill of the home to the active skills of the home, commits the
// move in the home repo, and links the skills into the targets of the brain root.
export async function acceptSkill(root, home, name) {
  const move = await skillMove(home, name);
  await mkdir(join(home, "skills", "active"), { recursive: true });
  await rename(join(home, move.draftRel), join(home, move.activeRel));
  try {
    commitMove(home, move);
  } catch (err) {
    // A failed commit puts the draft back, so a retry starts clean.
    await undoMove(home, move);
    throw err;
  }
  const targets = await readLinkTargets(root);
  if (targets.length === 0) {
    return;
  }
  await linkSkills(root, targets, { apply: true, home });
}

// Read link paths after the commit. A missing file means no refresh. A leading ~/ is the
// home directory, so the file works on any machine.
export async function readLinkTargets(root) {
  const text = await ifMissing(readFile(join(root, "mcp", "link-targets.txt"), "utf8"), "");
  return text
    .split("\n")
    .filter((line) => line.trim() !== "")
    .map((line) => expandHome(line));
}

// linkSkills links the brain skills (skills/active) and the vendored third-party skills into
// each target. A vendored skill is linked from a copy in .agents/linked named brain-tp-<name>.
// A target entry that is not a brain link (a folder, or a link to somewhere else) belongs
// to another install, so it is skipped. A brain link whose skill is gone is removed, also
// a link into .agents/skills from an install before the prefix, and a dead brain link of a
// checkout that moved. Each line starts with added, updated, unchanged, removed, or skipped.
// apply writes the links. home, when set, adds the skills of the user in <home>/skills/active.
export async function linkSkills(root, targets, { apply, home }) {
  const dirs = {
    active: join(root, "skills", "active"),
    homeActive: home ? join(home, "skills", "active") : null,
    vendored: join(root, ".agents", "skills"),
    linked: join(root, ".agents", "linked"),
  };
  const sources = await skillSources(root, dirs, apply);
  const links = {
    sources,
    names: [...sources.keys()].toSorted((a, b) => (a < b ? -1 : 1)),
    sourceDirs: [dirs.active, dirs.homeActive, dirs.linked, dirs.vendored].filter(Boolean),
    apply,
  };
  const lines = [];
  for (const target of targets) {
    // Stale links go first, so a renamed skill frees its name before the new link.
    const stale = await removeStale(target, links);
    lines.push(...stale, ...(await linkTarget(target, links)));
  }
  return lines;
}

// skillSources maps each skill name to the dir its link points at.
async function skillSources(root, dirs, apply) {
  const { active, vendored, linked } = dirs;
  const sources = new Map();
  for (const name of await skillNames(active)) {
    sources.set(name, join(active, name));
  }
  await addHomeSkills(sources, dirs.homeActive);
  if (apply) {
    await prefixThirdParty(vendored, linked);
    await agentSkills(root, linked);
  }
  for (const name of await skillNames(vendored)) {
    sources.set(thirdPartyPrefix + name, join(linked, thirdPartyPrefix + name));
  }
  // Each agent gets a skill of the same name that runs it, so a skill is the one entry point.
  for (const name of await agentNames(root)) {
    if (!sources.has(name)) {
      sources.set(name, join(linked, name));
    }
  }
  return sources;
}

// addHomeSkills adds the skills of the user. A skill with the name of a brain skill stays
// unlinked: the brain skill wins.
async function addHomeSkills(sources, homeActive) {
  for (const name of homeActive ? await skillNames(homeActive) : []) {
    if (!sources.has(name)) {
      sources.set(name, join(homeActive, name));
    }
  }
}

async function removeStale(target, links) {
  const lines = [];
  for (const dest of await staleLinks(target, links.sourceDirs, links.names)) {
    lines.push(`removed ${dest}`);
    if (links.apply) {
      await unlink(dest);
    }
  }
  return lines;
}

async function linkTarget(target, links) {
  const lines = [];
  for (const name of links.names) {
    const source = links.sources.get(name);
    const dest = join(target, name);
    const status = await linkStatus(source, dest, links.sourceDirs);
    lines.push(status === "skipped" ? `skipped ${dest} (not a brain link)` : `${status} ${dest}`);
    if (!links.apply || status === "skipped" || status === "unchanged") {
      continue;
    }
    await mkdir(target, { recursive: true });
    await replaceLink(source, dest);
  }
  return lines;
}

async function linkStatus(source, dest, sourceDirs) {
  if (await isForeign(dest, sourceDirs)) {
    return "skipped";
  }
  const current = await ifMissing(readlink(dest), null);
  if (current === source) {
    return "unchanged";
  }
  return current === null ? "added" : "updated";
}

// prefixThirdParty copies each vendored skill to linked/brain-tp-<name> and sets that name
// in the frontmatter. The copy is rebuilt on each run, so a skill update reaches it.
async function prefixThirdParty(vendored, linked) {
  // Keep linked/opencode-agents and linked/agy-plugin: setup-config.mjs writes them, and
  // OpenCode and agy link into them.
  await mkdir(linked, { recursive: true });
  for (const entry of await readdir(linked)) {
    if (entry !== "opencode-agents" && entry !== "agy-plugin") {
      await rm(join(linked, entry), { recursive: true, force: true });
    }
  }
  for (const name of await skillNames(vendored)) {
    const dest = join(linked, thirdPartyPrefix + name);
    await cp(join(vendored, name), dest, { recursive: true });
    const file = join(dest, "SKILL.md");
    const text = await readFile(file, "utf8");
    await writeFile(file, text.replace(/^name:.*$/mu, `name: ${thirdPartyPrefix}${name}`));
  }
}

async function agentNames(root) {
  return (await ifMissing(readdir(join(root, "agents")), []))
    .filter((n) => n.endsWith(".md"))
    .map((n) => n.slice(0, -3))
    .toSorted();
}

// agentSkills writes linked/<agent>/SKILL.md from templates/agent-skill.md for each agent.
async function agentSkills(root, linked) {
  const names = await agentNames(root);
  if (names.length === 0) {
    return;
  }
  const template = await readFile(join(root, "templates", "agent-skill.md"), "utf8");
  for (const name of names) {
    const text = await readFile(join(root, "agents", `${name}.md`), "utf8");
    // skill_description lets the entry skill trigger on requests that the agent itself waits for.
    const description =
      text.match(/^skill_description:\s*(.*)$/mu)?.[1] ??
      text.match(/^description:\s*(.*)$/mu)?.[1] ??
      `"Run the ${name} agent."`;
    await mkdir(join(linked, name), { recursive: true });
    await writeFile(
      join(linked, name, "SKILL.md"),
      template.replaceAll("{{name}}", name).replace("{{description}}", () => description),
    );
  }
}

// skillNames lists the directories in dir that hold a SKILL.md. A missing dir has none.
export async function skillNames(dir) {
  const names = [];
  for (const entry of await ifMissing(readdir(dir, { withFileTypes: true }), [])) {
    if (entry.isDirectory() && (await ifMissing(lstat(join(dir, entry.name, "SKILL.md")), null))) {
      names.push(entry.name);
    }
  }
  return names;
}

// isForeign tells whether dest holds something that is not a brain link: a folder, a file,
// or a link to another place. A missing dest and a dead link are free.
async function isForeign(dest, sourceDirs) {
  const info = await ifMissing(lstat(dest), null);
  if (!info) {
    return false;
  }
  if (!info.isSymbolicLink()) {
    return true;
  }
  if (await isDead(dest)) {
    return false;
  }
  return !sourceDirs.includes(dirname(await readlink(dest)));
}

const isDead = async (link) => !(await ifMissing(stat(link), null));

// A link into a brain source dir whose skill is gone, or a dead link with the brain prefix.
// Links to other places stay.
async function staleLinks(target, sourceDirs, names) {
  const keep = new Set(names);
  const out = [];
  for (const entry of await ifMissing(readdir(target, { withFileTypes: true }), [])) {
    if (!entry.isSymbolicLink() || keep.has(entry.name)) {
      continue;
    }
    const dest = join(target, entry.name);
    const dead = entry.name.startsWith(brainPrefix) && (await isDead(dest));
    if (dead || sourceDirs.includes(dirname(await readlink(dest)))) {
      out.push(dest);
    }
  }
  return out;
}

// Stage and commit only the moved skill. Do not push.
function commitMove(root, move) {
  const { name, draftRel, activeRel, wasTracked } = move;
  const paths = wasTracked ? [draftRel, activeRel] : [activeRel];
  gitOrThrow(root, ["add", ...(wasTracked ? ["-A"] : []), "--", ...paths]);
  gitOrThrow(root, ["commit", "--no-gpg-sign", "-m", `skill: accept ${name}`, "--", ...paths]);
}

async function undoMove(root, move) {
  try {
    gitOrThrow(root, ["reset", "-q", "--", move.draftRel, move.activeRel]);
  } catch {
    // The reset only clears the index. The rename below restores the files.
  }
  await rename(join(root, move.activeRel), join(root, move.draftRel));
}

async function replaceLink(source, dest) {
  await ifMissing(unlink(dest));
  await symlink(source, dest);
}
