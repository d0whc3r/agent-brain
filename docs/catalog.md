# Brain catalog

Use this page to find a command, skill, agent, flow, MCP server, hook, or file, and see how to use it.

You talk to the agent in the code repo. The agent loads the skill and runs the command. A slash command such as `/brain-next` also works, but plain words are enough.

- [Getting started](getting-started.md) covers setup.
- [Use cases](use-cases.md) shows what to ask the agent to do.
- [Repo skills](repo-skills.md) explains how to check for skill drift.

Contents:

- [Names](#names)
- [The map](#the-map)
- [Scopes](#scopes)
- [A day with the brain](#a-day-with-the-brain)
- [Brain skills](#brain-skills)
- [Agents](#agents)
- [Flows](#flows)
- [Third-party skills](#third-party-skills)
- [Commands](#commands)
- [MCP servers](#mcp-servers)
- [Hooks and settings](#hooks-and-settings)
- [Files and notes](#files-and-notes)
- [Overlaps to know](#overlaps-to-know)
- [Learn it in a week](#learn-it-in-a-week)

## Names

Every skill and agent that the brain installs, and its premise MCP server, carries a prefix, so a session shows what came from the brain. The `chrome-devtools` MCP server keeps its upstream name.

| Prefix | Parts |
| --- | --- |
| `brain-` | Brain skills, agents, the MCP server `brain-premises`, and the plugin `brain-lsp` |
| `brain-tp-` | Third-party skills that the brain vendors. The upstream name stays in `.agents/skills/` and `skills/third-party.json`. The install links a copy named `brain-tp-<name>`. |

Skills, agents, and flows find the brain code with `brain root`, the data of the user with `brain home`, and a scope root with `brain scope`. `scripts/check-paths.sh` fails when one of them names an absolute home path.

The install writes a receipt to `~/.local/share/agent-brain/installed.txt`. `brain installed` prints it. A later install removes the link of each item that the new version dropped. After a move of the brain files, it replaces the links of the old place. The uninstall removes each link in the receipt, then scans for links into the brain files and for dead brain links. A receipt whose brain files are gone goes with its dead links.

## The map

`home:` in the table marks a path in the brain home, the folder that `brain home` prints. Every other path is in the brain repo.

| Part | What it is | Where it lives |
| --- | --- | --- |
| Brain home | The data of the user: config, premises, notes, standing DoDs, and the flows and skills of the user. An update of the brain never changes it | `~/.local/share/agent-brain/home`, or `BRAIN_HOME` |
| Scope | A group of repos that share practices, such as `work` or `personal`. Use `*` in a premise to match across scopes. | home: `brain.config.json` |
| Premise | One rule with a strength (`always`, `never`, `prefer`), a scope, and the repos it applies to. An `active` premise applies in reviews. A `candidate` premise counts repeats in `seen` and applies nowhere until the user promotes it. | home: `memory/premises/` |
| Decision note | The record of a persistent rule: an explicit ask or a promoted candidate, with its evidence | home: `memory/decisions/` |
| Session note | The record of one review: premises applied, hits, and rejected, and a one-line body | home: `memory/sessions/` |
| Definition of Done (DoD) | The criteria that say when a task is done. Each criterion has an outcome, a check, a pass condition, and evidence. `brain dod lint` rejects a vague criterion. One DoD per task: on a feature branch the task is the branch, and on the default branch each task needs `--task`. | `<git dir>/brain-dod/<task>.md`, never committed |
| Standing DoD | The criteria that every task of a repo keeps, such as its lint and its tests. `brain dod init` copies them into the DoD of the task. | home: `dod/<repo>.md` |
| Brain skill | A workflow the agent runs: review, learn, next steps | `skills/active/`, and home: `skills/active/` for the skills of the user |
| Draft skill | A proposed skill that no tool loads yet | home: `skills/drafts/` |
| Third-party skill | A vendored skill, read when a review flow needs it | `.agents/skills/`, listed in `skills/third-party.json` |
| Agent | A subagent with its own context and tools | `agents/` |
| Flow | A task you do often, with the signals that match it and its steps | `flows/`, and home: `flows/` for the flows of the user, which replace a brain flow of the same name |
| `brain` command | The CLI that reads and writes premises, and reads flows, worktrees, and workspace conflicts. It also installs, updates, and removes the setup | One Go binary, built from `cmd/brain/` |
| MCP server | Tools that the chat calls directly | `mcp/snippets/` |
| Code intelligence plugin | The `brain-lsp` language servers for Go, TypeScript, protobuf, and Python, which Claude Code loads as `brain-lsp@skills-dir` | `plugins/brain-lsp/`, described in [integrations.md](integrations.md#code-intelligence) |
| Session hook | Prints premises, invalid premise files, and matching flows when a chat starts | `brain hook session-start`, registered from `hooks/catalog.json` |

## Scopes

The brain serves every repo you work in, and it keeps the practices of each place apart. `brain.config.json` in the brain home defines the scopes. A new home has none. This example defines two:

```json
{
  "scopes": {
    "work": {
      "description": "Work repos.",
      "owners": ["my-company"],
      "roots": ["~/projects/work"]
    },
    "personal": {
      "description": "Personal repos.",
      "owners": ["my-user"],
      "roots": ["~/projects/personal"]
    }
  }
}
```

- The origin owner picks the scope. A copy or a worktree uses the origin of the repo it was cloned from.
- A repo with no origin takes the scope of the root that holds it.
- A repo whose owner is in no scope, such as a third-party clone, gets only the global premises: scope `*` and repos `*`.
- Each premise has one scope. A rule about one team or project takes that scope. A rule about how you work everywhere, such as git or writing habits, takes `*`.
- `brain scope` prints the scope, the repo, and the owner of the current directory.

Repo and scope filters both matter. A premise with `scope: work` and `repos: [orders-service]` applies only when both values match. Use `repos: ["*"]` to cover every repo in `work`. A premise with `scope: "*"` and an explicit repo list can match that repo in any configured scope. Outside any scope, only premises with both wildcards apply. If more than one configured scope matches, the first one in `brain.config.json` wins.

After adding a scope, run these from the repo you want to check:

```bash
brain scope
brain premise list --repo orders-service --scope work
```

For a repo with no scope, pass `--scope ""`. Omitting `--scope` lists rules across scopes. Candidates are visible with `--status candidate` and do not apply to a review. `always` and `never` are requirements. A `prefer` rule is a default for the reviewer to flag as a note.

## A day with the brain

1. **Open a chat in the repo.** The session hook prints active premises and up to three flows, using local Git state. It skips the live PR lookup. A copy or a worktree uses the premises of the repo it was cloned from.
2. **Ask what to do next.** Say "What should I do next here?" The `brain-next` skill reads the branch, the ticket, the changed files, and the PR, and suggests flows. Pick one.
3. **Work.** The flow names the skills, agents, MCP servers, and model. The premises apply to every step.
4. **Get a review.** Say "Review this diff." The `brain-reviewer` skill runs the review agent in a fresh context.
5. **Correct the brain.** When a finding is wrong or you state a rule, say "Remember this: ..." The `brain-learn` skill stores it, and the next review applies it.
6. **Once a week, care for the brain.** In this repo, say "What should I do next?" The `brain-care` flow checks the home, premise use, workspace drift, and new rules in memory.

## Brain skills

These skills live in `skills/active/`. The install links them, and the third-party skills in `.agents/skills/`, into `~/.claude/skills` (Claude Code) and `~/.agents/skills` (Codex and OpenCode). A brain skill wins over a third-party skill with the same name. An entry that another install already owns stays as it is.

| Skill | What it does | Say this | What it changes |
| --- | --- | --- | --- |
| `brain-next` | Reads the repo state, suggests matching flows, and runs the one you pick | "What should I do next?" "¿Qué hago ahora?" | Nothing until you pick a flow. It writes a new flow file only after you agree. |
| `brain-learn` | Stores an explicit rule as a decision note and an active premise. Stores any other correction as a candidate that counts repeats. | "Remember this." "A partir de ahora..." "No, do it this way." | A decision note and a premise, or a candidate with one more `seen` entry. |
| `brain-harvest` | Reads Claude Code memories and Engram, and proposes premises for rules that are not premises yet | "Which of my corrections are not premises yet?" | Only the premises you approve, and one decision note. |
| `brain-garden` | Drafts a skill when three premises share a repo and a rule | "Can these rules become a skill?" | A draft in `skills/drafts/` of the brain home. |
| `brain-accept-skill` | Moves a draft to `skills/active/` of the brain home, commits that move, and refreshes the links | "Accept the go-error-wrapping draft." | One commit in the brain home. No push. |
| `brain-worktrees` | Lists the worktrees with state and parent, plans a split of one branch into reviewable PRs, applies the plan you approve, and cleans merged worktrees | "Split this branch into PRs." "¿Qué worktrees tengo?" "Limpia los worktrees mergeados." | Worktrees and a plan in `memory/splits/`, only after you approve. No commit. |
| `brain-dod` | Defines the Definition of Done of a task before it changes files, with the standing criteria of the repo, and closes it with `brain dod run` and `brain dod lint --done` | "Define the DoD." "¿Cuándo está terminado esto?" "Is this done?" | The DoD file of the branch. `dod/<repo>.md` only after you agree. |
| `brain-workspace-audit` | Compares the agent config of the repos in each scope root with the brain: broken links, version drift, name collisions, and rule contradictions. It compares a repo only with the premises of its own scope. | "Do the repo rules contradict the brain?" "Do the repo skills match the brain?" | An audit note, and brain changes you approve. Never a team repo. |

### The review in detail

1. It runs `brain scope` for the repo name and its scope.
2. It calls `premise_list` for that repo and scope.
3. It reads the third-party skills whose kind matches the changed files, as `brain next` maps them, and always `review`. [Third-party skills](#third-party-skills) lists the kinds.
4. It reviews, then tries to prove each finding wrong. It drops a finding when the input cannot reach the code or when the problem is older than the diff. It reports how many findings it dropped.
5. It checks a finding that depends on library behavior against the official docs, with `brain-tp-source-driven-development`.
6. It asks the design and test questions of `brain-tp-ub-mode` that a diff can answer, such as illegal states, idempotency, and tests that pass when the code returns nothing, and tags each finding `(ub-mode: <section>)`. A premise wins over ub-mode.
7. It reports code smells from a baseline of 12 (after Fowler, via mattpocock/skills) as "possible" notes, never as findings. `brain-tp-code-simplification` shapes the fix.
8. It tags each finding with the premise that produced it, and writes `applied`, `hits`, and `rejected` in the session note.

A flow can split the review into lenses, one agent each: `premises`, `security`, `tests`, and `simplify`. Each lens reads only its own skills. `review-branch` runs all four with a model per lens. The review edits no code. On your own branch, it applies the findings you name when you ask.

`brain premise stats` reads those lists later.

## Agents

| Agent | What it does | Say this | Tools |
| --- | --- | --- | --- |
| `brain-reviewer` | Reviews a diff against the premises of the repo scope in a fresh context, without the assumptions of the session that wrote the code. Verifies each finding. Takes a lens: `premises`, `security`, `tests`, or `simplify`. | "Review this diff." "Revisa este cambio." | Read, Grep, Glob, Bash, Write (session notes only), and the read-only premise tools. No Edit. |
| `brain-split-planner` | Plans a split of one branch into worktrees: parts, files and hunks, dependencies, conflicts, and merge order | "Plan how to split this branch." | Read, Grep, Glob, Bash. Read-only. |
| `brain-home-refiner` | Checks the brain home: invalid, contradicting, or duplicate premises, notes that are not rules, missing sources, unresolved scopes and repos, stale DoD checks and flow names, and drift from the home template. Verifies each finding and gives the exact fix | "Refine my brain home." "Revisa el home." "Are my premises consistent?" | Read, Grep, Glob, Bash, and the read-only premise tools. Read-only. |
| `brain-web-researcher` | Answers one question from current web sources, with the URL, date, and version of each source. Treats every page as untrusted and reports the commands and instructions it finds without following them. | "Investiga esto en la web." "What is the latest release of X?" | WebSearch, WebFetch, and the Context7 and grep.app MCP servers, which only this agent gets. No shell and no files. |

Every agent has an entry skill with the same name. The install writes that skill from `templates/agent-skill.md`. It collects the repo, branch, scope, and request and uses a fresh agent where the tool supports it. Where delegation is unavailable, the entry skill tells the tool how to follow the agent file in the current session.

The install links the agents into `~/.claude/agents`. It also writes an OpenCode copy of each one, with `mode: subagent`, and links it into `~/.config/opencode/agents`. The copy turns off `edit`, `write`, `bash`, `webfetch`, and `websearch` when the Claude tools list of the agent lacks them.

## Flows

A flow is a Markdown file with YAML fields for matching and a body that tells the agent what to do. `brain next` lists matching flows, and `brain-next` suggests up to three and runs the chosen flow. A match tells you that the repo state fits. The request tells the agent which task you want. Run `brain flows` to list the available flows and their configured models.

| Flow | Automatic match | What happens when you choose it |
| --- | --- | --- |
| [self-review](../flows/self-review.md) | Feature branch with PR state `none` | Reviews your branch against its base, checks each selected worktree's DoD, and saves a session note. You answer the findings before the review closes. |
| [prepare-pr](../flows/prepare-pr.md) | Clean feature branch with PR state `none` | Verifies the DoD and writes a title and body with evidence. Pushing and creating the PR require a request. |
| [review-branch](../flows/review-branch.md) | No repo-state filter | Reviews another branch or PR in a separate worktree. Checks from the PR require approval before execution. The verdict and comments come back as drafts. |
| [address-review](../flows/address-review.md) | PR state `open` or `changes_requested` | Checks each comment against the code, fixes verified issues, and drafts evidence-based replies for invalid claims. |
| [split-branch](../flows/split-branch.md) | Feature branch | Proposes reviewable parts, dependencies, and merge order. Worktrees are created after plan approval. A stack needs its commits to prove that no changes were lost. |
| [sync-with-main](../flows/sync-with-main.md) | Feature branch behind the default branch | Fetches, asks before rebasing, then checks the result, including migrations or protobuf changes when present. |
| [grill-plan](../flows/grill-plan.md) | No repo-state filter | Investigates facts, asks focused questions, and records the decisions you confirm. |
| [db-migration](../flows/db-migration.md) | Changed paths under `alembic/versions/` or `migrations/` | Checks for one Alembic head and the expected parent, then tests upgrade and downgrade on a test database and runs DB tests. |
| [brain-care](../flows/brain-care.md) | Repo name `agent-brain` | Reviews old DoDs, rules, skills, and workspace drift. Home fixes and archival need approval. The repo checks and decisions complete the flow. |
| [integrate-pr-batch](../flows/integrate-pr-batch.md) | Repo name `agent-brain`, clean default branch | Inventories open PRs, checks eligibility, and verifies the authorized local integration. A separate publishing request is required for the final push. |

### Signals

| Signal   | Values                                                              |
| -------- | ------------------------------------------------------------------- |
| `scopes` | Scope names, or `*`                                                 |
| `repos`  | Origin repo names, or `*`                                           |
| `kinds`  | `go`, `python`, `proto`, `ui`, `migration`, `docs`, `test`, `deps`  |
| `branch` | `main` or `feature`                                                 |
| `dirty`  | `true` or `false`                                                   |
| `pr`     | `none`, `draft`, `open`, `changes_requested`, `approved`, `unknown` |
| `behind` | `true` or `false`                                                   |

Changed files include branch changes relative to the merge base, plus changes and untracked files in the worktree. Ahead and behind use the refs already available locally. `brain next --no-pr` and the session hook skip GitHub and use PR state `none`; an unavailable or inconclusive live lookup can return `unknown`. A flow with no signal fields can match even when it is unrelated to your request.

### Change a flow

- Say "Use sonnet for self-review." The `brain-next` skill edits the `model` field and shows the diff.
- Say "Add a step to prepare-pr: run the e2e tests." The skill edits the steps.
- Do a task that no flow covers. At the end, the skill offers to save it as a new flow with the signals that would have matched.

[flows/README.md](../flows/README.md) has every field.

## Third-party skills

The repo keeps every third-party skill once, in `.agents/skills/`, in the open Agent Skills format that Claude Code, Codex, and OpenCode all read. The install links them next to the brain skills. `brain-reviewer` reads the ones whose kind matches the diff. A kind is a type of changed file, the same values that flows use. `brain skills check` confirms each one is present. `brain skills add` installs only into `.agents/skills/`, so no copy lands in another tool folder.

The table gives examples by kind. Run `brain skills list` for the installed version's full inventory. The checkout uses [the third-party catalog](../skills/third-party.json) to select upstream skills and assign their kinds.

| Kind | Skills |
| --- | --- |
| `review` | `brain-tp-api-and-interface-design`, `brain-tp-doubt-driven-development`, `brain-tp-code-review-and-quality`, `brain-tp-security-and-hardening`, `brain-tp-code-simplification`, `brain-tp-source-driven-development`, `brain-tp-performance-optimization` |
| `go` | `brain-tp-deprecation-and-migration`, `brain-tp-observability-and-instrumentation`, `brain-tp-golang-code-style`, `brain-tp-golang-error-handling`, `brain-tp-golang-testing`, `brain-tp-golang-safety`, `brain-tp-golang-grpc`, `brain-tp-golang-performance`, `brain-tp-golang-observability`, `brain-tp-golang-security`, `brain-tp-golang-concurrency`, `brain-tp-golang-context` |
| `proto` | `brain-tp-api-and-interface-design`, `brain-tp-golang-grpc`, `brain-tp-protobuf` |
| `python` | `brain-tp-deprecation-and-migration`, `brain-tp-sqlalchemy-alembic-expert-best-practices-code-review`, `brain-tp-python-testing-patterns`, `brain-tp-fastapi-python` |
| `migration` | `brain-tp-sqlalchemy-alembic-expert-best-practices-code-review` |
| `test` | `brain-tp-vitest`, `brain-tp-python-testing-patterns`, `brain-tp-test-driven-development` |
| `ui` | `brain-tp-vercel-react-best-practices`, `brain-tp-vercel-composition-patterns`, `brain-tp-accessibility`, `brain-tp-web-design-guidelines`, `brain-tp-tanstack-query`, `brain-tp-tanstack-router`, `brain-tp-vitest`, `brain-tp-zod-validation`, `brain-tp-typescript-advanced-types`, `brain-tp-react-hook-form`, `brain-tp-frontend-design` |
| `workflow` | `brain-tp-using-agent-skills`, `brain-tp-retro`, `brain-tp-diagnosing-bugs`, `brain-tp-handoff`, `brain-tp-grilling`, `brain-tp-planning-and-task-breakdown`, `brain-tp-receiving-code-review`, `brain-tp-verification-before-completion`, `brain-tp-git-workflow-and-versioning`, `brain-tp-writing-for-agents`, `brain-tp-differential-review`, `brain-tp-requesting-code-review`, `brain-tp-ub-mode` |

`brain-reviewer` loads every kind except `workflow`. A `workflow` skill belongs to the flows that name it, so a review does not pay its context cost.

`brain-tp-web-design-guidelines` downloads its rules from GitHub each time it runs, so its rules can change between reviews.

Two internal skills help with skills: `brain-tp-find-skills` finds a third-party skill, and `brain-tp-skill-creator` writes and validates one. Say "Is there a skill for Go context cancellation?" or "Write a skill for our proto field numbers." A new skill goes to `skills/drafts/`.

Each release holds the third-party skills, and `brain update --apply` brings new copies. In a git checkout of the brain repo, add a skill to the catalog with `brain skills add owner/repo --skill NAME --kind KIND --apply`, and update the copies with `brain skills update --apply`.

## Commands

The agent runs these. You can run them too.

### Premises

| Command | What it does |
| --- | --- |
| `brain premise list [--repo NAME] [--scope NAME] [--status active\|candidate]` | Active premises with their scope, or candidates with `--status candidate`. `--scope ""` lists what a repo in no scope gets. |
| `brain scope [--cwd DIR]` | The scope, repo, owner, and scope root of a directory |
| `brain root` | The path of the brain files: the release folder, or the checkout |
| `brain version` | Print the installed build version |
| `brain home` | The path of the brain home: your config, premises, notes, and skills |
| `brain home migrate --from DIR [--apply]` | Copy the config, premises, notes, standing DoDs, and your flows and skills from an old checkout that kept them. It never overwrites a home file that you changed, and exits 1 on a conflict |
| `brain home starters [--apply]` | List the starter premises of the template that your home lacks, and skip one that you removed. `--apply` adds them as candidates |
| `brain home sync` | Commit each change under the top-level paths of `templates/home`, warn about other changed files, rebase the commits on `origin`, push them, and check the premises. Exits 1 with the steps when the home has no origin or a rebase conflict |
| `brain premise add TEXT --strength S --scope SCOPE --repo R [--id ID] [--source PATH] [--status candidate]` | Add a premise. Rejects a bad strength, an unknown scope, and text that looks like a secret. |
| `brain premise seen ID --repo R --origin correction\|defect [--date YYYY-MM-DD]` | Record one repeat of a rule |
| `brain premise promote ID` | Make a candidate active |
| `brain premise show ID` | One premise, then its body: the reason and the exceptions |
| `brain premise update ID [--text T] [--strength S] [--scope SCOPE] [--repo R]... [--source PATH] [--status active\|candidate]` | Change only the fields that you pass. Pass at least one. `--repo` replaces the repo list. |
| `brain premise rm ID` | Move a premise to `memory/dropped/` in the brain home |
| `brain premise search QUERY [--repo NAME] [--scope NAME] [--status active\|candidate]` | Literal text or ID search. Defaults to active and candidate; optional filters match `list`. |
| `brain premise stats` | Per active premise: applied, hits, rejected, and last use, with a flag: `unused`, `stale` (not applied in 90 days), `noisy` (rejected 2 times or more, and at least as often as applied), or `idle` (applied 10 times or more with no hit). Per candidate: repeats and last repeat, with a flag: `ready` (2 corrections or 3 defects on 2 distinct days or more) or `expired` (no repeat in 30 days). |
| `brain premise check` | Print each file in `memory/premises/` of the brain home that `add` would reject, with the reason, and exit 1. Print `ok: N premises` when every file is valid. `brain home sync` runs it. |

Pass at least one `--repo` when you add a premise. Use `--repo "*"` for every repo in its scope.

Updates and deletes keep the Markdown body and additional Obsidian metadata. If you reuse an ID, deletion keeps both archived versions in `memory/dropped/`.

`list`, `stats`, reviews, and the session hook skip a premise file that `add` would reject, such as a file with `status: Active` or with `repo:` in place of `repos:`. The session hook names each skipped file. Fix a field with `brain premise update`. `update` cannot replace the `seen` entries, so fix a bad `seen` entry by hand in the file. Then run `brain premise check`.

`brain premise stats` reads the `applied`, `hits`, and `rejected` lists in `memory/sessions/` of the brain home.

### Next steps

| Command | What it does |
| --- | --- |
| `brain next [--cwd DIR] [--json] [--no-pr] [--request TEXT]` | Repo state and the matching flows. With `--request` and a `decide` block, also the flow that the local decision model suggests |
| `brain flows` | Every flow with its model |
| `brain worktree list [--cwd DIR] [--json]` | Each worktree with its branch, state (`main`, `active`, `merged`, `gone`, `detached`, `prunable`), parent branch, ahead, behind, and uncommitted files |
| `brain dod path [--cwd DIR] [--task SLUG]` | The DoD file of the task. The task is `--task`, or the branch. The default branch, from `origin/HEAD` or else `main` and `master`, has no default task, so each `brain dod` command there exits 1 without `--task` and lists the DoDs. A detached HEAD uses `HEAD`, and a rebase keeps the branch under rebase. `--task` must be a valid branch name other than the default branch |
| `brain dod init [--cwd DIR] [--task SLUG] [--title TEXT] [--replace]` | Writes the DoD of the task from `templates/dod.md`, with the standing criteria of the repo. A sub-task of a feature branch, such as a merge of main, takes its own `--task`. `--replace` restarts the DoD of the same task |
| `brain dod list [--cwd DIR]` | The DoDs of the worktree, newest first: the date of the last change, the task, and the title |
| `brain dod status [--cwd DIR] [--state pending\|done\|archived] [--older-than DAYS]` | Lists active DoDs with their status by default. Filter by state or age since the last edit. A DoD is done when every criterion has valid evidence for the same historical tree |
| `brain dod archive [--cwd DIR] (--task SLUG \| --older-than DAYS)` | Moves a named DoD or a batch of old completed DoDs into the worktree's `brain-dod-archive` directory. Pending DoDs can be archived individually |
| `brain dod restore [--cwd DIR] --task SLUG` | Returns an archived DoD to the active list and reports a conflict if that task already has an active file |
| `brain dod reopen [--cwd DIR] --task SLUG` | Clears all check marks and retains prior evidence. Run the checks and review manual criteria to complete the reopened task |
| `brain dod lint [--cwd DIR] [--task SLUG] [--done]` | Checks that each criterion names an observable outcome, a check that can fail, and a concrete pass condition, and that the standing criteria are there. With `--done`, also checks that each criterion is checked, with evidence for the current code and the current check |
| `brain dod run [--cwd DIR] [--task SLUG]` | Runs command checks at the repo root and records evidence for the current tree. Check manual criteria yourself and record the result against the tree printed by `brain dod run`. |

### Workspace and skills

| Command | What it does |
| --- | --- |
| `brain workspace check` | The conflicts between the repos in the scope roots and the brain, read from disk now: `broken`, `version`, `collision`. Exit 1 when it prints a line. |
| `brain skills list` / `brain skills check` | List the third-party skill catalog and check that all catalog skills are present |
| `brain skills add SOURCE --skill NAME --kind KIND [--kind KIND] [--apply]` | Preview or add a third-party skill to the catalog in a checkout of the brain repo |
| `brain skills update [--apply]` | Preview or refresh the vendored third-party skills in a checkout of the brain repo |
| `brain skills sync` | Refresh the vendored skills and update the configured tool links from a checkout of the brain repo |
| `brain skills remove NAME [--apply]` | Preview or remove one catalog entry and its vendored copy in a checkout of the brain repo |
| `brain accept-skill NAME` | Move a draft to active and commit |
| `brain link-skills --target PATH [--apply]` | Link the brain and third-party skills into a tool path. Removes brain links to skills that are gone, and skips entries that another install owns. Prints `added`, `updated`, `unchanged`, `removed`, or `skipped` for each link. |
| `brain mcp` | Start the premise MCP server |
| `brain mcp check` | Start a fresh server over stdio and verify its code version, tool schemas, and shared premise store. This checks a new process, not a connection already held by an app. |
| `brain installed` | The install receipt: each skill, agent, command, MCP server, hook, and instruction block the install added |

### Install and update

| Command | What it does |
| --- | --- |
| `brain install [--dry-run] [--home DIR] [--home-repo URL] [--no-git-guard] [--no-codex] [--no-agy] [--no-lsp]` | Install or update the whole setup |
| `brain uninstall [--dry-run] [--remove-backups]` | Remove the setup. Keeps the brain files, the brain home, and the Chrome profile |
| `brain update [--apply]` | Show the current version and the latest release. With `--apply`, download and verify the latest release, switch `current` to it, keep the previous release, and run `brain install` again with the install options of the last install. In a git checkout, `--apply` runs `git pull --ff-only`, and you build and install the brain |
| `brain hook session-start [--format agy]` | Print the premises and the flows for the session hook |
| `brain chrome-mcp` | Start the Chrome MCP server with the Chrome profile of the brain |

`brain install` and `brain uninstall` take `--dry-run`, which prints the changes and writes nothing, and `--help`. `brain uninstall --remove-backups` also removes the `.brain-bak` copies of the config files. [Getting started](getting-started.md#2-install-once) lists the install options, and [Brain home](home.md) describes the setup and the sync of the home.

## MCP servers

| Server | Tools | Use |
| --- | --- | --- |
| `brain-premises` | `premise_list`, `premise_get`, `premise_search`, `premise_add`, `premise_update`, `premise_seen`, `premise_delete` | The same premise store and scope validation as the CLI. `premise_get` also returns the `body`: the reason and the exceptions. `premise_add` returns `repeat_of` for a possible repeat, or `repeat_error` when the local model fails. `premise_update` changes only the fields you pass. `premise_seen` records one repeat. |
| `chrome-devtools` | Browser control, screenshots, console, network | UI checks with the review Chrome profile, which keeps test logins. Use this user server, not `plugin:ecc:chrome-devtools`. |
| Engram | `mem_save`, `mem_search`, and more | The session log. `brain-harvest` reads it. The markdown notes stay the source for rules. |
| Atlassian | Jira and Confluence | No flow uses it now. |

The install registers `brain-premises` (`brain mcp`) and `chrome-devtools` (`brain chrome-mcp`) in Claude Code and Codex, with the path of `~/.local/bin/brain`. OpenCode reads them from dotfiles: [the snippet files](../mcp/snippets/) show the same servers for that manual setup. The install does not register the optional Obsidian MCP. [Its setup notes](../mcp/snippets/obsidian.md) describe the manual setup.

## Hooks and settings

| Piece | What it does |
| --- | --- |
| Git confirmation rules in `~/.claude/settings.json` | Commit, push, hard reset, clean, forced branch delete, and `brain home sync` ask before they run, so the premises about commit and push hold even when the model misses them. The install adds the rules and the uninstall removes them. |
| Deny rule `mcp__plugin_ecc_chrome-devtools` in `~/.claude/settings.json` | Claude Code refuses the tools of the ecc plugin server `chrome-devtools`, so a UI check uses the user server with the Chrome profile and the screenshot folder of the scope. The install adds the rule and the uninstall removes it. |
| Session premises hook | The install writes it for Claude Code, Codex, OpenCode, and agy from [hooks/catalog.json](../hooks/catalog.json). In any git repo, it prints the scope, the premises of that scope, the three best flows, the browser server and the screenshot folder of the scope, and each invalid premise file that it did not apply. It skips the pull-request lookup, and it starts `git pull --ff-only` of the brain home without a wait, so it stays fast. In a git checkout of the brain repo, it also says when the checkout is behind origin, by the refs of the last fetch, and asks you to run `brain update --apply`. Codex skips a new hook until you trust it in `/hooks`. |
| `.claude/settings.json` in this repo | Allows the read-only premise commands and the tests. Asks before `git commit`, `git push`, and a premise delete. |

## Files and notes

These paths are in the brain home, except `templates/`, which is in the brain repo. [templates/home/README.md](../templates/home/README.md) describes the whole home.

| Path | Holds | Written by |
| --- | --- | --- |
| `memory/premises/` | Active and candidate premises, each with its `scope` | `brain premise add`, `premise_add` |
| `memory/dropped/` | Removed premises | `brain premise rm` |
| `memory/decisions/` | Decision notes | `brain-learn`, `brain-harvest` |
| `memory/patterns/` | Links from premises to a draft skill | `brain-garden` |
| `memory/sessions/` | One note per review | `brain-reviewer` |
| `memory/workspace/` | Audit notes | `brain-workspace-audit` |
| `templates/` | Shapes for each note | You and the skills |

The git repo of the brain home keeps active and candidate premises of every scope in `memory/premises/`, the decision notes in `memory/decisions/`, the dropped premises in `memory/dropped/`, and the `.gitkeep` files that preserve the folder layout. Other memory files stay local: sessions and screenshots, draft patterns, workspace audits, and split plans. New memory folders are local by default.

The `source` of a premise names a decision note that git keeps, so a fresh clone can read the reason for each rule. A dropped premise reaches every clone, so a restore works on any machine. A fresh clone has no review history or usage counts, because sessions stay local.

Obsidian can open the brain home as a vault. Add and remove premises with the CLI or the MCP server, not by hand, because the tools check the id, the strength, and secrets.

## Overlaps to know

- The skill `brain-reviewer` and the agent `brain-reviewer` are one review. The skill is the entry point, and the agent does the work.

## Learn it in a week

| Day   | Try this                                                                            |
| ----- | ----------------------------------------------------------------------------------- |
| 1     | Open a repo and read what the session hook prints. Say "What should I do next?"     |
| 2     | On a feature branch, say "Review this diff." Reject one finding and state the rule. |
| 3     | Say "Split this branch into PRs." Read the plan before you approve it.              |
| 4     | Say "Which of my corrections are not premises yet?" Approve the useful rows.        |
| 5     | In this repo, say "What should I do next?" and run `brain-care`.                    |
| Later | When you repeat a task twice, ask the `brain-next` skill to save it as a flow.      |
