#!/usr/bin/env bash
# Restart the Nix daemon after a snapshot restore when the install used one.
# Recreate the gitignored .envrc if this checkout does not already have one.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

if [[ -x /nix/var/nix/profiles/default/bin/nix-daemon ]] \
  && [[ ! -S /nix/var/nix/daemon-socket/socket ]]; then
  sudo mkdir -p /nix/var/nix/daemon-socket
  sudo /nix/var/nix/profiles/default/bin/nix-daemon >/tmp/nix-daemon.log 2>&1 &
  for _ in $(seq 1 50); do
    [[ -S /nix/var/nix/daemon-socket/socket ]] && break
    sleep 0.1
  done
fi

if [[ ! -f "$ROOT/.envrc" ]]; then
  printf '%s\n' 'use flake' >"$ROOT/.envrc"
fi
if command -v direnv >/dev/null 2>&1; then
  direnv allow "$ROOT"
fi
