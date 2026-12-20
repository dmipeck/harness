#!/usr/bin/env bash
# Copy direnv state into a new worktree and share the root .env.
# Allow the new worktree only when the root worktree is already allowed.
set -euo pipefail

ROOT="${ROOT_WORKTREE_PATH:-}"
if [[ -z "$ROOT" ]]; then
  ROOT="$(git worktree list --porcelain | awk '/^worktree / { print $2; exit }')"
fi

if [[ -d "$ROOT/.direnv" ]]; then
  rm -rf .direnv
  cp -a "$ROOT/.direnv" .direnv
fi

if [[ -f "$ROOT/.envrc" ]]; then
  cp "$ROOT/.envrc" .envrc
fi

if [[ -e "$ROOT/.env" || -L "$ROOT/.env" ]]; then
  ln -sfn "$ROOT/.env" .env
fi

root_allowed=false
if command -v direnv >/dev/null 2>&1 && [[ -f "$ROOT/.envrc" ]]; then
  if (cd "$ROOT" && direnv status 2>/dev/null | grep -qx 'Found RC allowed true'); then
    root_allowed=true
  fi
fi

if [[ "$root_allowed" == true && -f .envrc ]]; then
  direnv allow
fi
