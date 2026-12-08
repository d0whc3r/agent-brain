# Contributing

Set up the Go toolchain, run the checks before a commit, and pick the commit type that sets the release version.

## Setup

You need git, Go at the version in `go.mod`, Node, and pnpm. pnpm runs the checks of the `check` script.

```bash
git clone https://github.com/d0whc3r/agent-brain.git
cd agent-brain
pnpm install
go build -o brain ./cmd/brain
./brain install
```

`brain root` is this checkout when the `brain` binary sits in it, or when `BRAIN_ROOT` names it. Build again and run `./brain install` after each change that the install reads, such as a skill, a hook row, or an MCP snippet. `brain update --apply` in a checkout runs `git pull --ff-only` and prints the same build steps.

`brain skills add`, `update`, `sync`, and `remove` work only in a checkout. They change `skills/third-party.json`, `skills-lock.json`, and `.agents/skills/`, and the next release ships the new copies.

## Checks

Before a commit, run:

```bash
go test ./...
pnpm run check
```

`go test ./...` tests the `brain` binary. `pnpm run check` runs the `check` script of `package.json`: `gofmt`, `go vet`, the Go tests, the brain self-checks (`brain mcp check`, `brain premise check`, and `brain skills check`), `oxfmt`, and the doc scripts in `scripts/`. `pnpm run fmt` formats the Markdown, with one line per paragraph. `.editorconfig` sets the indent, the line ending, and the line width for editors and for oxfmt. [AGENTS.md](AGENTS.md) holds the repo rules.

### Preview the website

Edit the landing in `site/` and the guides in `docs/` and `flows/README.md`. `site-docs/pages.mjs` lists the Markdown pages that Starlight publishes. `pnpm run docs:build` builds the landing, docs, search index, and installer into `dist/pages/` for GitHub Pages.

To preview the full build at its project path, run these commands with Python 3 installed:

```bash
pnpm run docs:build
mkdir -p dist/preview
ln -sfn ../pages dist/preview/agent-brain
python3 -m http.server 4321 --bind 127.0.0.1 --directory dist/preview
```

Open `http://127.0.0.1:4321/agent-brain/` and follow **Docs**. Run the build again after changing a source file to refresh the pages and search index.

## Releases

The version is the git tag `v<version>`, and it follows [semver](https://semver.org). GoReleaser writes it from the tag into the `brain` binary, and the `brain-premises` server reports it as `<version>+<commit>`.

[release-please](https://github.com/googleapis/release-please) reads the Conventional Commits on `master`. On each push, it opens or updates a release pull request. That pull request sets the next version in `.release-please-manifest.json`, and adds the changes to `CHANGELOG.md`. Merge it to tag the release as `v<version>` and to publish a GitHub release. GoReleaser then adds an archive for each OS and arch, `agent-brain_<version>_<os>_<arch>.tar.gz`, and `checksums.txt` to that release. The installer and `brain update` download these archives.

The tool contract of the MCP server is the public API. Pick the commit type from this table:

| Change | Commit | Bump |
| --- | --- | --- |
| Remove or rename a tool or a field, add a required field, or change what a field means | `feat!:` or a `BREAKING CHANGE:` footer | major |
| Add a tool, an optional field, a CLI command, or a skill | `feat:` | minor |
| Fix a defect, or the text of a tool description or of the server instructions | `fix:` | patch |

Before 1.0.0, a breaking change bumps the minor version. A `docs:`, `chore:`, or `ci:` commit alone makes no release.

The workflow needs "Allow GitHub Actions to create and approve pull requests" under Settings > Actions > General. The release pull request does not start `ci.yml`, because GitHub starts no workflow for a pull request that `GITHUB_TOKEN` opens. The merge to `master` starts it.
