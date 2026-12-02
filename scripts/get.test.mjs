import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { mkdir, mkdtemp, readFile, realpath, rm, symlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const script = fileURLToPath(new URL("get.sh", import.meta.url));
const commit = ["-c", "user.name=brain-test", "-c", "user.email=brain-test@example.com", "-c", "commit.gpgsign=false"];

// The fake brain repo: its install.sh writes its arguments as one line to INSTALL_LOG.
const fakeInstall = `#!/bin/bash
printf '%s\\n' "$*" >> "$INSTALL_LOG"
`;

async function sandbox(t) {
  const base = await mkdtemp(join(await realpath(tmpdir()), "brain-get-"));
  t.after(() => rm(base, { recursive: true, force: true }));
  const box = {
    base,
    home: join(base, "home"),
    origin: join(base, "origin"),
    stubs: join(base, "stubs"),
    log: join(base, "install.log"),
  };
  await mkdir(box.home);
  await mkdir(box.stubs);
  await symlink(process.execPath, join(box.stubs, "node"));
  await mkdir(join(box.origin, "scripts"), { recursive: true });
  await writeFile(join(box.origin, "scripts", "install.sh"), fakeInstall, { mode: 0o755 });
  git(box.origin, "init", "-q", "-b", "master");
  git(box.origin, "add", ".");
  git(box.origin, ...commit, "commit", "-q", "-m", "init");
  return box;
}

function git(dir, ...args) {
  return execFileSync("git", ["-C", dir, ...args], { encoding: "utf8" });
}

// run starts get.sh the way bash runs it from curl, with answers in a file when given.
async function run(box, flags = [], answers, env = {}) {
  const tty = join(box.base, "answers");
  if (answers !== undefined) {
    await writeFile(tty, answers.map((a) => `${a}\n`).join(""));
  }
  const result = spawnSync("/bin/bash", [script, ...flags], {
    encoding: "utf8",
    env: {
      HOME: box.home,
      PATH: `${box.stubs}:/usr/bin:/bin`,
      BRAIN_REPO_URL: box.origin,
      BRAIN_TTY: answers === undefined ? join(box.base, "no-tty") : tty,
      INSTALL_LOG: box.log,
      ...env,
    },
  });
  return { code: result.status, stdout: result.stdout, stderr: result.stderr };
}

async function installCalls(box) {
  return (await readFile(box.log, "utf8")).split("\n").slice(0, -1);
}

test("TestGetWithYesClonesAndInstalls (get.sh)", async (t) => {
  const box = await sandbox(t);

  const out = await run(box, ["--yes"]);

  assert.equal(out.code, 0, out.stderr);
  const dir = join(box.home, ".local", "share", "agent-brain", "repo");
  assert.match(out.stdout, new RegExp(`Cloning the brain repo into ${dir}\n`, "u"));
  assert.equal(git(dir, "rev-parse", "HEAD"), git(box.origin, "rev-parse", "HEAD"));
  assert.deepEqual(await installCalls(box), [""]);
});

test("TestGetAnswersSetTheInstallOptions", async (t) => {
  const box = await sandbox(t);
  await mkdir(join(box.home, ".codex"));

  // Repo folder, home folder, home repo, Codex, LSP, git guard, dry run, apply.
  const out = await run(box, [], ["~/brain", "~/my-home", "git@example.com:me/home.git", "n", "n", "", "y", "y"]);

  assert.equal(out.code, 0, out.stderr);
  assert.match(git(join(box.home, "brain"), "log", "--oneline"), /init/u);
  const options = `--home ${join(box.home, "my-home")} --home-repo git@example.com:me/home.git --no-codex --no-lsp`;
  assert.deepEqual(await installCalls(box), [`--dry-run ${options}`, options]);
  assert.match(out.stderr, /Set up Codex\? \(Y\/n\) \[Y\]: /u);
  assert.doesNotMatch(out.stderr, /agy/u);
});

test("TestGetStopsAfterTheDryRunWhenTheUserSaysNo", async (t) => {
  const box = await sandbox(t);

  const out = await run(box, [], ["", "", "-", "", "", "y", "n"]);

  assert.equal(out.code, 0, out.stderr);
  assert.deepEqual(await installCalls(box), ["--dry-run"]);
  assert.match(out.stdout, /Nothing installed\. Run .*scripts\/install\.sh to install later\.\n/u);
});

test("TestGetPullsAnExistingCheckoutAndPassesOptions", async (t) => {
  const box = await sandbox(t);
  assert.equal((await run(box, ["--yes"])).code, 0);
  git(box.origin, ...commit, "commit", "-q", "--allow-empty", "-m", "second");

  const out = await run(box, ["--yes", "--", "--no-lsp", "--dry-run"]);

  assert.equal(out.code, 0, out.stderr);
  const dir = join(box.home, ".local", "share", "agent-brain", "repo");
  assert.match(out.stdout, /Updating the brain repo in /u);
  assert.equal(git(dir, "rev-parse", "HEAD"), git(box.origin, "rev-parse", "HEAD"));
  assert.deepEqual((await installCalls(box)).at(-1), "--no-lsp --dry-run");
});

test("TestGetStopsOnMissingOrOldTools", async (t) => {
  const box = await sandbox(t);

  const noGit = await run(box, ["--yes"], undefined, { PATH: box.stubs });
  assert.equal(noGit.code, 1);
  assert.match(noGit.stderr, /✗ git not found\. Install it with: /u);

  await rm(join(box.stubs, "node"));
  await writeFile(join(box.stubs, "node"), '#!/bin/sh\ncase "$1" in -p) echo 18 ;; *) echo v18.0.0 ;; esac\n', {
    mode: 0o755,
  });
  const oldNode = await run(box, ["--yes"]);
  assert.equal(oldNode.code, 1);
  assert.match(oldNode.stderr, /✗ node 24 or later is required\. Found v18\.0\.0\. Update it with: /u);
});

test("TestGetStopsWithoutATerminalOrOnAForeignFolder", async (t) => {
  const box = await sandbox(t);

  const noTty = await run(box);
  assert.equal(noTty.code, 1);
  assert.match(noTty.stderr, /✗ No terminal to ask in\. Run with --yes/u);

  const other = join(box.base, "other");
  await mkdir(other);
  await writeFile(join(other, "notes.txt"), "mine\n");
  const foreign = await run(box, ["--yes", "--dir", other]);
  assert.equal(foreign.code, 1);
  assert.match(foreign.stderr, /is not a brain checkout\. Pick another folder with --dir\./u);
});
