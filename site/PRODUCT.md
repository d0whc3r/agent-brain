# Product

<!-- impeccable:product-schema 1 -->

The product context of the agent-brain site: who reads it, what it must say, and the limits on claims and design. Read it before you change a page in `site/`.

Contents:

- [Platform](#platform)
- [Stack](#stack)
- [Users](#users)
- [Product Purpose](#product-purpose)
- [Positioning](#positioning)
- [Operating Context](#operating-context)
- [Capabilities and Constraints](#capabilities-and-constraints)
- [Brand Commitments](#brand-commitments)
- [Evidence on Hand](#evidence-on-hand)
- [Product Principles](#product-principles)
- [Accessibility & Inclusion](#accessibility--inclusion)

## Platform

web

## Stack

The landing uses static HTML and CSS in `site/`. Astro and Starlight build `/docs/` from the Markdown guides in the repo. GitHub Actions publishes both with the installer to GitHub Pages.

Pages: `index.html` (the pitch, the system map, and the install), `use-cases.html` (what to say), `flows.html` (the flows), and `catalog.html` (every command, agent, skill, and integration). The mark is `logo.svg` on light backgrounds and `logo-dark.svg` on dark ones; `favicon.svg` is a copy of `logo.svg`, and `og.png` is the 1280x640 social image.

## Users

Developers who work with Claude Code, Codex, or OpenCode every day. They correct the agent with the same rules again and again, and they want those rules to persist across sessions, tools, and machines. Their job on the site: understand what agent-brain does, see that it fits their workflow, and install it.

## Product Purpose

agent-brain is a personal store of review rules and workflows for coding agents. Premises are rules. Skills are workflows. Engram is the session log. The repo holds the code, and the user's rules live in their own brain home, so an update never touches them. Success: a developer installs it, and the next review quotes their own rules.

## Positioning

One rule store that three agent tools read: a CLI and an MCP server share one library and one set of Markdown files. Scopes keep work and personal rules apart by the owner of the git origin. Corrections become candidates that count repeats before they become rules. The user talks in plain words; the agent runs the commands.

## Operating Context

- A terminal and an agent chat in a git repo. The session hook prints the active premises when a session opens.
- The brain home is a private git repo, synced with `brain home sync`.
- Obsidian can show the premise files.
- Flows match the repo state and run skills, agents, and MCP servers in order.

## Capabilities and Constraints

- Commands: `brain premise`, `brain scope`, `brain next`, `brain dod`, `brain home`, `brain update`, `brain worktree`, `brain skills`.
- Agents: brain-reviewer, brain-split-planner, brain-web-researcher, brain-home-refiner.
- Requirements: the `brain` binary for macOS or Linux on amd64 or arm64, which the curl installer downloads; git; Node for `npx`; and one of the four agent tools: Claude Code, Codex, OpenCode, or agy.
- The brain has no telemetry. Network use: git fetch, pull, and push to remotes the user sets; package and skill downloads at install; an optional local decision model at localhost.
- License: MIT.

## Brand Commitments

- Name: agent-brain. Command: `brain`.
- Voice: few words, cold facts, Simplified Technical English. No praise, no superlatives.
- The line "Premises are rules. Skills are workflows. Engram is the session log." stays word for word.

## Evidence on Hand

- Real terminal output of `brain` run against `templates/home` (starter premises, not user data).
- Docs: README.md, docs/getting-started.md, docs/use-cases.md, docs/catalog.md, flows/.
- Absent: users, stars, metrics, testimonials, logos, screenshots of chats. Do not invent them.

## Product Principles

1. The user's rules belong to the user: data stays in their home, never in the code repo.
2. Plain words in chat; the agent runs the commands.
3. A rule earns its place: candidates wait for repeats.
4. Done means a check passed, not "looks right".

## Accessibility & Inclusion

WCAG 2.2 AA. Readable by non-native English speakers.
