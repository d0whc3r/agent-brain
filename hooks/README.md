# Hooks

The install registers every row in [catalog.json](catalog.json). You do not edit `~/.claude`, `~/.codex`, `~/.config/opencode`, or `~/.gemini/config/plugins` by hand. Run `brain install` after you add a row. Run `brain uninstall` to remove the rows.

Each row has an `id`. The same id can have one row per tool. The marker in a command is `hook session-start`. The installer removes an old row with that marker, or with the marker of the earlier node hook, before it writes the new command, so a second install does not duplicate it.

| Tool | Where the install writes | What runs |
| --- | --- | --- |
| Claude Code | `~/.claude/settings.json` | `SessionStart` runs `brain hook session-start` |
| Codex | `~/.codex/hooks.json` | The same command. Codex skips it until you trust it in `/hooks` |
| agy | `~/.gemini/config/plugins/brain`, a link to the generated plugin in `.agents/linked/agy-plugin/brain` | `hooks.json` of the plugin runs `brain hook session-start --format agy`, which wraps the same text in an `injectSteps` system message |
| OpenCode | a link in `~/.config/opencode/plugins/` | `hooks/opencode/session-premises.js` adds the same text before each model call |

The command stays stable. Codex ties trust to the hook definition. A changed command asks for trust again.

The hook fails open. A lookup error does not stop the session. The hook skips the pull-request lookup, so it stays fast. It prints nothing outside a git repo.

OpenCode has no `SessionStart` event. The plugin reads `session.location.directory` and runs the same command. It caches that text until `memory/premises/` of the brain home changes. The install links the plugin only when `~/.config/opencode` already exists. It does not edit `opencode.json`, because that file can be a link into dotfiles.

Do not put a hook file in a team repository. These hooks are user-level, so they apply in every repo you open.

## Add a hook

1. Add a `brain hook` subcommand in `internal/hook/` that reads JSON on stdin and exits 0 when it has nothing to say.
2. Add one catalog row per tool. Use `"${BRAIN_BIN}"` for the brain command and `"${BRAIN_ROOT}/..."` for a brain file, in double quotes, because a path can hold a space. Give an OpenCode row `plugin` and `linkName`. The agy row goes into the plugin that `brain install` writes, not into a config file.
3. Keep the command free of network calls that it waits for. A context hook fails open. A guard hook must deny, not rewrite the command.
4. Add a `go test` case with a JSON fixture.
5. Build the brain with `go build -o brain ./cmd/brain`, and run `./brain install`. For Codex, trust the new hook once in `/hooks`.
