// The agy plugin of the brain: the MCP servers, the session premises hook, the brain
// instructions as a rule, and links to the skills. install.sh links
// ~/.gemini/config/plugins/brain to it. agy runs the hook in the plugin folder, so each path is
// absolute.

import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";

import { fillCommand, loadCatalog } from "../hooks/install.mjs";

// agyFiles returns the JSON files of the plugin by name. servers holds [name, snippet] pairs.
export function agyFiles(root, servers) {
  const { version } = JSON.parse(readFileSync(join(root, "package.json"), "utf8"));
  // agy takes command, args, and env. The type field of the Claude snippet is not part of it.
  const mcpServers = Object.fromEntries(servers.map(([name, { type: _type, ...server }]) => [name, server]));
  const hook = loadCatalog(root).find((entry) => entry.tool === "agy");
  const handler = { type: "command", command: fillCommand(hook.command, root), timeout: hook.timeout };
  return {
    "plugin.json": { name: "brain", version },
    "mcp_config.json": { mcpServers },
    "hooks.json": { brain: { [hook.event]: [handler] } },
  };
}

// writeAgyPlugin rebuilds the plugin in .agents/linked/agy-plugin/brain and prints its path.
export async function writeAgyPlugin(root, servers) {
  const out = join(root, ".agents", "linked", "agy-plugin", "brain");
  rmSync(out, { recursive: true, force: true });
  mkdirSync(join(out, "rules"), { recursive: true });
  for (const [name, value] of Object.entries(agyFiles(root, servers))) {
    writeFileSync(join(out, name), `${JSON.stringify(value, null, 2)}\n`);
  }
  writeFileSync(join(out, "rules", "AGENTS.md"), readFileSync(join(root, "templates", "agent-instructions.md")));
  // lib/premise.mjs needs the yaml package, which a dry run before pnpm install lacks.
  const { brainHome } = await import("../lib/premise.mjs");
  const { linkSkills } = await import("../lib/skills.mjs");
  await linkSkills(root, [join(out, "skills")], { apply: true, home: brainHome() });
  process.stdout.write(`${out}\n`);
  return 0;
}
