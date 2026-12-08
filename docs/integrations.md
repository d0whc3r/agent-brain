# Tool integrations

Use the installer to connect the brain to your agent, and check its session hook and MCP connection before relying on them. This guide also covers the review Chrome profile, code intelligence, Obsidian, and the optional local model.

Run [the installation steps](getting-started.md#2-install-once) to set up or update the brain. The [catalog](catalog.md#mcp-servers) lists each MCP server and its purpose.

Contents:

- [Configuration files](#configuration-files)
- [Code intelligence](#code-intelligence)
- [Chrome profile](#chrome-profile)
- [Obsidian](#obsidian)
- [Check MCP drift](#check-mcp-drift)
- [Local decision model](#local-decision-model)

## Configuration files

| Tool | What the install provides | What to check in a new session |
| --- | --- | --- |
| Claude Code | Linked skills and agents, two MCP servers, session hook, review browser guard, and optional language servers | The session shows the brain context. `/mcp` lets you inspect or reconnect the servers. |
| Codex | Skills in `~/.agents/skills`, two MCP servers, session hook, and brain instructions when Codex setup is enabled | Trust the installed hook in `/hooks`. If configuration was skipped, check `~/.codex` and your install options. |
| OpenCode | Linked skills, subagents, and a session hook plugin | Add the two MCP entries and brain instructions in the OpenCode dotfiles. Set up language servers separately if you use them. |
| agy | A plugin with two MCP servers, the session hook, instructions, and linked skills when agy setup is enabled | `agy plugin list` should show the brain plugin. |

`brain install` registers two MCP servers with the path of `~/.local/bin/brain`: `brain-premises`, which runs `brain mcp`, and `chrome-devtools`, which runs `brain chrome-mcp`. [The snippet files](../mcp/snippets/) show the same servers for a manual setup, such as OpenCode.

The installer creates missing Claude Code and Codex configuration files. Before changing an existing file, it saves a `.brain-bak` copy. `brain uninstall --remove-backups` removes those copies. Run `brain installed` to see which configuration files, hooks, and links the installer recorded.

OpenCode reads its MCP configuration from `~/.config/opencode/opencode.json` or `.jsonc`. Use the snippet files for the command and arguments, then enter them in your OpenCode MCP configuration. Add the [brain instructions](../templates/agent-instructions.md) to `~/.config/opencode/AGENTS.md` inside the `<!-- brain:start -->` and `<!-- brain:end -->` markers.

agy reads its MCP servers from the brain plugin. `brain install` writes the plugin to `.agents/linked/agy-plugin/brain` of the brain files with the same two servers, and the install links `~/.gemini/config/plugins/brain` to it. `agy plugin validate .agents/linked/agy-plugin/brain` checks it the way agy loads it.

The installer registers the session premises hook for Claude Code, Codex, OpenCode, and agy from [hooks/catalog.json](../hooks/catalog.json). `brain.config.json` in the brain home defines the scopes. The [catalog](catalog.md#hooks-and-settings) describes the hook and the Git confirmation rules. Codex does not run a new hook until you trust it in `/hooks`.

## Code intelligence

The `brain-lsp` plugin gives Claude Code language servers for Go, TypeScript, protobuf, and Python files. The install links [plugins/brain-lsp](../plugins/brain-lsp/) into `~/.claude/skills/brain-lsp`, and Claude Code loads that folder as the plugin `brain-lsp@skills-dir`. The brain runs no code index server, because a language server gives exact answers with no index to keep up to date.

| Files | Server | Requirement |
| --- | --- | --- |
| `.go` | `gopls serve` | `gopls` on PATH: `go install golang.org/x/tools/gopls@latest` |
| `.ts`, `.tsx`, `.mts`, `.cts` | [ts-lsp.sh](../plugins/brain-lsp/scripts/ts-lsp.sh) | The `node_modules` of the project, and `typescript-language-server` on PATH, which the install adds |
| `.proto` | `buf lsp serve` | `buf` on PATH, and `buf registry login` when the module has dependencies on the Buf Schema Registry |
| `.py`, `.pyi` | `ty server` | `ty` on PATH, which the install adds with `uv tool install ty`. `ty` finds the `.venv` of the project. The uninstall keeps it |

`ts-lsp.sh` reads the TypeScript version of the project. TypeScript 7 has its own server, `tsc --lsp -stdio`, and no `tsserver.js`, so the script starts that server. Older TypeScript gets `typescript-language-server`. When it is missing, the install runs `npm install -g typescript-language-server typescript@6`. TypeScript 6 serves a folder with no TypeScript of its own, because TypeScript 7 has no `tsserver.js`. The uninstall keeps both packages. The first request after a start can come back empty while the server loads the project.

Run `claude plugin details brain-lsp@skills-dir` to see the four servers. The install warns when `gopls`, `buf`, or `uv` is missing.

OpenCode reads its language servers from dotfiles. Add this block to the OpenCode config, and replace `<brain>` with `~/.local/share/agent-brain/current`, or with the path of your checkout in a git checkout. It runs the same servers as the plugin. It turns off the built-in TypeScript server, which fails on TypeScript 7, and the built-in Python server, `pyright`:

```json
"lsp": {
  "typescript": { "disabled": true },
  "pyright": { "disabled": true },
  "ts": {
    "command": ["<brain>/plugins/brain-lsp/scripts/ts-lsp.sh"],
    "extensions": [".ts", ".tsx", ".mts", ".cts"]
  },
  "proto": {
    "command": ["buf", "lsp", "serve"],
    "extensions": [".proto"]
  },
  "ty": {
    "command": ["ty", "server"],
    "extensions": [".py", ".pyi"]
  }
}
```

The installer configures the language servers for Claude Code. For OpenCode, use the manual configuration above.

## Chrome profile

UI reviews use the user MCP server `chrome-devtools`. Its [snippet](../mcp/snippets/chrome-devtools.json) runs `brain chrome-mcp`, which starts the server of `mcp/chrome-devtools.json` in the brain home. Edit that file to change the flags of the server. The install adds it from [the template](../templates/home/mcp/chrome-devtools.json) when it is missing, and never changes it after that.

`brain chrome-mcp` fills `${SCOPE}` with the scope of the folder where the session starts, or `default` outside a scope. Each scope gets its own persistent profile for test logins, so the logins of one scope never reach another:

```text
$HOME/.local/share/agent-brain/chrome-profiles/<scope>
```

The profiles stay outside the repo and the Obsidian vault. UI reviews use them instead of the daily Chrome profile. Chrome locks a profile while it runs, so two sessions of one scope cannot open it at the same time.

For example, opening a repo in `work` uses the `work` profile. A repo in no scope uses `default`. Settings under `scopes.work` in the Chrome MCP config append arguments only for `work`. The launcher also fills `${HOME}` and `${BRAIN_HOME}` in arguments. Reconnect the MCP server to pick up a config change.

Screenshots go to `memory/sessions/screenshots/<scope>/` in the brain home, the `--filesystemRoot` folder of the config. Git ignores that folder except for its `.gitkeep` file. The session hook prints the absolute path of that folder for the scope of the repo. The agent saves each screenshot in the screenshot folder that the session context names, with `take_screenshot` and an absolute `filePath`. Without a `filePath`, the tool keeps no file, and a relative `filePath` writes into the repo.

Use the user server `chrome-devtools` for UI reviews. The `plugin:ecc:chrome-devtools` server does not have the review profile flags, so the install adds the deny rule `mcp__plugin_ecc_chrome-devtools` to `~/.claude/settings.json`.

## Obsidian

Open the brain home as an Obsidian vault. `brain home` prints its path. The CLI and `brain-premises` also work when Obsidian is closed.

Open `premises.base` in the brain home with the core Bases plugin for Active, Candidates, and Archived views. The Meaning column makes the rule polarity explicit: `always` requires the text, `never` forbids the action in the text, and a candidate does not apply. Scope and repositories stay visible. The Active view spans all scopes; it is not the rule set for a particular repo.

Use `brain-premises` for rule management. Its initialization instructions describe rule strength, scope, candidates, evidence, and the write path. Read tools carry MCP read-only hints; these hints describe behavior and do not enforce permissions. Agents add, update, and delete premises through `brain premise` or the premise MCP. Direct edits in Bases or a general Obsidian MCP bypass that validation.

Search can narrow discovery without mixing work and personal rules:

```bash
brain premise search commit --repo agent-brain --scope personal --status active
```

The equivalent MCP call is `premise_search` with `query`, `repo`, `scope`, and optional `status`. Omitting `status` searches active and candidate premises. Search matches a case-insensitive substring in the text or ID; it does not translate or perform semantic search. Load the complete applicable rules with `premise_list` before work or review, regardless of search results.

The general Obsidian MCP is optional for live vault metadata and UI commands. Follow [its setup notes](../mcp/snippets/obsidian.md) only when those capabilities are needed.

## Check MCP drift

Run `brain mcp check` after an update. The installer also runs it. It starts a fresh stdio server, compares its tool schemas with this `brain` binary, and checks that its premise list matches the shared store. It writes no premise.

If the session hook lists the right repo and scope but the agent cannot call `premise_list`, use `brain installed` to inspect the registered setup, then check the MCP connection in the agent tool. If the CLI check passes and the app still reports stale tools, reconnect the server and make a fresh call. If the premise is missing from both, check its repo, scope, and status with `brain premise list` before changing the setup.

The server version includes the release and commit. The server records the sha256 of its binary at startup. If the binary changes, an existing server rejects tool calls with a reconnect message. Reconnect `brain-premises`, or start a new app session, to load the current code and tool schemas. The check command does not restart connections that an app already holds.

Older servers have no drift guard. If `premise_list` exposes no `scope` parameter, reconnect it. Until then, use `brain premise list --repo REPO --scope SCOPE` to keep scope filtering. An empty scope (`--scope ""`) returns only global rules.

## Local decision model

The `decide` block of `brain.config.json` in the brain home turns on a local decision model in Ollama. Without the block, the brain sends no request. The model answers closed questions through `POST http://localhost:11434/v1/systemone`. This integration is experimental.

```json
"decide": { "model": "nimble-v3-16k:latest", "scopes": ["*"] }
```

`scopes` lists the brain scopes where the model runs. `"*"` runs it in every scope and in repos with no scope. Add `url` to use another server.

The model gives two hints:

- `brain next --request TEXT` prints the flow that best fits the request, from the flows that match the repo state, or `none`. The JSON output has `suggested` with the flow and its confidence. The `brain-next` skill passes the words of the user.
- `brain premise add` and `premise_add` name a premise of the same scope that may state the same rule. The CLI writes the hint to stderr. The MCP result has `repeat_of`. Run `brain premise seen` on that premise when it is a repeat.

A hint never changes the flow order, never blocks an add, and never writes a premise. When Ollama is down, the model is missing, or the answer is not a listed choice, the CLI writes `local model:` and the reason to stderr and keeps its normal output. The MCP result has `repeat_error` with the reason in place of `repeat_of`. The first request after the model unloads takes a few seconds.
