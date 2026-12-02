import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { updateBrain } from "./update.mjs";

function git(cwd, ...args) {
  const config = [
    "-c",
    "user.name=brain-test",
    "-c",
    "user.email=brain-test@example.com",
    "-c",
    "commit.gpgsign=false",
  ];
  return execFileSync("git", ["-C", cwd, ...config, ...args], { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
}

async function commitFile(repo, path, text) {
  await mkdir(join(repo, path, ".."), { recursive: true });
  await writeFile(join(repo, path), text);
  git(repo, "add", path);
  git(repo, "commit", "-q", "-m", `change ${path}`);
}

// checkout makes a bare origin, a clone of it as the brain checkout, and a second clone that
// pushes one more commit, so the checkout is one commit behind after a fetch. The files are the
// ones that mcpVersion hashes.
async function checkout(t) {
  const base = await mkdtemp(join(tmpdir(), "brain-update-"));
  t.after(() => rm(base, { recursive: true, force: true }));
  const [origin, seed, brain] = ["origin", "seed", "brain"].map((name) => join(base, name));
  execFileSync("git", ["init", "-q", "--bare", "-b", "main", origin]);
  execFileSync("git", ["clone", "-q", origin, seed], { stdio: "ignore" });
  git(seed, "checkout", "-q", "-b", "main");
  await commitFile(seed, "package.json", '{"version":"0.0.0"}\n');
  await commitFile(seed, "pnpm-lock.yaml", "lockfileVersion: '9.0'\n");
  await commitFile(seed, "bin/brain.mjs", "\n");
  await commitFile(seed, "lib/mcp.mjs", "export const v = 1;\n");
  git(seed, "push", "-q", "origin", "main");
  execFileSync("git", ["clone", "-q", origin, brain]);
  await commitFile(seed, "lib/mcp.mjs", "export const v = 2;\n");
  git(seed, "push", "-q", "origin", "main");
  return { brain, seed };
}

async function update(brain, opts) {
  const out = { stdout: "", stderr: "" };
  const io = {
    stdout: { write: (chunk) => (out.stdout += chunk) },
    stderr: { write: (chunk) => (out.stderr += chunk) },
  };
  const code = await updateBrain(brain, opts, io);
  return { code, ...out };
}

const noInstall = () => assert.fail("install must not run");

test("TestUpdateReportsState", async (t) => {
  const { brain } = await checkout(t);
  const head = git(brain, "rev-parse", "HEAD");

  const { code, stdout } = await update(brain, { apply: false });

  assert.equal(code, 0);
  assert.match(stdout, /branch main, default origin\/main, behind 1, ahead 0, clean/u);
  assert.match(stdout, /run brain update --apply\n$/u);
  assert.equal(git(brain, "rev-parse", "HEAD"), head);
  assert.equal(await readFile(join(brain, "lib", "mcp.mjs"), "utf8"), "export const v = 1;\n");
});

test("TestUpdateApplyRefuses", async (t) => {
  await t.test("dirty tree", async (st) => {
    const { brain } = await checkout(st);
    await writeFile(join(brain, "lib", "mcp.mjs"), "edit\n");
    const { code, stderr } = await update(brain, { apply: true, install: noInstall });
    assert.equal(code, 1);
    assert.match(stderr, /work tree has changes/u);
  });

  await t.test("other branch", async (st) => {
    const { brain } = await checkout(st);
    git(brain, "checkout", "-q", "-b", "topic");
    const { code, stderr } = await update(brain, { apply: true, install: noInstall });
    assert.equal(code, 1);
    assert.match(stderr, /branch topic is not the default branch origin\/main/u);
  });

  await t.test("diverged", async (st) => {
    const { brain } = await checkout(st);
    await commitFile(brain, "local.txt", "local\n");
    const { code, stderr } = await update(brain, { apply: true, install: noInstall });
    assert.equal(code, 1);
    assert.match(stderr, /diverged from origin\/main: ahead 1, behind 1/u);
  });
});

test("TestUpdateApplyPullsAndInstalls", async (t) => {
  const { brain, seed } = await checkout(t);
  const calls = [];
  const install = (root) => {
    calls.push(root);
    return 0;
  };

  const { code, stdout } = await update(brain, { apply: true, install });

  assert.equal(code, 0);
  assert.deepEqual(calls, [brain]);
  assert.equal(git(brain, "rev-parse", "HEAD"), git(seed, "rev-parse", "HEAD"));
  assert.match(stdout, /restart.*\/mcp/iu);

  const again = await update(brain, { apply: true, install });
  assert.equal(again.code, 0);
  assert.match(again.stdout, /up to date/u);
  assert.equal(calls.length, 1);
});
