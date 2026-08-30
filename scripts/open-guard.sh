#!/usr/bin/env bash
set -euo pipefail

exec herdr plugin pane open \
  --plugin takeaship.worktree-guard \
  --entrypoint worktree-guard-tui \
  --placement popup \
  --width 88% \
  --height 80% \
  --workspace "${HERDR_WORKSPACE_ID:?HERDR_WORKSPACE_ID is required}" \
  --focus
