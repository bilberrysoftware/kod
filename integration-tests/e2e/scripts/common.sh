#!/usr/bin/env bash
# Small shared shell helpers for the Kod S07 E2E scripts.
# Usage: source this file from scripts run on the driver VM.

set -euo pipefail
export PATH="/opt/kod-tools/bin:${PATH}"
: "${KOD_E2E_TOOLS_DIR:=/opt/kod-tools/bin}"
: "${KOD_E2E_REPO_ROOT:=$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)}"

e2e_log() {
  printf '[%s] %s\n' "$(date -u +%FT%TZ)" "$*"
}

e2e_die() {
  e2e_log "ERROR: $*" >&2
  exit 1
}

e2e_require_command() {
  command -v "$1" >/dev/null 2>&1 || e2e_die "required command not found on PATH: $1"
}

e2e_require_file() {
  [ -e "$1" ] || e2e_die "required file not found: $1"
}

e2e_wait_nodes_ready() {
  local kubectl_bin="${KOD_E2E_TOOLS_DIR}/kubectl"
  local attempts="${1:-60}"
  local i out
  for ((i = 1; i <= attempts; i++)); do
    out="$("${kubectl_bin}" get nodes --no-headers 2>/dev/null || true)"
    if [ -n "${out}" ] && ! grep -q "NotReady" <<<"${out}" && [ "$(grep -c ' Ready ' <<<"${out}")" -ge 3 ]; then
      printf '%s\n' "${out}"
      return 0
    fi
    sleep 5
  done
  e2e_log "timed out waiting for three Ready nodes" >&2
  return 1
}
