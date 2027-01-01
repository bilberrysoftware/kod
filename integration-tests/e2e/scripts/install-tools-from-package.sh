#!/usr/bin/env bash
# Install the offline Kod CLI tools bundle with deploy-tools on one VM.
# Required environment: TOOLS_ARCHIVE, TRUST_ANCHOR; optional PREFIX.
set -euo pipefail

TOOLS_ARCHIVE="${TOOLS_ARCHIVE:?set TOOLS_ARCHIVE to the kod-tools archive}"
TRUST_ANCHOR="${TRUST_ANCHOR:?set TRUST_ANCHOR to the trust-anchor YAML}"
PREFIX="${PREFIX:-/opt/kod-tools}"
KOD_BIN="${KOD_BIN:-/opt/kod-tools/bin/kod}"

[ -f "${TOOLS_ARCHIVE}" ] || { echo "missing tools archive: ${TOOLS_ARCHIVE}" >&2; exit 1; }
[ -f "${TRUST_ANCHOR}" ] || { echo "missing trust anchor: ${TRUST_ANCHOR}" >&2; exit 1; }
if [[ ! -x "${KOD_BIN}" ]]; then
  KOD_BIN="${KOD_BIN_CANDIDATE:-/home/ubuntu/kod-e2e/kod}"
fi
[ -x "${KOD_BIN}" ] || { echo "no candidate kod binary found (set KOD_BIN_CANDIDATE)" >&2; exit 1; }

sudo "${KOD_BIN}" deploy-tools -p "${TOOLS_ARCHIVE}" --prefix "${PREFIX}" --trust-anchor "${TRUST_ANCHOR}"
echo "Installed tools under ${PREFIX}/bin:"
for tool in kod helm helmfile kubectl oras skopeo; do
  [ -x "${PREFIX}/bin/${tool}" ] || { echo "missing installed tool: ${tool}" >&2; exit 1; }
done
"${PREFIX}/bin/helm" version --short
"${PREFIX}/bin/helmfile" --version
"${PREFIX}/bin/kubectl" version --client | head -2
"${PREFIX}/bin/oras" version | head -1
"${PREFIX}/bin/skopeo" --version
"${PREFIX}/bin/kod" version
