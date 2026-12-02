#!/usr/bin/env node

// SessionStart hook. Print the brain scope, the active premises, the matching flows, and the
// invalid premise files for the git repo in the session cwd. Claude Code adds the output to the session context.
// brain.config.json maps origin owners and root directories to scopes. A repo in no scope
// gets only the premises that hold in every scope and every repo. A cwd outside git prints nothing.

import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

import { screenshotDir } from "../lib/chrome.mjs";
import { baseRef, loadFlows, matchFlows, repoContext } from "../lib/flows.mjs";
import { git } from "../lib/io.mjs";
import { brainHome, brainRoot, open, selectPremises } from "../lib/premise.mjs";
import { loadConfig } from "../lib/scope.mjs";

// A repo name, a flow name, a file name, or a config value can hold a control character or a
// line separator, which would start a fake line in the context.
const unsafeChars = /[\p{Cc}\u2028\u2029]/gu;

// line returns text as one context line, with each control character and line separator cut.
function line(text) {
  return `${text.replaceAll(unsafeChars, " ")}\n`;
}

export function formatContext(ctx, premises, flows) {
  const where = ctx.scope ? `scope ${ctx.scope}` : "no scope, so only global premises apply";
  const out = [`Brain: repo ${ctx.repo}, ${where}.`];
  if (premises.length > 0) {
    out.push(
      "Apply every always and never premise. Quote each one you apply.",
      ...premises.map((p) => `- [${p.strength}] ${p.text} (${p.id}, scope ${p.scope})`),
      "Run brain premise show ID or call premise_get for the reason and the exceptions of a premise.",
    );
  }
  if (flows.length > 0) {
    out.push(
      `Flows that match this repo state: ${flows.map((f) => f.name).join(", ")}. The brain-next skill runs them.`,
    );
  }
  return out.map((text) => line(text)).join("");
}

// formatProblems names each premise file that the store skips. The agent reads only stdout,
// so this line is how the user learns that a hand edit broke a premise.
export function formatProblems(problems) {
  if (problems.length === 0) {
    return "";
  }
  const files = problems.map((p) => `${p.file} (${p.reason})`).join("; ");
  return line(
    `Premise files not applied because they are invalid: ${files}. Tell the user; brain premise check lists them.`,
  );
}

// formatBrowser names the browser server and, when dir is set, the screenshot folder of the scope.
// The take_screenshot tool keeps no file without a filePath, and it resolves a relative filePath
// against the repo, so the line asks for an absolute path.
export function formatBrowser(dir) {
  const server = "For a browser check, use the MCP server chrome-devtools, not plugin:ecc:chrome-devtools.";
  if (!dir) {
    return line(server);
  }
  return line(
    `${server} Save each screenshot with take_screenshot and an absolute filePath in ${dir}/, such as ${dir}/<slug>.png.`,
  );
}

// browserContext reads the screenshot folder from the chrome-devtools config of the home. A
// missing or broken config costs only this line, so the premises still reach the session.
export function browserContext(home, scope) {
  try {
    return formatBrowser(screenshotDir(home, scope));
  } catch (err) {
    return line(`The brain cannot read the chrome-devtools config: ${err.message}. Tell the user.`);
  }
}

// brainBehind counts the commits of the origin default branch that the brain checkout lacks, by
// the refs of the last fetch, so the hook needs no network. A git failure skips the line, because
// the premises must still reach the session.
export function brainBehind(root) {
  const base = baseRef(root);
  const count = base === "" ? 0 : Number(git(root, ["rev-list", "--count", `HEAD..${base}`]) ?? 0);
  if (count === 0) {
    return "";
  }
  return line(`The brain checkout is ${count} commits behind origin. Tell the user to run brain update --apply.`);
}

export async function premiseContext(cwd) {
  const home = brainHome();
  // Skip the PR lookup: it calls the network and the hook must stay fast.
  const ctx = repoContext(cwd, { pr: false, config: loadConfig(home) });
  if (!ctx) {
    return "";
  }
  const store = await open(home);
  const { premises: all, problems } = await store.scan();
  const premises = selectPremises(all, { repo: ctx.repo, scope: ctx.scope });
  const flows = matchFlows(await loadFlows(brainRoot(), home), ctx).slice(0, 3);
  return `${formatContext(ctx, premises, flows)}${browserContext(home, ctx.scope)}${formatProblems(problems)}${brainBehind(brainRoot())}`;
}

// pullHome starts a fast-forward pull of the home and does not wait, because the hook must not
// wait for the network. The next session reads the pulled premises. Only a fast-forward runs
// with no user to watch: a home that diverged stays as it is until brain home sync rebases it.
export function pullHome(home) {
  const child = spawn("git", ["-C", home, "pull", "--ff-only", "--quiet"], { detached: true, stdio: "ignore" });
  child.on("error", (err) => {
    process.stderr.write(`brain: pull of the home failed: ${err.message}\n`);
  });
  child.unref();
  return child;
}

// agyOutput wraps the context in the SessionStart reply that agy reads: agy adds only a
// systemMessage step to the session, not plain stdout.
export function agyOutput(text) {
  if (!text) {
    return "";
  }
  return JSON.stringify({ injectSteps: [{ systemMessage: { systemMessage: text } }] });
}

async function hookText(input) {
  // agy runs the hook in the plugin folder and names the workspace in workspacePaths.
  const cwd = input.cwd ?? input.workspacePaths?.[0] ?? process.cwd();
  try {
    return await premiseContext(cwd);
  } catch (err) {
    return line(`The brain cannot load premises: ${err.message}. Tell the user.`);
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const input = JSON.parse(readFileSync(0, "utf8") || "{}");
  pullHome(brainHome());
  // The hook hides stderr and the exit code, so stdout is the only way to reach the user.
  const text = await hookText(input);
  const agy = process.argv.slice(2).join(" ") === "--format agy";
  process.stdout.write(agy ? agyOutput(text) : text);
}
