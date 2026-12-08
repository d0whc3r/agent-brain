# Flows

A flow describes a repeated task, the repo state it fits, and the check that proves it is done. Run `brain next` to see matches and choose a flow in chat. The `brain-next` skill reads its steps and runs it with the tools you have authorized.

## Fields

| Field | Use |
| --- | --- |
| `name` | Flow ID. Defaults to the file name without `.md`. Use lowercase letters, digits, and single hyphens between words. |
| `description` | One sentence. `brain next` prints it. |
| `scopes` | Brain scopes from `brain.config.json` in the brain home, or `*`. Use it for a flow that fits one team or project, so it does not show up in the others. |
| `repos` | Origin repo names, or `*`. The flow matches only in these repos. |
| `kinds` | Changed file kinds: `go`, `python`, `proto`, `ui`, `migration`, `docs`, `test`, `deps` (a dependency manifest or a lockfile). One match is enough. |
| `branch` | `main` means the default branch, even when it is called `master`. `feature` means any other branch state. |
| `dirty` | `true` or `false`: uncommitted changes. |
| `pr` | One or more PR states: `none`, `draft`, `open`, `changes_requested`, `approved`, `unknown`. |
| `behind` | `true` when the branch is behind the default branch (`origin/HEAD`). |
| `skills` | Skills the flow loads. |
| `agents` | Subagents the flow runs. Ask for each one by name. |
| `mcp` | MCP servers the flow uses. |
| `model` | Model for the subagents of the flow: `opus`, `sonnet`, `haiku`, or `fable`. |
| `workflow` | Optional saved workflow. The `brain-next` skill runs it only when requested. |

Every signal field you set must match. Lists accept one matching value within the field. For example, `kinds: [go, test]` matches changes classified as Go, tests, or both. Each matched field adds one point, and ties sort by flow name. A flow with no signal fields matches everywhere and has zero points. The other fields describe how to run the flow.

The body lists the steps. Keep each step a command. Name the check that proves the flow is done.

## Add a flow

Copy the closest flow to `flows/<name>.md` in the [brain home](../docs/home.md). A home flow with the same `name` as a shipped flow replaces it for you. Put the matching fields in YAML frontmatter, and write the steps and the final check below it. For example:

```markdown
---
name: check-go-change
description: Run the Go checks for a feature branch.
branch: feature
kinds: [go]
---

1. Run `go test ./...` from the repo root.
2. Report the exit code and any failing tests. The flow passes when the command exits 0.
```

Run `brain flows` to confirm that the flow loads. Run `brain next --json` in a repo where it should match and check the `flows` list. Run the same command in a repo without the required signals to check that it stays out of the list.

For the example above, a changed `.go` file on a feature branch gives a score of 2. A docs-only change on a feature branch does not match. Put commands in the body and dependencies in fields such as `skills` or `mcp`. When a named dependency is unavailable, the agent reports the blocked step. Keep any rebase, publication, or external comment approval in the relevant step of the flow.

If a PR-specific flow is missing, compare `context.pr` in `brain next --json` with its `pr` field. `--no-pr` forces `none` and skips the GitHub lookup. If a custom flow does not load at all, check its filename, YAML frontmatter, and name against the rules above. [Use cases](../docs/use-cases.md) connects these fields to everyday tasks.
