import { existsSync, readdirSync } from "node:fs";
import { copyFile, mkdir, readFile, readdir, stat } from "node:fs/promises";
import { hostname } from "node:os";
import { dirname, join, relative } from "node:path";

import { git, gitOrThrow, ifMissing } from "./io.mjs";
import { brainPrefix } from "./skills.mjs";

// The paths of an old checkout that held the data of the user before the brain home existed.
const dataPaths = ["brain.config.json", "premises.base", "memory", "dod", ".obsidian"];

// migrateHome copies the data of the user from an old checkout into the home. Each line starts
// with added, updated, unchanged, or conflict, then the path in the home. A home file that still
// equals its template copy is updated. A home file the user changed is a conflict and stays.
export async function migrateHome(root, home, { from, apply }) {
  const lines = [];
  for (const rel of await migrationFiles(root, from)) {
    const status = await copyStatus(join(from, rel), join(home, rel), join(root, "templates", "home", rel));
    lines.push(`${status} ${rel}`);
    if (apply && (status === "added" || status === "updated")) {
      await mkdir(dirname(join(home, rel)), { recursive: true });
      await copyFile(join(from, rel), join(home, rel));
    }
  }
  return lines;
}

// homeStarters lists each starter premise of the template that the home has neither as a
// premise nor as a dropped premise, so an update offers new starters and never brings back one
// that the user removed. apply copies each one into the home as a candidate.
export async function homeStarters(root, home, apply) {
  const dir = join(root, "templates", "home", "memory", "premises");
  const lines = [];
  for (const name of (await ifMissing(readdir(dir), [])).filter((n) => n.endsWith(".md")).toSorted()) {
    const known = await Promise.all(["premises", "dropped"].map((kind) => exists(join(home, "memory", kind, name))));
    if (known.includes(true)) {
      continue;
    }
    lines.push(`added memory/premises/${name}`);
    if (apply) {
      await mkdir(join(home, "memory", "premises"), { recursive: true });
      await copyFile(join(dir, name), join(home, "memory", "premises", name));
    }
  }
  return lines;
}

// syncHome commits each change under the top-level paths of templates/home, rebases the
// commits on origin, and pushes them. report gets one line for each step that changed
// something. warn gets the untracked and changed tracked files outside those paths, which the
// sync does not commit. A state that needs the user, such as no origin or a rebase conflict,
// throws an error with code SYNC and the steps to fix it.
export function syncHome(root, home, { report, warn }) {
  // A wrong home argument must not commit and push a brain checkout.
  if (existsSync(join(home, "bin", "brain.mjs"))) {
    throw syncError(`${home} is a brain checkout, not a brain home. Pass the home path.`);
  }
  const upstream = `origin/${syncBranch(home)}`;
  commitLayout(root, home, { report, warn });
  gitOrThrow(home, ["fetch", "-q", "origin"]);
  // An empty origin has no branch yet, so the first sync only pushes.
  const known = git(home, ["rev-parse", "--verify", "--quiet", upstream]) !== null;
  if (known) {
    rebase(home, upstream, report);
  }
  const ahead = count(home, known ? `${upstream}..HEAD` : "HEAD");
  if (ahead === 0) {
    report(`up to date with ${upstream}`);
    return;
  }
  gitOrThrow(home, ["push", "-q", "-u", "origin", "HEAD"]);
  report(`pushed ${ahead} commits to ${upstream}`);
}

// syncBranch returns the branch of the home, or throws when the home is not ready to sync.
function syncBranch(home) {
  const gitDir = git(home, ["rev-parse", "--absolute-git-dir"]);
  if (gitDir === null) {
    throw syncError(`${home} is not a git repo. Run scripts/install.sh --home-repo URL to clone your home repo.`);
  }
  if (git(home, ["remote", "get-url", "origin"]) === null) {
    throw syncError(
      `the home has no origin. Create an empty private repo, then run:\n  git -C ${home} remote add origin URL\n  brain home sync`,
    );
  }
  if (["rebase-merge", "rebase-apply"].some((dir) => existsSync(join(gitDir, dir)))) {
    throw syncError(rebaseSteps(home));
  }
  const branch = git(home, ["branch", "--show-current"]);
  if (!branch) {
    throw syncError(`the home is on no branch. Run git -C ${home} switch BRANCH, then brain home sync.`);
  }
  return branch;
}

// layoutPaths lists the top-level paths of templates/home that exist in the home or in its
// index. git add fails on a pathspec that matches nothing.
function layoutPaths(root, home) {
  return readdirSync(join(root, "templates", "home"))
    .map((name) => (name === "gitignore" ? ".gitignore" : name))
    .filter((path) => existsSync(join(home, path)) || git(home, ["ls-files", "--", path]));
}

function commitLayout(root, home, { report, warn }) {
  const paths = layoutPaths(root, home);
  // git add -A with no pathspec stages the whole tree.
  if (paths.length > 0) {
    gitOrThrow(home, ["add", "-A", "--", ...paths]);
  }
  // After the add, --modified lists only tracked files outside the layout, deleted ones too.
  const others = gitOrThrow(home, ["ls-files", "--others", "--modified", "--exclude-standard"]).trimEnd();
  if (others !== "") {
    warn(`not synced, outside the home layout: ${others.split("\n").join(", ")}`);
  }
  if (git(home, ["diff", "--cached", "--quiet"]) !== null) {
    return;
  }
  const message = `brain: sync from ${hostname()}`;
  gitOrThrow(home, ["commit", "--no-gpg-sign", "-q", "-m", message]);
  report(`committed ${message}`);
}

// rebase leaves a conflict in place for the user, because only the user knows which text of a
// premise to keep.
function rebase(home, upstream, report) {
  const behind = count(home, `HEAD..${upstream}`);
  if (behind === 0) {
    return;
  }
  try {
    gitOrThrow(home, ["rebase", "-q", "--autostash", "--no-gpg-sign", upstream]);
  } catch (err) {
    if (!git(home, ["diff", "--name-only", "--diff-filter=U"])) {
      throw err;
    }
    throw syncError(rebaseSteps(home));
  }
  report(`pulled ${behind} commits from ${upstream}`);
}

function rebaseSteps(home) {
  const files = (git(home, ["diff", "--name-only", "--diff-filter=U"]) ?? "").split("\n").filter(Boolean);
  const conflicts = files.map((file) => `conflict ${file}\n`).join("");
  const add = files.length > 0 ? `  git add ${files.join(" ")}\n` : "";
  return `${conflicts}A rebase of the home is in progress. Keep the right text in each file, then run:\n  cd ${home}\n${add}  git rebase --continue\n  brain home sync`;
}

function count(home, range) {
  return Number(gitOrThrow(home, ["rev-list", "--count", range]));
}

function syncError(message) {
  return Object.assign(new Error(message), { code: "SYNC" });
}

// migrationFiles lists the data paths, the flows that the brain does not ship, every brain-
// draft skill, and each active skill that the brain does not ship.
async function migrationFiles(root, from) {
  const files = [];
  for (const path of dataPaths) {
    files.push(...(await filesUnder(from, path)));
  }
  files.push(...(await userFlows(root, from)));
  for (const name of await names(join(from, "skills", "drafts"))) {
    if (name.startsWith(brainPrefix)) {
      files.push(...(await filesUnder(from, join("skills", "drafts", name))));
    }
  }
  const shipped = new Set(await names(join(root, "skills", "active")));
  for (const name of await names(join(from, "skills", "active"))) {
    if (!shipped.has(name)) {
      files.push(...(await filesUnder(from, join("skills", "active", name))));
    }
  }
  return files;
}

async function userFlows(root, from) {
  const shipped = new Set(await names(join(root, "flows")));
  return (await names(join(from, "flows")))
    .filter((name) => name.endsWith(".md") && !shipped.has(name))
    .map((name) => join("flows", name));
}

// filesUnder lists the files at rel inside base: rel itself when it is a file, or every file
// below it when it is a folder. A missing path lists nothing.
async function filesUnder(base, rel) {
  const info = await ifMissing(stat(join(base, rel)), null);
  if (!info) {
    return [];
  }
  if (!info.isDirectory()) {
    return [rel];
  }
  const entries = await readdir(join(base, rel), { recursive: true, withFileTypes: true });
  return entries
    .filter((entry) => entry.isFile())
    .map((entry) => relative(base, join(entry.parentPath, entry.name)))
    .toSorted();
}

async function copyStatus(src, dest, template) {
  const [source, current, starter] = await Promise.all([src, dest, template].map((p) => ifMissing(readFile(p), null)));
  if (current === null) {
    return "added";
  }
  if (current.equals(source)) {
    return "unchanged";
  }
  // A home file that still equals its template copy holds no change of the user.
  if (starter !== null && current.equals(starter)) {
    return "updated";
  }
  return "conflict";
}

async function names(dir) {
  return (await ifMissing(readdir(dir), [])).toSorted();
}

async function exists(path) {
  return (await ifMissing(stat(path), null)) !== null;
}
