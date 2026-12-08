<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/logo-dark.svg" />
    <img src="site/logo.svg" alt="agent-brain logo" width="96" height="96" />
  </picture>
</p>

<h1 align="center">agent-brain</h1>

<p align="center">Your coding agent keeps your rules.<br />State a rule once. Claude Code, Codex, OpenCode, and agy apply it in every session.</p>

<p align="center">
  <a href="https://github.com/d0whc3r/agent-brain/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/d0whc3r/agent-brain?sort=semver&color=75b4ff" /></a>
  <a href="https://github.com/d0whc3r/agent-brain/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/d0whc3r/agent-brain/actions/workflows/ci.yml/badge.svg" /></a>
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/github/license/d0whc3r/agent-brain?color=75b4ff" /></a>
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/d0whc3r/agent-brain" /></a>
  <a href="https://github.com/d0whc3r/agent-brain/releases/latest"><img alt="Platforms: macOS and Linux, amd64 and arm64" src="https://img.shields.io/badge/platforms-macOS%20%7C%20Linux-121823" /></a>
  <a href="https://d0whc3r.github.io/agent-brain/"><img alt="Website" src="https://img.shields.io/badge/site-d0whc3r.github.io%2Fagent--brain-121823" /></a>
</p>

<p align="center">
  <img alt="Claude Code" src="https://img.shields.io/badge/Claude%20Code-supported-d97757" />
  <img alt="Codex" src="https://img.shields.io/badge/Codex-supported-121823" />
  <img alt="OpenCode" src="https://img.shields.io/badge/OpenCode-supported-121823" />
  <img alt="agy (Antigravity CLI)" src="https://img.shields.io/badge/agy-supported-4285f4" />
</p>

<p align="center">
  <a href="https://d0whc3r.github.io/agent-brain/">Website</a> ·
  <a href="https://d0whc3r.github.io/agent-brain/docs/">Docs</a> ·
  <a href="https://d0whc3r.github.io/agent-brain/use-cases.html">Use cases</a> ·
  <a href="https://d0whc3r.github.io/agent-brain/flows.html">Flows</a> ·
  <a href="https://d0whc3r.github.io/agent-brain/catalog.html">Catalog</a>
</p>

agent-brain is a personal store of review rules and workflows for coding agents. You talk to the agent in plain words, and it runs the `brain` commands. Your rules live in your own private git repo, the brain home, so an update of the brain never touches them.

Premises are rules. Skills are workflows. Engram is the session log.

Contents:

- [What you get](#what-you-get)
- [Install](#install)
- [Use](#use)
- [Your brain home](#your-brain-home)
- [Update](#update)
- [Remove](#remove)
- [Documentation](#documentation)

## What you get

- **Rules that persist.** Say "Remember this" once. The rule applies in matching repos and scopes. A plain correction starts as a candidate and needs approval to become active.
- **Scopes.** The owner of the git origin picks the scope, so work rules stay out of personal repos.
- **Reviews in a fresh context.** The `brain-reviewer` agent reviews a diff against your rules, and tries to prove each finding wrong.
- **Flows.** Ask "What should I do next?" The agent matches a flow to the branch, the PR, and the changed files: self-review, prepare a PR, split a branch, address a review, and more.
- **Done means checked.** Each task gets a Definition of Done. The task is done only when each check passes.
- **Third-party skills.** Skills for Go, Python, protobuf, UI, and tests load when the diff needs them.
- **Browser checks.** Chrome opens with one profile per scope, so test logins stay apart.

The [catalog](https://d0whc3r.github.io/agent-brain/docs/catalog/) lists commands, agents, and skills.

## Install

You need git, curl, tar, and one of Claude Code, Codex, OpenCode, or agy. Install Node for `npx` if you use the Chrome MCP server or maintain third-party skills. The brain runs on macOS and Linux, on amd64 and arm64.

```bash
curl -fsSL https://d0whc3r.github.io/agent-brain/install.sh | bash
```

The installer downloads the `brain` binary, checks its sha256, and asks where to put your brain home and which tools to set up. It can show a dry run first. Add `-s -- --yes` after `bash` to take every default.

After the install:

1. Start a new session in your agent tool. An open session does not see the new skills.
2. Review the starter rules with `brain premise list --status candidate`. Promote the ones you want with `brain premise promote ID`.
3. Add scopes for your repos to `brain.config.json` in your brain home.
4. In Codex, trust the brain hook once in `/hooks`. In OpenCode, add the MCP servers and the brain instructions by hand, as [Getting started](docs/getting-started.md#2-install-once) shows.

Run `brain installed` to list each item that the install added.

## Use

Open a code repo and start a chat. Write the way you would to a teammate. You do not type slash commands.

```text
Review this diff. Do not edit files.
Remember this: new RPCs go in orders-service, not orders-api.
What should I do next?
Define the DoD for this task.
Split this branch into PRs.
```

When a session opens in a git repo, the brain hook prints the active rules for that repo and the flows that match its state. [Use cases](https://d0whc3r.github.io/agent-brain/docs/use-cases/) lists more things to say.

If this is your first session, start with `brain scope` to check the repo and scope. Ask for a diff review to see the rules in action. For a larger task, ask for a DoD before edits, then run a self-review before drafting the PR. The [worked examples](docs/use-cases.md#worked-examples) show the prompts, checks, results, and decisions at each step.

## Your brain home

The brain home holds your data: `brain.config.json`, your rules and notes, the standing checks of each repo, and your own flows and skills. `brain home` prints its path.

Keep the home in a private git repo, and give its URL to the installer on each machine. Run `brain home sync` after a change, or ask the agent to sync the brain. It commits, pulls, and pushes the home. [Brain home](docs/home.md) has every step.

## Update

```bash
brain update
brain update --apply
```

`brain update` prints the current version and the latest release. `brain update --apply` installs the latest release, keeps the previous one, and runs the install again with your last options. An update changes only code. Restart the MCP servers with `/mcp` in Claude Code after an update.

To upgrade from the Node version of the brain, follow [these steps](docs/home.md#upgrade-from-the-node-version).

## Remove

```bash
brain uninstall
```

The uninstall removes the links, the MCP servers, the session hook, and the brain instructions. It keeps your brain home and the Chrome profiles. Add `--dry-run` to see the changes first.

## Documentation

Browse and search the [online documentation](https://d0whc3r.github.io/agent-brain/docs/), or read the Markdown sources below.

| Need                                   | Read                                                 |
| -------------------------------------- | ---------------------------------------------------- |
| Follow a first review step by step     | [Getting started](docs/getting-started.md)           |
| Follow a task from chat to PR draft    | [Worked examples](docs/use-cases.md#worked-examples) |
| Set up, sync, or update your home      | [Brain home](docs/home.md)                           |
| Find a skill, command, agent, or scope | [Brain catalog](docs/catalog.md)                     |
| Add or change a workflow               | [Flow format](flows/README.md)                       |
| Configure MCP, Chrome, or Obsidian     | [Tool integrations](docs/integrations.md)            |
| Check for skill drift                  | [Repo skills](docs/repo-skills.md)                   |
