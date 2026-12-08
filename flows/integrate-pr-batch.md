---
name: integrate-pr-batch
description: Review open PRs targeting the default branch, integrate eligible heads locally, and publish the verified batch in one push.
repos: [agent-brain]
branch: main
dirty: false
skills: [brain-dod, brain-tp-git-workflow-and-versioning, brain-tp-verification-before-completion]
---

# Integrate a batch of PRs

Review the open PRs, preserve their original commits in a local integration branch, and verify the combined result before publishing.

1. Run `git fetch origin` and identify the remote default branch. Run `gh pr list --state open --base <default>` for that repo with an explicit limit that covers the queue. Record each candidate's number and head commit. End with the inventory if the user asked only for a review.
2. Read each candidate's diff, review decision, and `gh pr checks <number>`. Include ready PRs with passing required checks and reviews. Report drafts, requested changes, failing or pending checks, and conflicts as blocked.
3. Use `brain-dod` to define the combined local check. With integration authorization, start from the fetched default branch in an isolated branch or worktree. Fetch the candidate heads by PR number, confirm they match the reviewed commits, and use merge commits to preserve ancestry. If a candidate conflicts, abort that merge and report it, or review and verify the resolution before including it.
4. Run `pnpm run check` on the combined tree. Fetch the default branch again and recheck the selected PR heads and states immediately before publication. If the base or any candidate changed, review what changed and rerun the combined check.
5. With an explicit request to publish the batch, push its commit to the remote default branch once with a regular fast-forward push. Verify the remote commit and that GitHub reports each included PR as merged. Report any blocked PR with its reason.

Done when the combined check passes, each eligible PR has a recorded outcome, and GitHub confirms the merged batch if it was published.
