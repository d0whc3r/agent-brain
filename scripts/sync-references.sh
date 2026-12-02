#!/usr/bin/env bash
set -euo pipefail

# npx skills copies only the skill folder. Skills from addyosmani/agent-skills link
# ../../references/<file>.md, which resolves to .agents/references/ in this repo.
# This script downloads each linked file from that repo. With --check, it downloads nothing,
# and fails when a linked file is missing. scripts/check-skills.sh runs it that way.

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

check=0
if [ "${1:-}" = --check ]; then
  check=1
fi
base='https://raw.githubusercontent.com/addyosmani/agent-skills/main/references'
if [ "$check" -eq 0 ]; then
  mkdir -p .agents/references
fi
for name in $(grep -rhoE '\.\./\.\./references/[a-z-]+\.md' .agents/skills | sed 's#.*/##' | sort -u); do
  if [ "$check" -eq 1 ]; then
    if [ ! -f ".agents/references/$name" ]; then
      printf 'missing .agents/references/%s: run scripts/sync-references.sh\n' "$name" >&2
      exit 1
    fi
    continue
  fi
  if ! curl -fsSL "$base/$name" -o ".agents/references/$name"; then
    printf 'download failed: %s/%s\n' "$base" "$name" >&2
    exit 1
  fi
  printf 'synced .agents/references/%s\n' "$name"
done
