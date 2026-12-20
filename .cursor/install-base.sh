#!/usr/bin/env bash
# Install Nix and direnv for Cloud Agent builds. Idempotent.
set -euo pipefail

have_systemd() {
  [[ -d /run/systemd/system ]] && systemctl is-system-running >/dev/null 2>&1
}

nix_bin() {
  if command -v nix >/dev/null 2>&1; then
    command -v nix
  elif [[ -x /nix/var/nix/profiles/default/bin/nix ]]; then
    printf '%s\n' /nix/var/nix/profiles/default/bin/nix
  elif [[ -x "${HOME}/.nix-profile/bin/nix" ]]; then
    printf '%s\n' "${HOME}/.nix-profile/bin/nix"
  else
    return 1
  fi
}

ensure_nix() {
  if nix_bin >/dev/null; then
    return 0
  fi

  local installer extra
  installer="$(mktemp)"
  extra="$(mktemp)"
  curl -fsSL https://nixos.org/nix/install -o "$installer"
  printf '%s\n' \
    'experimental-features = nix-command flakes' \
    'sandbox = false' >"$extra"

  if have_systemd; then
    sudo sh "$installer" --daemon --yes --no-channel-add --nix-extra-conf-file "$extra"
  else
    sudo mkdir -p /nix
    sudo chown "$(id -u):$(id -g)" /nix
    sh "$installer" --no-daemon --yes --no-channel-add
    mkdir -p "${HOME}/.config/nix"
    if [[ -f "${HOME}/.config/nix/nix.conf" ]]; then
      grep -qxF 'experimental-features = nix-command flakes' "${HOME}/.config/nix/nix.conf" \
        || printf '%s\n' 'experimental-features = nix-command flakes' >>"${HOME}/.config/nix/nix.conf"
      grep -qxF 'sandbox = false' "${HOME}/.config/nix/nix.conf" \
        || printf '%s\n' 'sandbox = false' >>"${HOME}/.config/nix/nix.conf"
    else
      cat "$extra" >"${HOME}/.config/nix/nix.conf"
    fi
  fi

  rm -f "$installer" "$extra"
}

ensure_direnv() {
  if command -v direnv >/dev/null 2>&1 || [[ -x /usr/bin/direnv ]]; then
    return 0
  fi
  sudo apt-get update -qq
  sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq direnv
}

ensure_nix
ensure_direnv
