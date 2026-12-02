#!/usr/bin/env bash
# Compares the Go brain with the JS brain on a fixture home and a fixture repo.
# JS_ROOT names a checkout with the JS CLI (default: ../agent-brain on master).
# Prints "parity ok" and exits 0 when each command prints the same output and exit code.
set -euo pipefail

root=$(cd -P "$(dirname "$0")/.." && pwd)
js_root=$(cd -P "${JS_ROOT:-$root/../agent-brain}" && pwd)
tmp=$(mktemp -d)
tmp=$(cd -P "$tmp" && pwd)
trap 'rm -rf "$tmp"' EXIT

(cd "$root" && go build -o "$tmp/brain" ./cmd/brain)

# Keep the real HOME, git config, and gh out of the run.
export HOME="$tmp/user"
export GIT_CONFIG_NOSYSTEM=1 GIT_AUTHOR_NAME=parity GIT_AUTHOR_EMAIL=parity@example.com
export GIT_COMMITTER_NAME=parity GIT_COMMITTER_EMAIL=parity@example.com
export GIT_AUTHOR_DATE=2026-01-01T00:00:00Z GIT_COMMITTER_DATE=2026-01-01T00:00:00Z
export BRAIN_HOME="$tmp/home"
mkdir -p "$HOME" "$tmp/stub"
printf '#!/bin/sh\nexit 1\n' >"$tmp/stub/gh"
chmod +x "$tmp/stub/gh"
export PATH="$tmp/stub:$PATH"

# Fixture home: the template, one scope, a scoped premise, a candidate, and a home flow.
cp -R "$root/templates/home" "$BRAIN_HOME"
repo="$tmp/work/demo"
cat >"$BRAIN_HOME/brain.config.json" <<EOF
{ "scopes": { "work": { "description": "Work repos", "owners": ["acme"], "roots": ["$tmp/work"] } } }
EOF
premise() {
  cat >"$BRAIN_HOME/memory/premises/$1.md" <<EOF
---
id: $1
text: "$2"
strength: $3
scope: "$4"
repos:
  - "*"
status: $5
source: ""
---

Why: parity fixture.
EOF
}
premise work-tests-first "Write the test before the fix in work repos." always work active
premise no-console-log "Never leave console.log in a commit." never "*" active
premise prefer-small-prs "Prefer pull requests under 400 lines." prefer "*" candidate
mkdir -p "$BRAIN_HOME/flows"
cat >"$BRAIN_HOME/flows/parity-flow.md" <<'EOF'
---
name: parity-flow
description: A home flow for the parity check.
branch: feature
changes: true
---

1. Check parity.
EOF

# Fixture repo: a main commit, a feature branch, and an uncommitted change.
mkdir -p "$repo"
git -C "$repo" init -q -b main
echo one >"$repo/a.txt"
git -C "$repo" add a.txt
git -C "$repo" commit -qm init
git -C "$repo" checkout -qb feat/parity
echo two >>"$repo/a.txt"

# Two more repos in the scope root, each with a changed copy of a vendored skill and a broken
# skill link. brain workspace check reports the one with an origin, and skips the one without.
for name in other no-origin; do
  mkdir -p "$tmp/work/$name/.agents/skills/using-agent-skills"
  git -C "$tmp/work/$name" init -q -b main
  echo changed >"$tmp/work/$name/.agents/skills/using-agent-skills/SKILL.md"
  ln -s "$tmp/missing" "$tmp/work/$name/.agents/skills/gone"
done
git -C "$tmp/work/other" remote add origin git@github.com:acme/other.git

# Fixture receipt for brain installed.
mkdir -p "$HOME/.local/share/agent-brain"
printf 'root\t%s\t0.0.0\nskills\tbrain-next\t%s/.claude/skills/brain-next\nmcp\tbrain-premises\tcodex\n' \
  "$tmp/release" "$HOME" >"$HOME/.local/share/agent-brain/installed.txt"

# normalize maps each side's brain root to <ROOT>, the one path PARITY.md files accept as different.
# The Go usage text adds the install, uninstall, hook, and version lines (internal/dod and internal/premise
# PARITY.md), so those lines are dropped from both sides.
normalize() {
  sed -e "s#$2#<ROOT>#g" "$1" | grep -vE '^  brain (install|uninstall|hook session-start|version)( |$)' || true
}

run() {
  local side=$1 out=$2
  shift 2
  if [ "$side" = go ]; then
    (cd "$repo" && BRAIN_ROOT="$root" "$tmp/brain" "$@") >"$out.stdout" 2>"$out.stderr" && echo 0 >"$out.code" || echo $? >"$out.code"
  else
    (cd "$repo" && BRAIN_ROOT="$js_root" node "$js_root/bin/brain.mjs" "$@") >"$out.stdout" 2>"$out.stderr" && echo 0 >"$out.code" || echo $? >"$out.code"
  fi
}

failed=0
compare() {
  local name="$*" go="$tmp/out/go" js="$tmp/out/js"
  mkdir -p "$tmp/out"
  run go "$go" "$@"
  run js "$js" "$@"
  for f in stdout stderr code; do
    normalize "$go.$f" "$root" >"$go.$f.n"
    normalize "$js.$f" "$js_root" >"$js.$f.n"
    if ! diff -u --label "js $name ($f)" --label "go $name ($f)" "$js.$f.n" "$go.$f.n"; then
      failed=1
    fi
  done
}

compare premise list
compare premise list --status active
compare premise list --status candidate
compare premise list --scope work --repo demo
compare premise show work-tests-first
compare premise search tests
compare premise stats
compare premise check
compare scope
compare next
compare next --json
compare flows
compare worktree list
compare workspace check
compare skills list
compare installed
compare dod bogus

# dod init: each side writes the DoD of the branch, and the files must match.
compare dod path
gitdir=$(git -C "$repo" rev-parse --absolute-git-dir)
run js "$tmp/out/js-init" dod init --title "Parity task"
mv "$gitdir/brain-dod" "$tmp/dod-js"
run go "$tmp/out/go-init" dod init --title "Parity task"
for f in stdout stderr code; do
  diff -u <(normalize "$tmp/out/js-init.$f" "$js_root") <(normalize "$tmp/out/go-init.$f" "$root") || failed=1
done
diff -ru "$tmp/dod-js" "$gitdir/brain-dod" || failed=1
compare dod list
compare dod lint
compare dod lint --done

if [ "$failed" -ne 0 ]; then
  exit 1
fi
echo "parity ok"
