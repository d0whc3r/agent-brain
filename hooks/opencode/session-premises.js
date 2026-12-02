// OpenCode has no SessionStart event. This plugin adds the same text before each model call.
// realpath finds the brain root when install links this file into the plugin folder. Install
// links the brain command to brain in that root. BRAIN_BIN overrides the command.
import { spawn } from "node:child_process";
import { realpathSync } from "node:fs";
import { stat } from "node:fs/promises";
import { homedir } from "node:os";
import { dirname, join } from "node:path";

const here = dirname(realpathSync(import.meta.filename));
const brainBin = process.env.BRAIN_BIN || join(here, "..", "..", "brain");

function brainHome() {
  return process.env.BRAIN_HOME || join(homedir(), ".local", "share", "agent-brain", "home");
}

const cache = new Map();

// runPremises feeds the session directory to brain hook session-start. A non-zero exit rejects
// with the stderr of the command.
function runPremises(cwd) {
  return new Promise((resolve, reject) => {
    const child = spawn(brainBin, ["hook", "session-start"], { stdio: ["pipe", "pipe", "pipe"] });
    let out = "";
    let stderr = "";
    const timer = setTimeout(() => {
      child.kill();
      reject(new Error("session-premises timed out"));
    }, 8000);
    child.stdout.on("data", (chunk) => {
      out += chunk;
    });
    child.stderr.on("data", (chunk) => {
      stderr += chunk;
    });
    child.on("error", (err) => {
      clearTimeout(timer);
      reject(err instanceof Error ? err : new Error(String(err)));
    });
    child.on("close", (code) => {
      clearTimeout(timer);
      if (code === 0) {
        resolve(out);
      } else {
        reject(new Error(`session-premises exited ${code}: ${stderr.trim()}`));
      }
    });
    child.stdin.end(JSON.stringify({ cwd }));
  });
}

// markerTime returns the mtime of path, or 0 when path does not exist. Any other error throws.
export async function markerTime(path) {
  try {
    return (await stat(path)).mtimeMs;
  } catch (err) {
    if (err.code === "ENOENT") {
      return 0;
    }
    throw err;
  }
}

// loadPremiseText caches one directory until the premise folder changes. A failure caches no
// text, so the command runs again only after the premise folder changes.
export async function loadPremiseText(cwd, run = runPremises) {
  const mtime = await markerTime(join(brainHome(), "memory", "premises"));
  const hit = cache.get(cwd);
  if (hit && hit.mtime === mtime) {
    return hit.text;
  }
  let text = "";
  try {
    text = await run(cwd);
  } finally {
    cache.set(cwd, { mtime, text });
  }
  return text;
}

// attach registers the context hook. A failure leaves the model call alone.
export async function attach(ctx, load = loadPremiseText) {
  await ctx.session.hook("context", async (event) => {
    try {
      const session = await ctx.session.get({ sessionID: event.sessionID });
      const cwd = session?.location?.directory;
      if (!cwd) {
        return;
      }
      const text = await load(cwd);
      if (!text) {
        return;
      }
      if (!Array.isArray(event.system)) {
        event.system = [];
      }
      event.system.push({ type: "text", text });
    } catch (err) {
      // Fail open. A premise lookup must not stop the turn.
      console.error("brain session-premises:", err);
    }
  });
}

export default {
  id: "brain.session-premises",
  setup(ctx) {
    return attach(ctx, loadPremiseText);
  },
};
