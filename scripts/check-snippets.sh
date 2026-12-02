#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

fail() {
  printf '%s\n' "$1" >&2
  exit 1
}

chrome="templates/home/mcp/chrome-devtools.json"
if [ ! -f "$chrome" ]; then
  fail "missing $chrome"
fi

need() {
  local text="$1"
  if ! grep -F -q -e "$text" "$chrome"; then
    fail "$chrome is missing: $text"
  fi
}

need "--no-usage-statistics"
need "--redact-network-headers"
# The snippet holds the literal ${HOME} and ${SCOPE}.
# shellcheck disable=SC2016
need '${HOME}/.local/share/agent-brain/chrome-profiles/${SCOPE}'

if grep -F -q -e "--isolated" "$chrome"; then
  fail "$chrome contains --isolated"
fi

if grep -F -q -e "--autoConnect" "$chrome"; then
  fail "$chrome contains --autoConnect"
fi

# The snippets run the brain binary, not node.
for snippet in mcp/snippets/*.json; do
  if grep -q '"node' "$snippet"; then
    fail "$snippet runs node. Run the brain binary."
  fi
done

if git ls-files --error-unmatch -- mcp/snippets/obsidian.key >/dev/null 2>&1; then
  fail "mcp/snippets/obsidian.key is tracked by git"
fi

echo "snippets ok"
