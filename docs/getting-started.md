# Getting started

You talk to the agent in the code repo. The agent runs the brain commands. You do not type slash commands, and you do not paste a workflow.

This page gets you from "I installed the brain" to "I asked for a review in chat".

Contents:

- [1. What you need](#1-what-you-need)
- [2. Install once](#2-install-once)
- [3. How a chat works](#3-how-a-chat-works)
- [4. Worked example](#4-worked-example)
- [5. More things you can say](#5-more-things-you-can-say)
- [6. Tips](#6-tips)
- [7. When you want the file, not the chat](#7-when-you-want-the-file-not-the-chat)

## 1. What you need

| Requirement | Why | Detail |
| --- | --- | --- |
| git | Clones and syncs your brain home, and reads the repo state | `git --version` |
| Node | Runs `npx` for the Chrome MCP server and the third-party skills | `npx --version` |
| Claude Code, OpenCode, Codex, or agy | The chat | Open a new session after install |
| `~/.local/bin` on `PATH` | The agent finds `brain` | The installer prints the export line when it is missing |
| A git repo | The code you talk about | `brain.config.json` maps it to a scope |

Your data lives in the brain home, not in the brain files. `brain home` prints its path, `~/.local/share/agent-brain/home` by default, and `BRAIN_HOME` overrides it for one command. `brain.config.json` in the home defines your scopes, for example `work` for the repos of your employer and `personal` for your own. The owner of the `origin` picks the scope. Add owners or roots there when you add a place to work.

## 2. Install once

Run the installer:

```bash
curl -fsSL https://d0whc3r.github.io/agent-brain/install.sh | bash
```

It stops with the exact fix when git, curl, or tar is missing, and warns when npx is missing. It downloads the archive for your system from the newest GitHub release that has that archive and `checksums.txt`, and checks its sha256. When no release has them, it stops with a link to the releases page. It unpacks the archive to `~/.local/share/agent-brain/releases/<version>`, and links `~/.local/bin/brain` to `~/.local/share/agent-brain/current/brain`. It asks for the folder of your brain home, the git URL of your private home repo, and which tools to set up. Then it can show a dry run, and it runs `brain install` with your answers.

| Option | Effect |
| --- | --- |
| `--yes` | Takes the default answer to each question, and applies with no dry run |
| `--home DIR`, `--home-repo URL` | Skip the home questions. They have the same effect as in `brain install` |
| `-- OPTIONS` | Passes the rest to `brain install`, such as `-- --no-lsp` |
| `--help` | Prints the options |
| `BRAIN_RELEASES_URL` | The URL of the releases list to read, instead of the GitHub releases of the brain |
| `BRAIN_DOWNLOAD_URL` | A folder or URL that holds the archive and `checksums.txt`, for an offline or a pinned install |

Pass the options after `bash -s --`, such as `curl -fsSL https://d0whc3r.github.io/agent-brain/install.sh | bash -s -- --yes`. Set a variable before `bash`, such as `curl -fsSL https://d0whc3r.github.io/agent-brain/install.sh | BRAIN_DOWNLOAD_URL=file:///path/to/dist bash`.

After the first install, run `brain install` directly:

```bash
brain install
```

Run it again at any time. Each step changes only what differs from the last run. Add `--dry-run` to see what would change, and `--help` to list the options.

To update, run `brain update`. It prints the current version and the latest release. Then run `brain update --apply`. It downloads the latest release, checks its sha256, switches `~/.local/share/agent-brain/current` to it, keeps the previous release, and runs `brain install` again with the install options of your last install. After an update, run `/mcp` in Claude Code to restart the MCP servers.

| Option | Effect |
| --- | --- |
| `--home-repo URL` | Clones the brain home from your private git repo when the home is empty. An empty repo gets the starter home. Use it on each machine to share one home |
| `--home DIR` | Keeps the brain home in `DIR`, and links `~/.local/share/agent-brain/home` to it. Use it with a clone of your private home repo |
| `--no-git-guard` | Skips the rules that make Claude Code ask before `git commit`, `git push`, and destructive git commands |
| `--no-codex` | Skips the Codex MCP servers, hook, and instructions. The install also skips Codex when `~/.codex` does not exist |
| `--no-agy` | Skips the brain plugin for agy. The install also skips agy when `~/.gemini` does not exist |
| `--no-lsp` | Skips the `brain-lsp` plugin and its language servers |

A part that an option skips keeps what an earlier install added. `brain uninstall` removes it.

The first install creates the brain home from the `templates/home` folder of the release, or clones it with `--home-repo`: a config with no scopes, the folders for your notes, and starter premises as candidates. A candidate does not apply until you promote it with `brain premise promote ID`. The install never changes a file of the home again. Keep the home in a private git repo, and run `brain home sync` to commit, pull, and push it: [Brain home](home.md) has the steps for a first machine, a second machine, and the sync.

The install links `brain`, links the brain skills and the third-party skills that come with the release, registers the MCP servers, and adds the session hook. The hook prints the active premises and the flows that match the repo state when you open a git repo. A repo outside every scope gets only the global premises. A copy or a worktree uses the premises of the repo it was cloned from.

A step that changes nothing prints one line. A step that changes something prints one line for each change. The summary counts the installed items and the changes of this run. The `Next` list shows only the steps that apply to you.

The install registers that hook for Claude Code, Codex, OpenCode, and agy. Codex does not run it until you trust it in `/hooks`.

Start a new chat after install. The old chat does not see the new skills.

OpenCode reads MCP servers and `AGENTS.md` from dotfiles. Add `brain-premises` and `chrome-devtools` there from `mcp/snippets/`, and paste `templates/agent-instructions.md` into that `AGENTS.md`. The install tells you when one of them is missing or out of date. The skills still load, because OpenCode reads `~/.agents/skills`.

agy (Antigravity CLI) gets one plugin, `~/.gemini/config/plugins/brain`. It holds `brain-premises` and `chrome-devtools` in `mcp_config.json`, the session hook in `hooks.json`, `templates/agent-instructions.md` as `rules/AGENTS.md`, and links to the brain skills. Run `agy plugin list` to see it. The install rebuilds the plugin on each run.

To remove the setup, run `brain uninstall`. It also takes `--dry-run`. It removes the trust that Codex keeps in `~/.codex/config.toml` for the brain and for the session hook. It keeps the brain files in `~/.local/share/agent-brain`, the brain home, and the Chrome profile. It lists the `.brain-bak` copies of your config files. Add `--remove-backups` to remove them too.

When the brain files move, run `brain install` or `brain uninstall` from the new place. Both replace or remove the links of the old place, and remove the Codex trust of the old place. The install never adds a Codex trust. You give it in Codex.

The install records each item in `~/.local/share/agent-brain/installed.txt`, and `brain installed` prints it. The uninstall reads that receipt, so it removes only what the install added.

## 3. How a chat works

You stay in the code repo and write the way you would to a teammate.

```text
Review this diff. Do not edit files.
```

The agent loads `brain-reviewer`, calls `premise_list`, and writes findings. You do not type `/brain-reviewer`.

```text
Remember this: new RPCs go in orders-service, not orders-api.
```

The agent loads `brain-learn` and runs `brain premise add`. You do not type `/brain-learn`.

The map of phrases to actions is `docs/use-cases.md`. The agent reads that file when your words match a case. The full list of skills, agents, flows, and commands is `docs/catalog.md`.

## 4. Worked example

Open `orders-service`. The diff adds an RPC. In the new chat, write:

```text
Review this diff. Do not change any files.
```

### What the agent does

1. The session hook has already printed the premises for that repo.
2. The agent runs `brain scope` to learn the scope of the repo.
3. The agent calls `premise_list` and quotes each `always` and `never` premise.
4. The agent reads the diff and the Go skills under `.agents/skills/` because the files are `.go`.
5. The agent writes findings with file and line. It does not edit the diff.
6. The agent writes a short note under `memory/sessions/` in the brain home.

### What you say next

```text
No. Keep new RPCs in orders-service. Do not add them to orders-api. Remember that.
```

The agent stores the rule. Ask it to show the list, or run this yourself:

```bash
brain premise list --repo orders-service
```

The new line is the proof.

## 5. More things you can say

| You say | The agent does |
| --- | --- |
| "Check localhost:3000." | Opens the page in `chrome-devtools`, saves one screenshot in the screenshot folder that the session context names, reads the console |
| "These three rules keep coming up. Make a skill." | Writes a draft under `skills/drafts/` in the brain home and stops |
| "That draft is good. Make go-error-wrapping active." | Runs `brain accept-skill` and shows the commit. It does not push |
| "Is there a skill for Go context cancellation?" | Loads `brain-tp-find-skills` and shows the add command. It does not install |
| "Update the brain." | Runs `brain update`, and runs `brain update --apply` when you agree. Each release brings the third-party skills |
| "Do the repo skills match the brain?" | Runs `brain workspace check` and quotes each conflict |

Full phrases and the commands the agent must run are in [use-cases.md](use-cases.md).

## 6. Tips

- Say the outcome. "Review this" and "remember this" are enough.
- Name the repo only when the chat is not already inside it.
- A missing premise is a missing rule. The agent must not invent one.
- A copy directory gets the premises of the repo it was cloned from. The agent does not take code patterns from a copy.

## 7. When you want the file, not the chat

```bash
brain premise list --repo orders-service
brain premise rm PREMISE_ID
brain skills list
brain update
```

`rm` moves the file to `memory/dropped/` in the brain home. The active list no longer returns it.

Each release holds the third-party skills of that version. `brain skills list` shows them, and `brain update --apply` brings the new ones.

GitHub refreshes the third-party skills of the brain repo every Monday at 06:00 UTC. The workflow is `.github/workflows/update-skills.yml`. It opens a pull request on `bot/update-skills`. Review that diff before you merge.
