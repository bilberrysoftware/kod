#!/usr/bin/env bash
# Set up or join a three-node classic MicroK8s cluster for the Kod S07 lab.
# Run on each Ubuntu 26.04 VM after bootstrap-guest.sh:
#   ./setup-microk8s-three-node.sh control
#   ./setup-microk8s-three-node.sh join <control-ip> <join-token>
# The join token is supplied out of band by `microk8s add-node` on the control VM.
set -euo pipefail

if [[ "${EUID}" -ne 0 ]]; then
  echo "Run with sudo (or as root)." >&2
  exit 1
fi

ROLE="${1:-}"
CONTROL_IP="${2:-}"
JOIN_TOKEN="${3:-}"
TARGET_USER="${TARGET_USER:-ubuntu}"
SNAP_CHANNEL="${MICROK8S_CHANNEL:-1.35/stable}"

if [[ "${ROLE}" != "control" && "${ROLE}" != "join" ]]; then
  echo "Usage: $0 control | join <control-ip> <join-token>" >&2
  exit 2
fi

if ! command -v snap >/dev/null 2>&1; then
  echo "snapd is required (run bootstrap-guest.sh first)." >&2
  exit 1
fi
if ! id -u "${TARGET_USER}" >/dev/null 2>&1; then
  echo "target user '${TARGET_USER}' does not exist." >&2
  exit 1
fi

if ! command -v microk8s >/dev/null 2>&1; then
  snap install microk8s --classic --channel="${SNAP_CHANNEL}"
fi
snap refresh --hold microk8s >/dev/null 2>&1 || true
usermod -a -G microk8s "${TARGET_USER}" 2>/dev/null || true

if [[ "${ROLE}" == "control" ]]; then
  microk8s status --wait-ready --timeout 180
  microk8s enable dns hostpath-storage
  microk8s status --wait-ready --timeout 180
  TARGET_HOME="$(getent passwd "${TARGET_USER}" | cut -d: -f6)"
  install -d -m 0700 -o "${TARGET_USER}" -g "${TARGET_USER}" "${TARGET_HOME}/.kube"
  microk8s config > /tmp/microk8s-kubeconfig.tmp
  install -m 0600 -o "${TARGET_USER}" -g "${TARGET_USER}" /tmp/microk8s-kubeconfig.tmp "${TARGET_HOME}/.kube/config"
  rm -f /tmp/microk8s-kubeconfig.tmp
  echo "Control plane ready. On each worker run:"
  echo "  sudo $0 join ${CONTROL_IP:-<control-ip>} <token>"
  echo "Generate one single-use token per worker with: microk8s add-node --token-ttl 3600"
  exit 0
fi

if [[ -z "${CONTROL_IP}" || -z "${JOIN_TOKEN}" ]]; then
  echo "join requires <control-ip> <join-token>" >&2
  exit 2
fi

# A fresh classic install starts as a single-node cluster. Leave/reset it cleanly
# before joining if it is not already a worker of the target cluster.
if microk8s status --timeout 5 >/dev/null 2>&1; then
  microk8s stop >/dev/null 2>&1 || true
  microk8s reset --destroy-storage >/dev/null 2>&1 || true
fi
microk8s join "${CONTROL_IP}:25000/${JOIN_TOKEN}" --worker
sleep 5
microk8s status --wait-ready --timeout 180 || true
echo "Worker join completed; verify with kubectl get nodes on the control plane."
