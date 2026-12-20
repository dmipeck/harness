#!/usr/bin/env bash
# Load the repo flake through direnv and confirm gh comes from that flake.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

bash "$ROOT/.cursor/install-base.sh"

if [[ -e /nix/var/nix/profiles/default/etc/profile.d/nix-daemon.sh ]]; then
  # shellcheck disable=SC1091
  . /nix/var/nix/profiles/default/etc/profile.d/nix-daemon.sh
elif [[ -e "${HOME}/.nix-profile/etc/profile.d/nix.sh" ]]; then
  # shellcheck disable=SC1091
  . "${HOME}/.nix-profile/etc/profile.d/nix.sh"
fi
export PATH="${HOME}/.nix-profile/bin:/nix/var/nix/profiles/default/bin:/usr/bin:${PATH}"

# Keep nix on the default PATH so non-interactive direnv can evaluate the flake.
if command -v nix >/dev/null 2>&1; then
  sudo ln -sfn "$(command -v nix)" /usr/local/bin/nix
fi

if [[ -x /nix/var/nix/profiles/default/bin/nix-daemon ]] \
  && [[ ! -S /nix/var/nix/daemon-socket/socket ]]; then
  sudo mkdir -p /nix/var/nix/daemon-socket
  sudo /nix/var/nix/profiles/default/bin/nix-daemon >/tmp/nix-daemon.log 2>&1 &
  for _ in $(seq 1 50); do
    [[ -S /nix/var/nix/daemon-socket/socket ]] && break
    sleep 0.1
  done
fi

hook_file="${HOME}/.harness-cloud-env.sh"
cat >"$hook_file" <<'EOF'
# Loaded by Cloud Agent shells so direnv can activate the repo flake.
if [ -e /nix/var/nix/profiles/default/etc/profile.d/nix-daemon.sh ]; then
  . /nix/var/nix/profiles/default/etc/profile.d/nix-daemon.sh
elif [ -e "$HOME/.nix-profile/etc/profile.d/nix.sh" ]; then
  . "$HOME/.nix-profile/etc/profile.d/nix.sh"
fi
if command -v direnv >/dev/null 2>&1; then
  eval "$(direnv hook bash)"
  eval "$(direnv export bash)"
fi
EOF

append_source() {
  local target="$1"
  local marker='# harness-cloud-env'
  touch "$target"
  if ! grep -qF "$marker" "$target"; then
    printf '\n%s\n[ -f "$HOME/.harness-cloud-env.sh" ] && . "$HOME/.harness-cloud-env.sh"\n' "$marker" >>"$target"
  fi
}

append_source "${HOME}/.bashrc"
append_source "${HOME}/.profile"

# .envrc is gitignored; each environment writes it before direnv allow.
printf '%s\n' 'use flake' >"$ROOT/.envrc"
direnv allow "$ROOT"
direnv exec "$ROOT" true

gh_path="$(direnv exec "$ROOT" sh -c 'command -v gh')"
case "$gh_path" in
  /nix/store/*) ;;
  *)
    printf 'gh is not from the flake: %s\n' "$gh_path" >&2
    exit 1
    ;;
esac
direnv exec "$ROOT" gh --version
