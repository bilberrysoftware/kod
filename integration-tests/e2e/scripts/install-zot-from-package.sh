#!/usr/bin/env bash
# Install Zot on VM1 from a verified Kod package archive using kod deploy-zot.
# Run as the driver user (ubuntu) on VM1; sudo is used only for deploy-zot.
# Required environment:
#   ZOT_ARCHIVE, TRUST_ANCHOR, LISTEN_IP, HTPASSWD_FILE, [ZOT_PORT=5000], [SAN_NAMES]
set -euo pipefail

ZOT_ARCHIVE="${ZOT_ARCHIVE:?set ZOT_ARCHIVE to the kod-zot .tar.xz archive}"
TRUST_ANCHOR="${TRUST_ANCHOR:?set TRUST_ANCHOR to the trust-anchor YAML}"
LISTEN_IP="${LISTEN_IP:?set LISTEN_IP to the VMnet address (non-loopback)}"
HTPASSWD_FILE="${HTPASSWD_FILE:?set HTPASSWD_FILE to the per-run htpasswd file}"
ZOT_PORT="${ZOT_PORT:-5000}"
SAN_NAMES="${SAN_NAMES:-${LISTEN_IP} $(hostname -s)}"
KOD_BIN="${KOD_BIN:-/opt/kod-tools/bin/kod}"
PREFIX="${PREFIX:-/usr/local}"
CONFIG_DIR="${CONFIG_DIR:-/etc/zot}"
DATA_DIR="${DATA_DIR:-/var/lib/zot}"

for path in "${ZOT_ARCHIVE}" "${TRUST_ANCHOR}" "${HTPASSWD_FILE}"; do
  [ -f "${path}" ] || { echo "missing required file: ${path}" >&2; exit 1; }
done
[ -x "${KOD_BIN}" ] || { echo "kod binary not executable: ${KOD_BIN}" >&2; exit 1; }

"${KOD_BIN}" verify -p "${ZOT_ARCHIVE}" --trust-anchor "${TRUST_ANCHOR}"
mapfile -t sans < <(printf '%s\n' "${SAN_NAMES}" | tr ' ' '\n')
args=(
  deploy-zot -p "${ZOT_ARCHIVE}" --listen "${LISTEN_IP}" --port "${ZOT_PORT}"
  --htpasswd "${HTPASSWD_FILE}" --prefix "${PREFIX}" --config-dir "${CONFIG_DIR}"
  --data-dir "${DATA_DIR}" --trust-anchor "${TRUST_ANCHOR}"
)
for san in "${sans[@]}"; do
  [ -n "${san}" ] && args+=(--san "${san}")
done
sudo "${KOD_BIN}" "${args[@]}"
systemctl is-active zot.service
echo "Zot CA certificate: ${CONFIG_DIR}/tls/ca.crt (export and trust on all nodes; never disable TLS verification)"
