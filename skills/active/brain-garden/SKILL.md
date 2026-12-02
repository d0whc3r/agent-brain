---
name: brain-garden
description: "Draft one new skill from three or more similar premises in the brain home, and write it only under skills/drafts of the home. Use when the user runs /brain-garden, asks to garden, asks which premises can become a skill, or asks to make a skill from repeated rules or premises."
metadata:
  opencode/slash: "true"
---

# Garden

A premise holds one rule. When three premises share a repo and a rule, a skill can hold the workflow behind them. The user reads each draft before it becomes active. `<home>` is the output of `brain home`: the data of the user. `templates/` is under `brain root`.

The user asks in chat. "What can become a skill?" is enough. You write the draft. Do not ask the user to type `/brain-garden`.

## Steps

1. Read the open notes in `<home>/memory/decisions` and call `premise_list` with an empty repo.
2. Cluster the premises that share a scope, a repo, and a rule. Do not mix scopes in one cluster.
3. Draft one skill when three similar premises share that rule. One `always` or `never` correction stays a premise until that count is met, or until the user asks for a skill.
4. Write `<home>/skills/drafts/<name>/SKILL.md` from `templates/skill.md`. Give it a kebab-case `name` that starts with `brain-`, and a description that says what the skill does and when to use it.
5. Set each used decision status to `drafted`.
6. Write a pattern note in `<home>/memory/patterns/<name>.md` from `templates/pattern.md`. List the premise ids and the draft name.
7. Report the draft path and the premise ids. Ask the user to read the draft, and to name it in chat to accept it.

When no cluster has three premises, report the largest cluster and stop.

## Limits

Put a new skill only under `<home>/skills/drafts`. Besides the draft, write only the pattern note in `<home>/memory/patterns` and the status of each used decision note.

Do not edit skills/active. Do not commit. Do not push.
