import { spawnSync } from "node:child_process";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

import { baseRef, behindAhead, isDefaultBranch } from "./flows.mjs";
import { flags, gitOrThrow, UsageError } from "./io.mjs";
import { mcpVersion } from "./mcp.mjs";
import { brainRoot } from "./premise.mjs";

const fetchTimeoutMs = 60_000;

export function cmdUpdate(args, stdout, stderr) {
  const f = flags(args, { apply: "boolean" });
  if (f.pos.length > 0) {
    throw new UsageError();
  }
  return updateBrain(brainRoot(), { apply: f.apply }, { stdout, stderr });
}

// runInstall runs the install script of the checkout with the streams of this process.
function runInstall(root) {
  return spawnSync("bash", ["scripts/install.sh"], { cwd: root, stdio: "inherit" }).status ?? 1;
}

// updateBrain fetches origin and reports how the checkout at root stands against the default
// branch. With opts.apply it fast-forwards the checkout and runs opts.install, the install script
// by default, which returns an exit code.
export function updateBrain(root, opts, { stdout, stderr }) {
  try {
    gitOrThrow(root, ["fetch", "-q", "origin"], fetchTimeoutMs);
  } catch (err) {
    stderr.write(`brain update: git fetch failed: ${err.message}\n`);
    return 1;
  }
  const state = readState(root);
  if (!opts.apply) {
    return report(state, stdout);
  }
  const refusal = refuseReason(root, state);
  if (refusal) {
    stderr.write(`brain update: ${refusal}\n`);
    return 1;
  }
  if (state.behind === 0) {
    stdout.write(`up to date with ${state.base}\n`);
    return 0;
  }
  return pullAndInstall(root, opts.install ?? runInstall, { stdout, stderr });
}

function readState(root) {
  const base = baseRef(root);
  if (base === "") {
    throw new Error(`brain update: ${root} has no origin default branch`);
  }
  return {
    base,
    branch: gitOrThrow(root, ["branch", "--show-current"]).trim(),
    dirty: gitOrThrow(root, ["status", "--porcelain"]).trim() !== "",
    ...behindAhead(root, base),
  };
}

function report(s, stdout) {
  const tree = s.dirty ? "dirty" : "clean";
  stdout.write(`branch ${s.branch || "detached"}, default ${s.base}, behind ${s.behind}, ahead ${s.ahead}, ${tree}\n`);
  if (s.behind > 0) {
    stdout.write("run brain update --apply\n");
  }
  return 0;
}

function refuseReason(root, s) {
  if (s.dirty) {
    return "the work tree has changes. Commit or remove them first.";
  }
  if (!isDefaultBranch(root, s.branch)) {
    return `branch ${s.branch || "detached"} is not the default branch ${s.base}. Switch to it first.`;
  }
  if (s.ahead > 0 && s.behind > 0) {
    return `the branch diverged from ${s.base}: ahead ${s.ahead}, behind ${s.behind}. Rebase or reset it first.`;
  }
  return "";
}

function pullAndInstall(root, install, { stdout, stderr }) {
  const url = pathToFileURL(join(root, "/")).href;
  const before = mcpVersion(url);
  gitOrThrow(root, ["pull", "-q", "--ff-only"], fetchTimeoutMs);
  const after = mcpVersion(url);
  const code = install(root);
  if (code !== 0) {
    stderr.write(`brain update: the install failed with exit ${code}\n`);
    return code;
  }
  if (before !== after) {
    stdout.write("The MCP server code changed. Restart the running MCP servers: run /mcp in Claude Code.\n");
  }
  return 0;
}
