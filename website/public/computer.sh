#!/bin/sh
# Adds this computer to Nexul, with the command Add a computer shows, run from your own account with sudo:
#   curl -fsSL https://nexul.io/computer.sh | sudo sh -s -- <token> [--no-t3]
# sudo only places a system service; the runner it starts runs as you, the person who typed sudo, never as root.
# On a Linux host that is not running systemd, such as a container, it picks --foreground on its own (or add it): nothing
# is registered, so there is no sudo, and the runner and T3 Code run under `nexul run computer` as whoever runs the command.
# The token is signed by your instance and carries its address, a one-time code and the computer. This script reads
# only the address, to say where it connects; it cannot check the signature, and needs not: only the instance that
# signed the token accepts it, once. It hands over to install.sh, which fetches and verifies the nexul command and
# runs `nexul install computer`, which also installs T3 Code when it is missing; --no-t3 skips that.
set -eu

# In braces, so a script cut off while it downloads runs nothing: sh reads to the last one before it starts.
{
  fail() {
    printf 'error: %s\n' "$1" >&2
    exit 1
  }

  case "$(uname -s)" in
    Linux | Darwin) ;;
    *) fail "this script adds a Linux computer or a Mac; on Windows, run Add a computer's Windows command in PowerShell" ;;
  esac

  foreground=""
  case " $* " in
    *" --foreground "*) foreground=1 ;;
  esac
  # The rule `nexul install computer` uses: with systemd not running there is no service to register. NEXUL_SYSTEMD_DIR is for tests.
  if [ "$(uname -s)" = Linux ] && [ ! -d "${NEXUL_SYSTEMD_DIR:-/run/systemd/system}" ]; then
    foreground=1
  fi

  if [ -z "$foreground" ]; then
    if [ "$(id -u)" -ne 0 ]; then
      command -v sudo >/dev/null 2>&1 ||
        fail "this computer has no sudo, which adding it needs: install sudo, add your account to the sudo group, then run the command again; on a host with no systemd, add --foreground to the command instead"
      fail "run the command with sudo in front of sh: curl -fsSL .../computer.sh | sudo sh -s -- <token>"
    fi
    [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != root ] ||
      fail "run the command from your own account with sudo, not logged in as root: the computer's runner runs as the person who typed sudo"
  fi

  # A terminal without bracketed paste leaves its markers, such as a trailing ~, on the token; a token is only these characters.
  esc=$(printf '\033')
  token=$(printf '%s' "${1:-}" | sed "s/$esc\[20[01]~//g" | tr -cd 'A-Za-z0-9._-')
  [ -n "$token" ] || fail "run the whole command Add a computer shows: it ends in one token"
  shift
  case " $* " in
    *" --foreground "*) ;;
    *) [ -z "$foreground" ] || set -- "$@" --foreground ;;
  esac
  payload=$(printf '%s' "$token" | cut -d. -f2 | tr -- '-_' '+/')
  case $((${#payload} % 4)) in
    2) payload="$payload==" ;;
    3) payload="$payload=" ;;
  esac
  server=$(printf '%s' "$payload" | base64 -d 2>/dev/null | sed -n 's/.*"server":"\([^"]*\)".*/\1/p') || true
  [ -n "$server" ] || fail "that is not a computer token; copy the whole command from Add a computer"
  printf 'Adding this computer to %s\n' "$server"

  script=$(curl -fsSL "${NEXUL_INSTALL_URL:-https://nexul.io/install.sh}") || fail "could not download install.sh"
  printf '%s\n' "$script" | sh -s -- computer --token "$token" "$@"
  exit
}
