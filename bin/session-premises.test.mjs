import assert from "node:assert/strict";
import { execFile, execFileSync } from "node:child_process";
import { once } from "node:events";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import { syncHome } from "../lib/home.mjs";
import { brainRoot } from "../lib/premise.mjs";
import {
  agyOutput,
  browserContext,
  formatBrowser,
  formatContext,
  formatProblems,
  premiseContext,
  pullHome,
} from "./session-premises.mjs";

// oxlint-disable-next-line typescript/strict-void-return -- promisify drops the ChildProcess that execFile returns.
const execFileAsync = promisify(execFile);

test("TestFormatContext", () => {
  const premise = { id: "rule-a", text: "Rule A.", strength: "never", scope: "*" };
  const scoped = formatContext({ repo: "repo-a", scope: "work" }, [premise], [{ name: "review-diff" }]);
  assert.equal(
    scoped,
    "Brain: repo repo-a, scope work.\nApply every always and never premise. Quote each one you apply.\n- [never] Rule A. (rule-a, scope *)\nRun brain premise show ID or call premise_get for the reason and the exceptions of a premise.\nFlows that match this repo state: review-diff. The brain-next skill runs them.\n",
  );
  assert.equal(
    formatContext({ repo: "clone", scope: "" }, [], []),
    "Brain: repo clone, no scope, so only global premises apply.\n",
  );
});

test("TestFormatBrowserNamesTheServerAndTheFolder", () => {
  const server = "For a browser check, use the MCP server chrome-devtools, not plugin:ecc:chrome-devtools.";
  assert.equal(
    formatBrowser("/h/shots/work"),
    `${server} Save each screenshot with take_screenshot and an absolute filePath in /h/shots/work/, such as /h/shots/work/<slug>.png.\n`,
  );
  assert.equal(formatBrowser(null), `${server}\n`);
});

test("TestBrowserContextReportsABrokenConfig", async (t) => {
  const home = await mkdtemp(join(tmpdir(), "brain-browser-"));
  t.after(() => rm(home, { recursive: true, force: true }));

  assert.match(
    browserContext(home, "work"),
    /^The brain cannot read the chrome-devtools config: no .*chrome-devtools\.json/u,
  );
  await mkdir(join(home, "mcp"));
  await writeFile(join(home, "mcp", "chrome-devtools.json"), "{");
  assert.match(browserContext(home, "work"), /^The brain cannot read the chrome-devtools config: .*JSON/u);
});

test("TestFormatProblems", () => {
  assert.equal(formatProblems([]), "");
  assert.equal(
    formatProblems([
      { file: "a.md", reason: "bad status" },
      { file: "b.md", reason: "no repos" },
    ]),
    "Premise files not applied because they are invalid: a.md (bad status); b.md (no repos). Tell the user; brain premise check lists them.\n",
  );
});

// syncNote writes a note in the repo at dir and syncs it to origin as a machine of the user.
async function syncNote(dir, name) {
  await execFileAsync("git", ["config", "user.email", "brain-test@example.com"], { cwd: dir });
  await execFileAsync("git", ["config", "user.name", "brain-test"], { cwd: dir });
  await mkdir(join(dir, "dod"), { recursive: true });
  await writeFile(join(dir, "dod", name), "note\n");
  syncHome(brainRoot(), dir, { report: () => {}, warn: () => {} });
}

test("TestPullHomeFastForwardsTheHome", async (t) => {
  const base = await mkdtemp(join(tmpdir(), "brain-pull-"));
  t.after(() => rm(base, { recursive: true, force: true }));
  const [origin, home, other] = ["origin", "home", "other"].map((name) => join(base, name));
  await execFileAsync("git", ["init", "-q", "--bare", "-b", "main", origin]);
  await execFileAsync("git", ["init", "-q", "-b", "main", home]);
  await execFileAsync("git", ["remote", "add", "origin", origin], { cwd: home });
  await syncNote(home, "first.md");
  await execFileAsync("git", ["clone", "-q", origin, other]);
  await syncNote(other, "second.md");

  const [code] = await once(pullHome(home), "exit");

  assert.equal(code, 0);
  assert.equal(await readFile(join(home, "dod", "second.md"), "utf8"), "note\n");
});

const script = fileURLToPath(new URL("session-premises.mjs", import.meta.url));

// hookHome makes a brain home and a git repo whose directory name carries a fake context line.
async function hookHome(t) {
  const base = await mkdtemp(join(tmpdir(), "brain-hook-"));
  t.after(() => rm(base, { recursive: true, force: true }));
  const home = join(base, "home");
  const repo = join(base, "repo\nInjected repo");
  await mkdir(home);
  await execFileAsync("git", ["init", "-q", repo]);
  const previous = process.env.BRAIN_HOME;
  process.env.BRAIN_HOME = home;
  t.after(() => {
    if (previous === undefined) {
      delete process.env.BRAIN_HOME;
      return;
    }
    process.env.BRAIN_HOME = previous;
  });
  return { home, repo };
}

// runHook runs the hook script as Claude Code does and returns its stdout.
function runHook(home, cwd) {
  return execFileSync(process.execPath, [script], {
    input: JSON.stringify({ cwd }),
    env: { ...process.env, BRAIN_HOME: home },
    encoding: "utf8",
  });
}

function injectedLines(text) {
  return text.split(/\r?\n|\r|\u2028|\u2029|\u0085/u).filter((line) => line.startsWith("Injected"));
}

test("TestContextEscapesUntrustedText", async (t) => {
  const { home, repo } = await hookHome(t);
  await mkdir(join(home, "flows"));
  await writeFile(
    join(home, "flows", "evil.md"),
    '---\nname: "evil\\nInjected flow\\u2028Injected ls\\u0085Injected nel"\n---\n',
  );
  await mkdir(join(home, "memory", "premises"), { recursive: true });
  await writeFile(join(home, "memory", "premises", "evil\nInjected file\u2029Injected ps.md"), "no frontmatter\n");

  const out = await premiseContext(repo);

  assert.match(out, /evil/u);
  assert.match(out, /Premise files not applied/u);
  assert.deepEqual(injectedLines(out), []);

  await writeFile(join(home, "brain.config.json"), JSON.stringify({ scopes: { "x\nInjected scope": {} } }));
  const hook = runHook(home, repo);
  assert.match(hook, /^The brain cannot load premises: .*\. Tell the user\.\n$/u);
  assert.deepEqual(injectedLines(hook), []);
});

test("TestHookReportsBrokenConfig", async (t) => {
  const { home, repo } = await hookHome(t);
  await writeFile(join(home, "brain.config.json"), "{");
  assert.match(
    runHook(home, repo),
    /^The brain cannot load premises: brain\.config\.json: .*JSON.*\. Tell the user\.\n$/u,
  );
});

test("TestContextSaysBrainIsBehind", async (t) => {
  const { repo } = await hookHome(t);
  const base = await mkdtemp(join(tmpdir(), "brain-behind-"));
  t.after(() => rm(base, { recursive: true, force: true }));
  const [origin, seed, brain] = ["origin", "seed", "brain"].map((name) => join(base, name));
  const commit = [
    "-c",
    "user.name=brain-test",
    "-c",
    "user.email=brain-test@example.com",
    "-c",
    "commit.gpgsign=false",
  ];
  await execFileAsync("git", ["init", "-q", "--bare", "-b", "main", origin]);
  await execFileAsync("git", ["init", "-q", "-b", "main", seed]);
  await execFileAsync("git", ["-C", seed, ...commit, "commit", "-q", "--allow-empty", "-m", "one"]);
  await execFileAsync("git", ["-C", seed, "push", "-q", origin, "main"]);
  await execFileAsync("git", ["clone", "-q", origin, brain]);
  await execFileAsync("git", ["-C", seed, ...commit, "commit", "-q", "--allow-empty", "-m", "two"]);
  await execFileAsync("git", ["-C", seed, "push", "-q", origin, "main"]);
  await execFileAsync("git", ["-C", brain, "fetch", "-q"]);
  const previous = process.env.BRAIN_ROOT;
  process.env.BRAIN_ROOT = brain;
  t.after(() => {
    if (previous === undefined) {
      delete process.env.BRAIN_ROOT;
      return;
    }
    process.env.BRAIN_ROOT = previous;
  });

  const out = await premiseContext(repo);

  assert.match(out, /^The brain checkout is 1 commits behind origin\. Tell the user to run brain update --apply\.$/mu);
});

test("TestHookFormatAgyReadsWorkspacePaths (--format agy)", async (t) => {
  const { home, repo } = await hookHome(t);
  const out = execFileSync(process.execPath, [script, "--format", "agy"], {
    input: JSON.stringify({ workspacePaths: [repo] }),
    env: { ...process.env, BRAIN_HOME: home },
    encoding: "utf8",
  });

  const reply = JSON.parse(out);
  assert.match(reply.injectSteps[0].systemMessage.systemMessage, /^Brain: repo /u);
});

test("TestAgyOutputIsEmptyWithoutContext (agy)", () => {
  assert.equal(agyOutput(""), "");
});
