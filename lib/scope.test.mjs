import assert from "node:assert/strict";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { loadConfig, parseOrigin, resolveRepo } from "./scope.mjs";

test("TestParseOrigin", () => {
  assert.deepEqual(parseOrigin("git@github.com:org-a/repo-a.git"), { owner: "org-a", repo: "repo-a" });
  assert.deepEqual(parseOrigin("ssh://git@github.com/org-b/repo-b.git"), { owner: "org-b", repo: "repo-b" });
  assert.deepEqual(parseOrigin("https://github.com/org-c/repo-c"), { owner: "org-c", repo: "repo-c" });
  assert.deepEqual(parseOrigin(""), { owner: "", repo: "" });
});

const origin = (url) => () => url;

test("TestResolveRepo", () => {
  const config = { scopes: { work: { owners: ["org-a"], roots: ["/w"] }, home: { owners: ["me"], roots: [] } } };
  assert.deepEqual(resolveRepo("/x/repo-a-copy", config, origin("git@github.com:org-a/repo-a.git")), {
    repo: "repo-a",
    owner: "org-a",
    scope: "work",
  });
  assert.deepEqual(resolveRepo("/x/tool", config, origin("git@github-private.com:me/tool.git")), {
    repo: "tool",
    owner: "me",
    scope: "home",
  });
  assert.deepEqual(resolveRepo("/w/local-only", config, origin("")), { repo: "local-only", owner: "", scope: "work" });
  assert.deepEqual(resolveRepo("/x/clone", config, origin("https://github.com/stranger/clone")), {
    repo: "clone",
    owner: "stranger",
    scope: "",
  });
  assert.deepEqual(resolveRepo("/w/clone", config, origin("https://github.com/stranger/clone")), {
    repo: "clone",
    owner: "stranger",
    scope: "",
  });
  const dotted = { scopes: { work: { owners: [], roots: ["/w"] } } };
  assert.equal(resolveRepo("/w/..cache/repo", dotted, origin("")).scope, "work");
  assert.equal(resolveRepo("/x/repo", dotted, origin("")).scope, "");
});

test("TestLoadConfigRejectsBadScopeKey", async (t) => {
  const home = await mkdtemp(join(tmpdir(), "brain-scope-"));
  t.after(() => rm(home, { recursive: true, force: true }));
  await writeFile(join(home, "brain.config.json"), JSON.stringify({ scopes: { "work\nInjected": {} } }));
  assert.throws(() => loadConfig(home), /brain\.config\.json: scope "work\\nInjected" is not an id/u);
});
