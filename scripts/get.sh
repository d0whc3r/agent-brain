#!/usr/bin/env bash
# Download and install the agent brain. Run it with:
#
#   curl -fsSL https://d0whc3r.github.io/agent-brain/install.sh | bash
#
# Usage: get.sh [--yes] [--dir DIR] [--home DIR] [--home-repo URL] [--help] [-- INSTALL_OPTIONS]
#
#   --yes            take the default answer to each question, and apply with no dry run
#   --dir DIR        clone the brain repo into DIR (default: ~/.local/share/agent-brain/repo)
#   --home DIR       keep the brain home in DIR
#   --home-repo URL  clone the brain home from your private git repo
#   --help           print this help
#   -- OPTIONS       pass the rest to scripts/install.sh, such as -- --no-lsp
#
# It checks git and node 24, clones the repo or pulls an existing checkout, asks where to put
# the brain home and which tools to set up, and runs scripts/install.sh with those answers.
# It reads the answers from the terminal, so it works through curl | bash.
#
# Environment:
#   BRAIN_REPO_URL  the repo to clone (default: https://github.com/d0whc3r/agent-brain.git)
#   BRAIN_TTY       the file to read answers from (default: /dev/tty)
set -euo pipefail

repo_url="${BRAIN_REPO_URL:-https://github.com/d0whc3r/agent-brain.git}"
yes=0
dir=''
home_dir=''
home_repo=''
pass=()

say() { printf '%s\n' "$*"; }
fail() {
  printf '✗ %s\n' "$*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Usage: get.sh [--yes] [--dir DIR] [--home DIR] [--home-repo URL] [--help] [-- INSTALL_OPTIONS]

  --yes            take the default answer to each question, and apply with no dry run
  --dir DIR        clone the brain repo into DIR (default: ~/.local/share/agent-brain/repo)
  --home DIR       keep the brain home in DIR
  --home-repo URL  clone the brain home from your private git repo
  --help           print this help
  -- OPTIONS       pass the rest to scripts/install.sh, such as -- --no-lsp
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --yes | -y) yes=1 ;;
    --dir | --home | --home-repo)
      [ "$#" -ge 2 ] || fail "option $1 needs a value"
      case "$1" in
        --dir) dir="$2" ;;
        --home) home_dir="$2" ;;
        *) home_repo="$2" ;;
      esac
      shift
      ;;
    --help | -h)
      usage
      exit 0
      ;;
    --)
      shift
      pass=("$@")
      break
      ;;
    *) fail "unknown option: $1. Run with --help to list the options." ;;
  esac
  shift
done

# fix_for prints the command that installs a missing tool on this system.
fix_for() {
  if [ "$(uname -s)" = Darwin ] && command -v brew >/dev/null 2>&1; then
    say "brew install $1"
  elif command -v apt-get >/dev/null 2>&1; then
    say "sudo apt-get install $1"
  else
    say "the package manager of your system"
  fi
}

if ! command -v git >/dev/null 2>&1; then
  fail "git not found. Install it with: $(fix_for git)"
fi
if ! command -v node >/dev/null 2>&1; then
  fail "node not found. Install node 24 or later with: $(fix_for node)"
fi
major="$(node -p 'process.versions.node.split(".")[0]')"
if [ "$major" -lt 24 ]; then
  fail "node 24 or later is required. Found $(node --version). Update it with: $(fix_for node)"
fi

# curl | bash gives the script to bash on stdin, so the answers come from the terminal.
if [ "$yes" -eq 0 ]; then
  exec 3<"${BRAIN_TTY:-/dev/tty}" ||
    fail "No terminal to ask in. Run with --yes, or download the script and run it in a terminal."
fi

# ask prints the question, reads one answer, and prints the default when the answer is empty.
ask() {
  local answer=''
  if [ "$yes" -eq 1 ]; then
    say "$2"
    return
  fi
  printf '%s [%s]: ' "$1" "$2" >&2
  IFS= read -r answer <&3 || true
  say "${answer:-$2}"
}

# confirm asks a yes or no question. The default is yes.
confirm() {
  case "$(ask "$1 (Y/n)" Y)" in
    [Nn]*) return 1 ;;
    *) return 0 ;;
  esac
}

expand() {
  case "$1" in
    \~) say "$HOME" ;;
    \~/*) say "$HOME/${1#\~/}" ;;
    *) say "$1" ;;
  esac
}

default_home="$HOME/.local/share/agent-brain/home"
if [ -z "$dir" ]; then
  dir="$(ask "Folder for the brain repo" "$HOME/.local/share/agent-brain/repo")"
fi
dir="$(expand "$dir")"
if [ -z "$home_dir" ]; then
  home_dir="$(ask "Folder for your brain home (your rules and notes)" "$default_home")"
fi
home_dir="$(expand "$home_dir")"

args=()
if [ "$home_dir" != "$default_home" ]; then
  args+=(--home "$home_dir")
fi
# A home repo fills only a new home. install.sh never changes a home that exists.
if [ -z "$home_repo" ] && [ -z "$(ls -A "$home_dir" 2>/dev/null)" ]; then
  home_repo="$(ask "Git URL of your private brain home repo, or - for a new home" -)"
fi
if [ -n "$home_repo" ] && [ "$home_repo" != - ]; then
  args+=(--home-repo "$home_repo")
fi
if [ -d "$HOME/.codex" ] && ! confirm "Set up Codex?"; then
  args+=(--no-codex)
fi
if [ -d "$HOME/.gemini" ] && ! confirm "Set up agy (Antigravity CLI)?"; then
  args+=(--no-agy)
fi
if ! confirm "Add the code intelligence plugin and its language servers?"; then
  args+=(--no-lsp)
fi
if ! confirm "Ask before git commit, push, and destructive git commands?"; then
  args+=(--no-git-guard)
fi
args+=(${pass[@]+"${pass[@]}"})

if [ -d "$dir/.git" ] && [ -f "$dir/scripts/install.sh" ]; then
  say "Updating the brain repo in $dir"
  git -C "$dir" pull --ff-only --quiet ||
    fail "git pull in $dir failed. Commit or stash your changes there, then run this again."
elif [ -n "$(ls -A "$dir" 2>/dev/null)" ]; then
  fail "$dir exists and is not a brain checkout. Pick another folder with --dir."
else
  say "Cloning the brain repo into $dir"
  mkdir -p "$(dirname "$dir")"
  git clone --quiet "$repo_url" "$dir"
fi

install="$dir/scripts/install.sh"
if [ "$yes" -eq 0 ] && confirm "Show what changes before you apply it?"; then
  bash "$install" --dry-run ${args[@]+"${args[@]}"}
  if ! confirm "Apply these changes?"; then
    say "Nothing installed. Run $install to install later."
    exit 0
  fi
fi
exec bash "$install" ${args[@]+"${args[@]}"}
