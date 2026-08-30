#!/usr/bin/env bash
set -euo pipefail

root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
mkdir -p "$root/bin"
go build -trimpath -o "$root/bin/herdr-worktree-guard" "$root/cmd/herdr-worktree-guard"

install_dir="${HERDR_WORKTREE_GUARD_CLI_INSTALL_DIR:-$HOME/.local/bin}"
target="$install_dir/herdr-worktree-guard"
marker="$target.sha256"
mkdir -p "$install_dir"

if [[ -e "$target" ]]; then
  if [[ ! -f "$marker" ]]; then
    printf 'refusing to overwrite unowned file: %s\n' "$target" >&2
    exit 1
  fi
  expected="$(<"$marker")"
  actual="$(sha256sum "$target" | cut -d ' ' -f 1)"
  if [[ "$expected" != "$actual" ]]; then
    printf 'refusing to overwrite modified file: %s\n' "$target" >&2
    exit 1
  fi
fi

temporary="$target.tmp.$$"
trap 'rm -f -- "$temporary"' EXIT
install -m 0755 "$root/bin/herdr-worktree-guard" "$temporary"
mv -f -- "$temporary" "$target"
sha256sum "$target" | cut -d ' ' -f 1 >"$marker.tmp.$$"
mv -f -- "$marker.tmp.$$" "$marker"
