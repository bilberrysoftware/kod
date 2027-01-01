#!/usr/bin/env bash
# Create a compact evidence archive from a run directory, excluding large
# package/app working archives so only logs, summaries and verification output
# are copied to the workspace.
# Usage: collect-evidence.sh <evidence-dir> <output.tar.gz>
set -euo pipefail

EVIDENCE_DIR="${1:?usage: collect-evidence.sh <evidence-dir> <output.tar.gz>}"
OUTPUT_FILE="${2:?usage: collect-evidence.sh <evidence-dir> <output.tar.gz>}"
[ -d "${EVIDENCE_DIR}" ] || { echo "evidence directory not found: ${EVIDENCE_DIR}" >&2; exit 1; }

tar -czf "${OUTPUT_FILE}" \
  --exclude='*/work/*' \
  --exclude='*.kodpkg' --exclude='*.kodoci' --exclude='*.kodapp' \
  -C "$(dirname "${EVIDENCE_DIR}")" "$(basename "${EVIDENCE_DIR}")"
echo "Wrote ${OUTPUT_FILE}"
