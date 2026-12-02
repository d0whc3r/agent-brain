#!/usr/bin/env bash
# Download and install the agent brain. Run it with:
#
#   curl -fsSL https://d0whc3r.github.io/agent-brain/install.sh | bash
#
# Usage: get.sh [--yes] [--home DIR] [--home-repo URL] [--help] [-- INSTALL_OPTIONS]
#
#   --yes            take the default answer to each question, and apply with no dry run
#   --home DIR       keep the brain home in DIR
#   --home-repo URL  clone the brain home from your private git repo
#   --help           print this help
#   -- OPTIONS       pass the rest to brain install, such as -- --no-lsp
#
# It checks git and npx, downloads the release archive for this OS and arch, checks its sha256,
# unpacks it into ~/.local/share/agent-brain/releases/<version>, asks where to put the brain
# home and which tools to set up, and runs brain install with those answers. It reads the
# answers from the terminal, so it works through curl | bash.
#
# Environment:
#   BRAIN_RELEASES_URL  the GitHub API URL of the release
#                       (default: https://api.github.com/repos/d0whc3r/agent-brain/releases/latest)
#   BRAIN_DOWNLOAD_URL  a folder URL that holds the archive and checksums.txt, used instead of
#                       BRAIN_RELEASES_URL, such as file:///path/to/dist
#   BRAIN_TTY           the file to read answers from (default: /dev/tty)
set -euo pipefail

releases_url="${BRAIN_RELEASES_URL:-https://api.github.com/repos/d0whc3r/agent-brain/releases/latest}"
yes=0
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
Usage: get.sh [--yes] [--home DIR] [--home-repo URL] [--help] [-- INSTALL_OPTIONS]

  --yes            take the default answer to each question, and apply with no dry run
  --home DIR       keep the brain home in DIR
  --home-repo URL  clone the brain home from your private git repo
  --help           print this help
  -- OPTIONS       pass the rest to brain install, such as -- --no-lsp
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --yes | -y) yes=1 ;;
    --home | --home-repo)
      [ "$#" -ge 2 ] || fail "option $1 needs a value"
      case "$1" in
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

for tool in git curl tar; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    fail "$tool not found. Install it with: $(fix_for "$tool")"
  fi
done
if ! command -v npx >/dev/null 2>&1; then
  printf '! %s\n' "npx not found, so the chrome-devtools MCP server and the third-party skills cannot run. Install node with: $(fix_for node)" >&2
fi

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) fail "unsupported OS: $(uname -s). The brain runs on macOS and Linux." ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) fail "unsupported CPU: $(uname -m). The brain runs on amd64 and arm64." ;;
esac

# curl | bash gives the script to bash on stdin, so the answers come from the terminal.
if [ "$yes" -eq 0 ]; then
  exec 3<"${BRAIN_TTY:-/dev/tty}" ||
    fail "No terminal to ask in. Run with --yes, or download the script and run it in a terminal."
fi

tmp="$(mktemp -d)"
trap 'command rm -rf "$tmp"' EXIT

# Find the archive name and the URLs of the archive and checksums.txt.
if [ -n "${BRAIN_DOWNLOAD_URL:-}" ]; then
  base="${BRAIN_DOWNLOAD_URL%/}"
  sums_url="$base/checksums.txt"
  curl -fsSL "$sums_url" -o "$tmp/checksums.txt" || fail "cannot download $sums_url"
  name="$(grep -o "agent-brain_[^ ]*_${os}_${arch}\.tar\.gz" "$tmp/checksums.txt" | head -n 1 || true)"
  [ -n "$name" ] || fail "$sums_url names no archive for ${os}_${arch}"
  archive_url="$base/$name"
else
  curl -fsSL "$releases_url" -o "$tmp/release.json" || fail "cannot read the release from $releases_url"
  tag="$(sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' "$tmp/release.json" | head -n 1)"
  [ -n "$tag" ] || fail "the release at $releases_url has no tag"
  name="agent-brain_${tag#v}_${os}_${arch}.tar.gz"
  # asset prints the download URL of the release asset named $1.
  asset() { grep -o "\"browser_download_url\": *\"[^\"]*/$1\"" "$tmp/release.json" | sed 's/.*"\([^"]*\)"$/\1/' | head -n 1 || true; }
  archive_url="$(asset "$name")"
  sums_url="$(asset checksums.txt)"
  if [ -z "$archive_url" ] || [ -z "$sums_url" ]; then
    fail "release $tag has no $name or checksums.txt"
  fi
  curl -fsSL "$sums_url" -o "$tmp/checksums.txt" || fail "cannot download $sums_url"
fi
version="${name#agent-brain_}"
version="${version%_"${os}"_"${arch}".tar.gz}"

say "Downloading the agent brain $version for ${os}_${arch}"
curl -fsSL "$archive_url" -o "$tmp/$name" || fail "cannot download $archive_url"
want="$(awk -v n="$name" '$2 == n || $2 == "*" n { print $1 }' "$tmp/checksums.txt")"
if command -v sha256sum >/dev/null 2>&1; then
  got="$(sha256sum "$tmp/$name" | cut -d ' ' -f 1)"
else
  got="$(shasum -a 256 "$tmp/$name" | cut -d ' ' -f 1)"
fi
if [ -z "$want" ] || [ "$want" != "$got" ]; then
  fail "checksum mismatch for $name: want ${want:-none}, got $got"
fi

release="$HOME/.local/share/agent-brain/releases/$version"
mkdir -p "$tmp/unpack" "$(dirname "$release")"
tar -xzf "$tmp/$name" -C "$tmp/unpack"
[ -x "$tmp/unpack/brain" ] || fail "$name has no brain binary"
command rm -rf "$release"
mv "$tmp/unpack" "$release"
command rm -rf "$tmp"
say "Unpacked the brain into $release"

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
if [ -z "$home_dir" ]; then
  home_dir="$(ask "Folder for your brain home (your rules and notes)" "$default_home")"
fi
home_dir="$(expand "$home_dir")"

args=()
if [ "$home_dir" != "$default_home" ]; then
  args+=(--home "$home_dir")
fi
# A home repo fills only a new home. brain install never changes a home that exists.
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

brain="$release/brain"
if [ "$yes" -eq 0 ] && confirm "Show what changes before you apply it?"; then
  "$brain" install --dry-run ${args[@]+"${args[@]}"}
  if ! confirm "Apply these changes?"; then
    say "Nothing installed. Run $brain install to install later."
    exit 0
  fi
fi
exec "$brain" install ${args[@]+"${args[@]}"}
