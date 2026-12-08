---
name: brain-care
description: Maintain old DoDs, check brain home and workspace consistency, and review premise use.
repos: [agent-brain]
skills:
  [brain-workspace-audit, brain-harvest, brain-garden, brain-tp-writing-for-agents, brain-learn]
agents: [brain-home-refiner]
mcp: [brain-premises, engram]
model: sonnet
---

1. Run the `brain-home-refiner` agent. On Codex, which cannot run a subagent, follow `<brain>/agents/brain-home-refiner.md` in this session. Show its findings, and apply only the fixes that the user approves.
2. Run `brain dod status --older-than 30` in the worktree under review. With cleanup authorization, run `brain dod archive --older-than 30` for the completed DoDs. Review the old pending tasks individually and archive selected ones with `brain dod archive --task <task>`. Check the result with `brain dod status --state archived`.
3. Run `brain premise stats`. Review each `noisy`, `stale`, `idle`, and `unused` premise with the user: keep it or drop it. For each `ready` candidate, show its `seen` entries and ask whether to promote it with `brain-learn`. Drop each `expired` candidate with `brain premise rm` after the user agrees.
4. Run `brain workspace check`. When it prints lines, follow `brain-workspace-audit`.
5. Follow `brain-harvest` when the memories changed since the last harvest note in `memory/decisions/` of the brain home.
6. Follow `brain-garden` when three premises share a repo and a rule.
7. When you edit a skill, a flow, or `AGENTS.md`, follow `brain-tp-writing-for-agents`.
8. Run `go test ./...` and `pnpm run check`.

Done when the checks pass and each old DoD, refiner finding, and flagged premise has a decision.
