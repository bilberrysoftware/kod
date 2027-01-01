#!/usr/bin/env bash
# Kod S07 E2E guest bootstrap for a fresh Ubuntu 26.04 VM.
# Idempotently installs OS prerequisites; run as root via sudo.
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
if [[ "${EUID}" -ne 0 ]]; then
  echo "Run as root (sudo)." >&2
  exit 1
fi
apt-get update -y
apt-get install -y --no-install-recommends ca-certificates curl openssl jq tar xz-utils apache2-utils golang-github-containers-common
if ! command -v snap >/dev/null 2>&1; then
  apt-get install -y --no-install-recommends snapd
fi
systemctl enable --now snapd.socket >/dev/null 2>&1 || true
if command -v timedatectl >/dev/null 2>&1; then
  timedatectl set-ntp true >/dev/null 2>&1 || true
fi
echo "Bootstrap complete on $(hostname): $(uname -r) $(lsb_release -ds 2>/dev/null || true)"
