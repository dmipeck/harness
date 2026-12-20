#!/usr/bin/env bash
# Restart the Nix daemon after a snapshot restore when the install used one.
set -euo pipefail

if [[ -x /nix/var/nix/profiles/default/bin/nix-daemon ]] \
  && [[ ! -S /nix/var/nix/daemon-socket/socket ]]; then
  sudo mkdir -p /nix/var/nix/daemon-socket
  sudo /nix/var/nix/profiles/default/bin/nix-daemon >/tmp/nix-daemon.log 2>&1 &
  for _ in $(seq 1 50); do
    [[ -S /nix/var/nix/daemon-socket/socket ]] && break
    sleep 0.1
  done
fi
