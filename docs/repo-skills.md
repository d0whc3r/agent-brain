# Repo skills and the brain

Many repos already ship skills. The brain does not replace those skills. A review loads the repo skill and the brain premise. When the same skill name exists in both places, the files must match. A different file is drift.

The live check is:

```bash
brain workspace check
```

It scans repos under the configured scope roots and compares the content of shared third-party `SKILL.md` files. Exit 0 means no conflicts, exit 1 means it found a conflict, and exit 2 means the check failed.

| Result | What to check |
| --- | --- |
| `conflict version` | The repo and brain copies of the same skill have different content. Compare both copies before choosing which source to update. |
| `conflict broken` | A skill link has no readable `SKILL.md`, or a skill lock file could not be read. Use the repo's setup instructions to restore it. |
| `conflict collision` | A repo skill uses the name of a brain skill. Check which skill the agent loads for that name. |

A skill used only by the repo is valid. Review the original repo when a copy exists.

## Work through a drift report

Say “Check our repo skills against the brain. Tell me which copy changed.” The agent runs `brain workspace check`, then compares the reported files. `conflict version` proves their content differs. To tell which change you need, check the installed sources and what each version requires. Fix the source you intend to keep and run the check again.

If the check reports `conflict collision` for a skill your team owns, inspect its name and trigger first. Renaming a team skill changes when agents load it. Have the agent draft the change in the owning repo and show what would stop matching. If the problem is a broken local link, use the repo's documented setup to restore the skill before comparing versions.

## Where repo skills live

A workspace can keep skills in several places: a folder of shared vendor skills at the scope root, the `.agents/skills` and `.claude/skills` folders of each repo, and repos that publish skills for others. Keep a note of those places, and of what each one owns, in `memory/workspace/` of your brain home. `brain workspace check` scans every repo under the roots of each scope in `brain.config.json`.

## What a hash cannot see

A hash does not catch a rule conflict. These stay a chat review:

- A repo `AGENTS.md` says one ownership rule. A brain premise says another.
- A repo skill says how a part of the product works. A premise says never do that.
- Speckit skills in `.claude/skills` plan work. They do not override a premise.

For a rule conflict, use the [workspace audit](use-cases.md#audit-the-workspace-config). It compares the repo instructions and relevant skills with the premises for that repo's scope.
