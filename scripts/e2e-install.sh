#!/usr/bin/env bash
# Install a GoReleaser snapshot with get.sh into a scratch HOME, then run the installed brain
# there. It builds dist/ with goreleaser when goreleaser is installed, and else reuses dist/.
# It runs with a clean environment and PATH=/usr/bin:/bin, so it touches no real HOME and no
# real agent tool.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

if command -v goreleaser >/dev/null 2>&1; then
  goreleaser release --snapshot --clean >/dev/null
fi
if [ ! -f dist/checksums.txt ]; then
  echo "no dist/checksums.txt. Install goreleaser, or run goreleaser release --snapshot --clean." >&2
  exit 1
fi

scratch="$(cd "$(mktemp -d)" && pwd -P)"
trap 'command rm -rf "$scratch"' EXIT
home="$scratch/home"
mkdir -p "$home"

in_home() {
  env -i HOME="$home" PATH="$home/.local/bin:/usr/bin:/bin" TERM=dumb NO_COLOR=1 "$@"
}

in_home BRAIN_DOWNLOAD_URL="file://$root/dist" bash scripts/get.sh --yes -- --no-lsp
in_home brain premise list
in_home brain mcp check
echo "e2e ok"
