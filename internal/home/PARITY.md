# Parity of internal/home with lib/home.mjs and lib/update.mjs

`brain home`, `brain home starters`, `brain home migrate` (dry run and the missing `--from` case), and `brain home sync` print the same output and exit with the same code as `node bin/brain.mjs`. The check ran on scratch homes with a bare origin: first push, a second clone, pull, `.env` warning, rebase conflict, a second run during the rebase, and no origin.

## Accepted differences

- `brain home sync` also refuses a home that holds a brain release: a regular file `brain` next to `flows/` and `templates/`. It prints `DIR is a brain release, not a brain home. Pass the home path.` and exits 1. Node prints `DIR is not a git repo...` for such a folder.
- `copyFile` writes the mode of the source file. Node `copyFile` does the same on macOS and Linux.
- `brain update` in a release install asks the GitHub API for the latest release (`BRAIN_RELEASES_URL` overrides the URL). It prints `current X, latest Y`, `notes: HEADLINE`, and `run brain update --apply` or `up to date with Y`. `--apply` verifies the sha256 of `agent-brain_<version>_<os>_<arch>.tar.gz` against `checksums.txt`, extracts it into `~/.local/share/agent-brain/releases/<version>`, switches the `current` link, keeps only the new and the previous release, prints `switched to Y`, and runs `<new>/brain install`.
- `brain update` in a git checkout (a `.git` in the brain root) keeps the report and the refusals of `lib/update.mjs`. After `git pull --ff-only` it prints `pulled N commits from BASE. Build and install the brain:` and the `go build -o brain ./cmd/brain` and `./brain install` steps. It does not run `scripts/install.sh` and does not print the MCP restart line, because the MCP version hash of `lib/mcp.mjs` does not exist in Go.
- The install receipt records no install flags, so `brain update --apply` runs `brain install` with no flags.
