# Agent brain

A personal store of review rules and workflows for Claude Code, Codex, OpenCode, and agy (Antigravity CLI). Scopes keep work and personal practices apart. The repo holds the code, and your rules live in your own brain home, so an update never touches them.

Premises are rules. Skills are workflows. Engram is the session log.

Contents:

- [Requirements](#requirements)
- [Install](#install)
- [Use](#use)
- [Your brain home](#your-brain-home)
- [Update](#update)
- [Remove](#remove)
- [Documentation](#documentation)

## Requirements

- git.
- Node, for `npx`. The Chrome MCP server and the third-party skills run through `npx`.
- Claude Code, Codex, OpenCode, or agy.
- Optional, for the `brain-lsp` language servers: `gopls` for Go, `buf` for protobuf, and `uv`, which the install uses to add `ty` for Python.

## Install

Run the installer. It downloads the `brain` binary for your system, checks its sha256, asks where to put your brain home and which tools to set up, and can show a dry run first:

```bash
curl -fsSL https://d0whc3r.github.io/agent-brain/install.sh | bash
```

Add `-s -- --yes` after `bash` to take every default with no question.

The installer unpacks the release to `~/.local/share/agent-brain/releases/<version>`, links `~/.local/share/agent-brain/current` to that release, links `~/.local/bin/brain` to `~/.local/share/agent-brain/current/brain`, and runs `brain install` with your answers. Run `brain install` again at any time. It changes only what differs from the last run.

[Getting started](docs/getting-started.md#2-install-once) lists the install options.

After the install:

1. Start a new Claude Code, Codex, OpenCode, or agy session. An open session does not see the new skills.
2. Review the starter premises with `brain premise list --status candidate`, and promote the ones you want with `brain premise promote ID`.
3. Add scopes for your repos to `brain.config.json` in your brain home.
4. In Codex, trust the brain hook once in `/hooks`.
5. OpenCode reads its MCP servers and `AGENTS.md` from your dotfiles. Add `brain-premises` and `chrome-devtools` from `mcp/snippets/`, and paste `templates/agent-instructions.md` into that `AGENTS.md`.
6. agy gets the brain as a plugin in `~/.gemini/config/plugins/brain`: the MCP servers, the session hook, the brain instructions as a rule, and the skills. The install adds it only when `~/.gemini` exists. Add `--no-agy` to skip it.

Run `brain installed` to list each installed item.

## Use

Open a code repo and start a chat. Write the way you would to a teammate. The agent runs the brain commands, so you do not type slash commands.

```text
Review this diff. Do not edit files.
Remember this: new RPCs go in orders-service, not orders-api.
What should I do next?
```

When a session opens in a git repo, the brain hook prints the active premises for that repo. `brain.config.json` maps the repo to a scope by the owner of its `origin`.

## Your brain home

The brain home holds your data: `brain.config.json`, your premises and notes, the standing DoD of each repo, and your own flows and skills. `brain home` prints its path, `~/.local/share/agent-brain/home` by default. The install creates it once, or clones it with `--home-repo`, and never changes a file in it.

Keep the home in a private git repo. Git keeps it the same on each machine:

- **First machine:** create an empty private repo. Run the installer, and give the URL of that repo when it asks for your home repo. Then run `brain home sync`.
- **Another machine:** run the installer, and give the URL of the same repo.
- **Each day:** run `brain home sync` after a change, or ask the agent to sync the brain. It commits, pulls, and pushes the home. Each new session pulls the home in the background.

[Brain home: setup, sync, and updates](docs/home.md) has every step, the conflict case, and the move from a checkout that kept your data.

## Update

Run the update on each machine:

```bash
brain update
brain update --apply
```

`brain update` prints the current version and the latest release. It changes no file. `brain update --apply` downloads the latest release, checks its sha256, switches `~/.local/share/agent-brain/current` to it, keeps the previous release, and runs `brain install` again with the install options of your last install. Restart the running MCP servers with `/mcp` in Claude Code after an update.

The update changes only code. The install prints the changes since your last install, adds the folders of a newer template to your home, and tells you when `brain home starters` has new starter premises for you. Run `brain home sync` when the install changed the home.

### Upgrade from the Node version

The `brain update --apply` of the Node version fails, because it calls `scripts/install.sh`, which is gone. Run the curl installer once instead. It replaces the links and the hooks of the Node checkout, and it removes the Codex trust of the old hook. Then you can remove the old checkout folder: `~/.local/share/agent-brain/repo` for a curl install of the Node version, or your own clone. In Codex, trust the new hook once in `/hooks`.

Before the brain home existed, the repo held your premises. Do not pull such an old checkout: follow [the move steps](docs/home.md#move-from-a-checkout-that-kept-your-data).

## Remove

```bash
brain uninstall
```

The uninstall removes the links, the MCP servers, the session hook, the git confirmation rules, the deny rule for the ecc `chrome-devtools` server, and the brain instructions. It keeps the brain files in `~/.local/share/agent-brain`, your brain home, and the Chrome profile. Add `--dry-run` to print what it removes, without a change. Add `--remove-backups` to also remove the `.brain-bak` copies of your config files.

## Documentation

| Need                                   | Read                                       |
| -------------------------------------- | ------------------------------------------ |
| Follow a first review step by step     | [Getting started](docs/getting-started.md) |
| Set up, sync, or update your home      | [Brain home](docs/home.md)                 |
| Know what to say in chat               | [Use cases](docs/use-cases.md)             |
| Find a skill, command, agent, or scope | [Brain catalog](docs/catalog.md)           |
| Add or change a workflow               | [Flow format](flows/README.md)             |
| Configure MCP, Chrome, or Obsidian     | [Tool integrations](docs/integrations.md)  |
