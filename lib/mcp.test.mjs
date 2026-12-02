import assert from "node:assert/strict";
import { once } from "node:events";
import { appendFile, mkdir, mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import { Client } from "@modelcontextprotocol/client";
import { InMemoryTransport } from "@modelcontextprotocol/server";

import { createPremiseServer, mcpFiles } from "./mcp.mjs";

async function callPremiseTool(name, args) {
  const server = createPremiseServer();
  const client = new Client({ name: "test", version: "v0.0.1" });
  const [clientTransport, serverTransport] = InMemoryTransport.createLinkedPair();
  await Promise.all([client.connect(clientTransport), server.connect(serverTransport)]);
  try {
    const result = await client.callTool({ name, arguments: args });
    const block = result.content?.[0];
    const text = block && block.type === "text" ? block.text : "";
    return { isError: result.isError === true, text };
  } finally {
    await Promise.all([client.close(), server.close()]);
  }
}

// A failed call returns a tool error, so the model can read the message and correct the call.
async function assertToolError(call, pattern) {
  const res = await call;
  assert.equal(res.isError, true, res.text);
  assert.match(res.text, pattern);
}

test("TestMCPAddAndList", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "brain-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const previous = process.env.BRAIN_HOME;
  process.env.BRAIN_HOME = root;
  t.after(() => {
    if (previous === undefined) {
      delete process.env.BRAIN_HOME;
      return;
    }
    process.env.BRAIN_HOME = previous;
  });

  await assertToolError(
    callPremiseTool("premise_add", { text: "Rule without a repo", strength: "always", scope: "*" }),
    /repos/u,
  );

  const addRes = await callPremiseTool("premise_add", {
    text: "New RPC lands in service-a",
    strength: "always",
    scope: "*",
    repos: ["repo-a"],
  });
  assert.equal(addRes.isError, false, addRes.text);

  await assertToolError(callPremiseTool("premise_update", { id: "new-rpc-lands-in-service-a", repos: [] }), /repos/u);

  const listRes = await callPremiseTool("premise_list", {});
  assert.equal(listRes.isError, false, listRes.text);

  const items = JSON.parse(listRes.text);
  assert.equal(items.length, 1);
  const got = items[0];
  assert.equal(got.id, "new-rpc-lands-in-service-a");
  assert.equal(got.text, "New RPC lands in service-a");
  assert.equal(got.strength, "always");
  assert.equal(got.status, "active");
  assert.deepEqual(got.repos, ["repo-a"]);
});

test("TestMCPCandidate", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "brain-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const previous = process.env.BRAIN_HOME;
  process.env.BRAIN_HOME = root;
  t.after(() => {
    if (previous === undefined) {
      delete process.env.BRAIN_HOME;
      return;
    }
    process.env.BRAIN_HOME = previous;
  });

  await callPremiseTool("premise_add", {
    id: "maybe",
    text: "Maybe rule",
    strength: "never",
    scope: "*",
    repos: ["*"],
    status: "candidate",
  });
  assert.deepEqual(JSON.parse((await callPremiseTool("premise_list", {})).text), []);
  const seen = await callPremiseTool("premise_seen", {
    id: "maybe",
    repo: "repo-a",
    origin: "defect",
    date: "2026-10-24",
  });
  assert.equal(seen.isError, false, seen.text);
  const [got] = JSON.parse((await callPremiseTool("premise_list", { status: "candidate" })).text);
  assert.deepEqual(got.seen, ["2026-10-24 repo-a defect"]);
  await callPremiseTool("premise_update", { id: "maybe", status: "active" });
  assert.equal(JSON.parse((await callPremiseTool("premise_list", {})).text).length, 1);
});

test("TestMCPRejectsUnknownScope", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "brain-mcp-scope-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const previous = process.env.BRAIN_HOME;
  process.env.BRAIN_HOME = root;
  t.after(() => {
    if (previous === undefined) {
      delete process.env.BRAIN_HOME;
      return;
    }
    process.env.BRAIN_HOME = previous;
  });
  await writeFile(join(root, "brain.config.json"), JSON.stringify({ scopes: { personal: {} } }));
  const rule = { id: "scoped", text: "Scoped rule", strength: "always", scope: "unknown", repos: ["repo-a"] };
  await assertToolError(callPremiseTool("premise_add", rule), /scope/u);
  await callPremiseTool("premise_add", { ...rule, scope: "personal" });
  await assertToolError(callPremiseTool("premise_update", { id: rule.id, scope: "unknown" }), /scope/u);
  const got = JSON.parse((await callPremiseTool("premise_get", { id: rule.id })).text);
  assert.equal(got.scope, "personal");
});

test("TestMCPChecksAdvertisedInputs", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "brain-mcp-inputs-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const previous = process.env.BRAIN_HOME;
  process.env.BRAIN_HOME = root;
  t.after(() => {
    if (previous === undefined) {
      delete process.env.BRAIN_HOME;
      return;
    }
    process.env.BRAIN_HOME = previous;
  });
  await assertToolError(callPremiseTool("premise_list", { status: "dropped" }), /status/u);
  await assertToolError(callPremiseTool("premise_list", { scop: "personal" }), /scop|additional/u);
  await callPremiseTool("premise_add", { id: "rule", text: "Rule", strength: "always", scope: "*", repos: ["*"] });
  await assertToolError(callPremiseTool("premise_seen", { id: "rule", origin: "correction" }), /repo/u);
  const got = JSON.parse((await callPremiseTool("premise_get", { id: "rule" })).text);
  assert.deepEqual(got.seen, []);
});

test("TestMCPGetReturnsBody", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "brain-mcp-body-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const previous = process.env.BRAIN_HOME;
  process.env.BRAIN_HOME = root;
  t.after(() => {
    if (previous === undefined) {
      delete process.env.BRAIN_HOME;
      return;
    }
    process.env.BRAIN_HOME = previous;
  });
  await callPremiseTool("premise_add", { id: "rule", text: "Rule", strength: "always", scope: "*", repos: ["*"] });
  await appendFile(join(root, "memory", "premises", "rule.md"), "\nWhy: a reason.\n\nSkip generated files.\n");
  const got = JSON.parse((await callPremiseTool("premise_get", { id: "rule" })).text);
  assert.equal(got.body, "Why: a reason.\n\nSkip generated files.");
  const [listed] = JSON.parse((await callPremiseTool("premise_list", {})).text);
  assert.equal(Object.hasOwn(listed, "body"), false);
});

test("TestMCPAddReportsModelFailure", async (t) => {
  const model = createServer((req, res) => {
    req.resume();
    res.statusCode = 500;
    res.end(JSON.stringify({ error: "model not found" }));
  });
  model.listen(0, "127.0.0.1");
  await once(model, "listening");
  t.after(() => model.close());
  const root = await mkdtemp(join(tmpdir(), "brain-mcp-model-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const previous = process.env.BRAIN_HOME;
  process.env.BRAIN_HOME = root;
  t.after(() => {
    if (previous === undefined) {
      delete process.env.BRAIN_HOME;
      return;
    }
    process.env.BRAIN_HOME = previous;
  });
  const url = `http://127.0.0.1:${model.address().port}/v1/systemone`;
  await writeFile(join(root, "brain.config.json"), JSON.stringify({ decide: { model: "test-model", url } }));
  const rule = { strength: "always", scope: "*", repos: ["*"] };
  await callPremiseTool("premise_add", { ...rule, id: "first", text: "First rule" });

  const res = await callPremiseTool("premise_add", { ...rule, id: "second", text: "Second rule" });
  assert.equal(res.isError, false, res.text);
  const got = JSON.parse(res.text);
  assert.equal(got.id, "second");
  assert.equal(got.repeat_error, "model not found");
  assert.equal(JSON.parse((await callPremiseTool("premise_list", {})).text).length, 2);
});

// useHome points BRAIN_HOME at a new temp dir until the test ends.
async function useHome(t) {
  const root = await mkdtemp(join(tmpdir(), "brain-mcp-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const previous = process.env.BRAIN_HOME;
  process.env.BRAIN_HOME = root;
  t.after(() => {
    if (previous === undefined) {
      delete process.env.BRAIN_HOME;
      return;
    }
    process.env.BRAIN_HOME = previous;
  });
  return root;
}

test("TestMCPDeleteRemovesUnparsableNote", async (t) => {
  const root = await useHome(t);
  await mkdir(join(root, "memory", "premises"), { recursive: true });
  await writeFile(join(root, "memory", "premises", "broken.md"), "---\nid: [broken\n---\nBody.\n");
  const res = await callPremiseTool("premise_delete", { id: "broken" });
  assert.equal(res.isError, false, res.text);
  assert.match(res.text, /raw note/u);
  assert.deepEqual(await readdir(join(root, "memory", "premises")), []);
  assert.deepEqual(await readdir(join(root, "memory", "dropped")), ["broken.md"]);

  await callPremiseTool("premise_add", { id: "rule", text: "Rule", strength: "always", scope: "*", repos: ["*"] });
  const got = JSON.parse((await callPremiseTool("premise_delete", { id: "rule" })).text);
  assert.equal(got.id, "rule");
  assert.equal(got.text, "Rule");
  assert.equal(got.status, "dropped");
});

test("TestMCPSeenUsesLocalDate", async (t) => {
  await useHome(t);
  const tz = process.env.TZ;
  t.after(() => {
    if (tz === undefined) {
      delete process.env.TZ;
      return;
    }
    process.env.TZ = tz;
  });
  await callPremiseTool("premise_add", { id: "rule", text: "Rule", strength: "always", scope: "*", repos: ["*"] });
  process.env.TZ = "America/Los_Angeles";
  // 03:00 UTC on 2026-12-02 is still 2026-12-01 in Los Angeles.
  t.mock.timers.enable({ apis: ["Date"], now: Date.parse("2026-12-02T03:00:00Z") });
  const res = await callPremiseTool("premise_seen", { id: "rule", repo: "repo-a", origin: "correction" });
  assert.equal(res.isError, false, res.text);
  assert.deepEqual(JSON.parse(res.text).seen, ["2026-12-01 repo-a correction"]);
});

// Each module that mcp.mjs loads must change the version, so each relative import of a hashed lib
// module must be hashed too. bin/brain.mjs is hashed as a file, and its imports serve the CLI.
test("TestMCPVersionCoversImports", async () => {
  const files = mcpFiles().map((url) => url.href);
  assert.ok(
    files.some((href) => href.endsWith("/lib/frontmatter.mjs")),
    files.join("\n"),
  );
  for (const href of files.filter((h) => h.includes("/lib/"))) {
    const text = await readFile(new URL(href), "utf8");
    for (const [, spec] of text.matchAll(/^import [^;]*?from "(\.{1,2}\/[^"]+)";/gmu)) {
      assert.ok(files.includes(new URL(spec, href).href), `${href} imports ${spec}`);
    }
  }
});
