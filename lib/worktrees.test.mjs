import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { formatWorktree, listWorktrees, parseWorktrees } from "./worktrees.mjs";

test("TestParseWorktrees", () => {
  const text =
    "worktree /r\nHEAD aaa\nbranch refs/heads/main\n\nworktree /r-a\nHEAD bbb\ndetached\nlocked\n\nworktree /gone\nHEAD ccc\nbranch refs/heads/x\nprunable gitdir file points to non-existent location\n";
  assert.deepEqual(
    parseWorktrees(text).map((w) => [w.path, w.branch, w.detached, w.locked, w.prunable]),
    [
      ["/r", "main", false, false, false],
      ["/r-a", "", true, true, false],
      ["/gone", "x", false, false, true],
    ],
  );
});

const git = (cwd, ...args) => execFileSync("git", ["-C", cwd, ...args], { stdio: "ignore" });

test("TestListWorktreesFindsStackAndState", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "brain-wt-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const dir = join(root, "repo");
  execFileSync("git", ["init", "-q", "-b", "main", dir]);
  git(dir, "config", "user.name", "t");
  git(dir, "config", "user.email", "t@t");
  await writeFile(join(dir, "a.txt"), "a\n");
  git(dir, "add", "a.txt");
  git(dir, "commit", "-qm", "seed");
  git(dir, "update-ref", "refs/remotes/origin/main", "HEAD");

  const one = join(root, "repo-one");
  const two = join(root, "repo-two");
  const idle = join(root, "repo-idle");
  git(dir, "worktree", "add", "-q", "-b", "split/1-model", one, "origin/main");
  await writeFile(join(one, "b.txt"), "b\n");
  git(one, "add", "b.txt");
  git(one, "commit", "-qm", "model");
  git(dir, "worktree", "add", "-q", "-b", "split/2-api", two, "split/1-model");
  await writeFile(join(two, "c.txt"), "c\n");
  git(two, "add", "c.txt");
  git(two, "commit", "-qm", "api");
  await writeFile(join(two, "d.txt"), "d\n");
  git(dir, "worktree", "add", "-q", "-b", "split/3-idle", idle, "origin/main");

  const list = listWorktrees(two);
  const byBranch = Object.fromEntries(list.map((w) => [w.branch, w]));
  assert.equal(byBranch.main.state, "main");
  assert.equal(byBranch["split/1-model"].parent, "origin/main");
  assert.equal(byBranch["split/2-api"].parent, "split/1-model");
  assert.equal(byBranch["split/2-api"].ahead, 2);
  assert.equal(byBranch["split/2-api"].changed, 1);
  assert.equal(byBranch["split/2-api"].current, true);
  assert.equal(byBranch["split/1-model"].current, false);
  assert.equal(byBranch["split/3-idle"].state, "merged");
  assert.equal(listWorktrees(root), null);
});

async function seedRepo(root, branch) {
  const dir = join(root, "repo");
  execFileSync("git", ["init", "-q", "-b", branch, dir]);
  git(dir, "config", "user.name", "t");
  git(dir, "config", "user.email", "t@t");
  await writeFile(join(dir, "a.txt"), "a\n");
  git(dir, "add", "a.txt");
  git(dir, "commit", "-qm", "seed");
  return dir;
}

test("TestListWorktreesWithoutOriginIsNotMerged", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "brain-wt-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const dir = await seedRepo(root, "main");
  const work = join(root, "repo-work");
  git(dir, "worktree", "add", "-q", "-b", "feat/x", work);
  await writeFile(join(work, "b.txt"), "b\n");
  git(work, "add", "b.txt");
  git(work, "commit", "-qm", "unpushed");
  const byBranch = Object.fromEntries(listWorktrees(dir).map((w) => [w.branch, w]));
  assert.equal(byBranch["feat/x"].state, "active");
});

test("TestListWorktreesFollowsOriginHead", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "brain-wt-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const dir = await seedRepo(root, "dev");
  git(dir, "update-ref", "refs/remotes/origin/dev", "HEAD");
  git(dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/dev");
  const work = join(root, "repo-main");
  git(dir, "worktree", "add", "-q", "-b", "main", work);
  await writeFile(join(work, "b.txt"), "b\n");
  git(work, "add", "b.txt");
  git(work, "commit", "-qm", "feature on a branch named main");
  const byBranch = Object.fromEntries(listWorktrees(dir).map((w) => [w.branch, w]));
  assert.equal(byBranch.dev.state, "main");
  assert.equal(byBranch.main.state, "active");
  assert.equal(byBranch.main.ahead, 1);
});

test("TestListWorktreesWithoutOriginShowsParent", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "brain-wt-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const dir = await seedRepo(root, "main");
  const a2 = join(root, "repo-a2");
  const b2 = join(root, "repo-b2");
  git(dir, "worktree", "add", "-q", "-b", "a2", a2);
  await writeFile(join(a2, "b.txt"), "b\n");
  git(a2, "add", "b.txt");
  git(a2, "commit", "-qm", "a2");
  git(dir, "worktree", "add", "-q", "-b", "b2", b2, "a2");
  await writeFile(join(b2, "c.txt"), "c\n");
  git(b2, "add", "c.txt");
  git(b2, "commit", "-qm", "b2");
  // From a2, HEAD is a2, so a count from HEAD gives a2 no depth.
  const byBranch = Object.fromEntries(listWorktrees(a2).map((w) => [w.branch, w]));
  assert.equal(byBranch.b2.parent, "a2");
  assert.equal(byBranch.a2.parent, "");
  assert.match(formatWorktree(byBranch.a2), /\tparent -\t/u);
});
