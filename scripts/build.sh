#!/usr/bin/env bash
set -euo pipefail

root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
mkdir -p "$root/bin"
go build -trimpath -o "$root/bin/herdr-worktree-guard" "$root/cmd/herdr-worktree-guard"
