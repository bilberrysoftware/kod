#!/usr/bin/env bash
# Inspect and sequentially deploy three Kod .kodoci packages against Zot + MicroK8s.
set -euo pipefail

KOD_BIN="${KOD_BIN:-kod}"
ZOT_HOST="${ZOT_HOST:-zot.kod.test}"
ZOT_PORT="${ZOT_PORT:-5000}"
PULL_SECRET="${PULL_SECRET:-kod-zot-pull}"
KUBECONFIG="${KUBECONFIG:-${HOME}/.kube/config}"
KUBECTL="${KUBECTL:-kubectl}"
HELM="${HELM:-helm}"
SKOPEO="${SKOPEO:-skopeo}"
ZOT_CREDENTIALS_FILE="${ZOT_CREDENTIALS_FILE:-${HOME}/.config/kod-zot/credentials}"
WAIT_TIMEOUT="${WAIT_TIMEOUT:-420}"
CLEANUP_ON_SUCCESS="${CLEANUP_ON_SUCCESS:-0}"
EVIDENCE_DIR="${EVIDENCE_DIR:-/tmp/kod-kodoci-e2e-$(date -u +%Y%m%dT%H%M%SZ)}"

if [[ ! -x "${KOD_BIN}" ]] && ! command -v "${KOD_BIN}" >/dev/null 2>&1; then
  echo "KOD_BIN '${KOD_BIN}' is not executable" >&2
  exit 1
fi
for required in "${KUBECTL}" "${HELM}" "${SKOPEO}" jq sha256sum tar; do
  if ! command -v "${required}" >/dev/null 2>&1 && [[ ! -x "${required}" ]]; then
    echo "Required command not found: ${required}" >&2
    exit 1
  fi
done

FILE_ZOT_USER=""
FILE_ZOT_PASSWORD=""
if [[ -f "${ZOT_CREDENTIALS_FILE}" ]]; then
  FILE_ZOT_USER="$(sed -n 's/^ZOT_USER=//p' "${ZOT_CREDENTIALS_FILE}" | head -1)"
  FILE_ZOT_PASSWORD="$(sed -n 's/^ZOT_PASSWORD=//p' "${ZOT_CREDENTIALS_FILE}" | head -1)"
fi
ZOT_USER="${ZOT_USER:-${FILE_ZOT_USER}}"
ZOT_PASSWORD="${ZOT_PASSWORD:-${FILE_ZOT_PASSWORD}}"
if [[ -z "${ZOT_USER}" || -z "${ZOT_PASSWORD}" ]]; then
  echo "Zot credentials not found; run setup-ubuntu-zot-microk8s.sh or set ZOT_USER/ZOT_PASSWORD" >&2
  exit 1
fi
export KUBECONFIG

mkdir -p "${EVIDENCE_DIR}/logs" "${EVIDENCE_DIR}/inspect"
SUMMARY_FILE="${EVIDENCE_DIR}/summary.txt"
: > "${SUMMARY_FILE}"

files=()
if [[ "$#" -eq 3 ]]; then
  files=("$1" "$2" "$3")
elif [[ "$#" -eq 0 ]]; then
  KODOCI_DIR="${KODOCI_DIR:-.}"
  find_one() {
    local pattern="$1"
    local -a matches=()
    while IFS= read -r line; do matches+=("${line}"); done < <(find "${KODOCI_DIR}" -maxdepth 1 -type f -name "${pattern}" | sort)
    if [[ "${#matches[@]}" -ne 1 ]]; then
      echo "Expected exactly one ${pattern} file in ${KODOCI_DIR}, found ${#matches[@]}" >&2
      return 1
    fi
    printf '%s\n' "${matches[0]}"
  }
  files+=("$(find_one '*cert-manager*.kodoci')")
  files+=("$(find_one '*nifikop*.kodoci')")
  files+=("$(find_one '*postgres*.kodoci')")
else
  echo "Usage: $0 [file1 file2 file3]" >&2
  echo "Or set KODOCI_DIR with one *cert-manager*.kodoci, *nifikop*.kodoci and *postgres*.kodoci file." >&2
  exit 1
fi

declare -a INSPECT_FILES=()
declare -a INSPECT_NAMES=()
declare -a INSPECT_RELEASES=()
declare -a INSPECT_NAMESPACES=()
failures=0

record_result() {
  local status="$1"
  local message="$2"
  echo "${status} ${message}" | tee -a "${SUMMARY_FILE}"
  if [[ "${status}" != "PASS" ]]; then
    failures=$((failures + 1))
  fi
}

echo "==> Inspecting ${#files[@]} .kodoci package(s); evidence: ${EVIDENCE_DIR}"
for file in "${files[@]}"; do
  if [[ ! -f "${file}" ]]; then
    record_result FAIL "missing input file ${file}"
    continue
  fi
  base="$(basename "${file}")"
  inspect_txt="${EVIDENCE_DIR}/logs/${base}.inspect.txt"
  inspect_json="${EVIDENCE_DIR}/logs/${base}.inspect.json"
  if ! "${KOD_BIN}" oci inspect -p "${file}" > "${inspect_txt}" 2>&1; then
    record_result FAIL "inspection ${base} (see ${inspect_txt})"
    continue
  fi
  if ! "${KOD_BIN}" oci inspect -p "${file}" --json > "${inspect_json}" 2>&1; then
    record_result FAIL "JSON inspection ${base} (see ${inspect_json})"
    continue
  fi
  if ! jq -e '.valid == true and (.package.name | length > 0) and (.package.version | length > 0) and (.layer.digest | length > 0) and (.layer.title | length > 0)' "${inspect_json}" >/dev/null; then
    record_result FAIL "JSON inspection validation ${base}"
    continue
  fi
  pkg_name="$(jq -r '.package.name' "${inspect_json}")"
  pkg_version="$(jq -r '.package.version' "${inspect_json}")"
  layer_digest="$(jq -r '.layer.digest' "${inspect_json}")"
  layer_title="$(jq -r '.layer.title' "${inspect_json}")"

  unpack_dir="${EVIDENCE_DIR}/inspect/${base%.kodoci}"
  if ! "${KOD_BIN}" oci unpack -p "${file}" -o "${unpack_dir}" > "${EVIDENCE_DIR}/logs/${base}.unpack.txt" 2>&1; then
    record_result FAIL "oci unpack ${base} (see ${EVIDENCE_DIR}/logs/${base}.unpack.txt)"
    continue
  fi
  restored="${unpack_dir}/${layer_title}"
  if [[ ! -f "${restored}" ]]; then
    record_result FAIL "restored .kodpkg missing for ${base} (expected ${layer_title})"
    continue
  fi
  actual_sha="$(sha256sum "${restored}" | awk '{print $1}')"
  expected_sha="${layer_digest#sha256:}"
  if [[ "${actual_sha}" != "${expected_sha}" ]]; then
    record_result FAIL "SHA-256 mismatch for ${base}: ${actual_sha} != ${expected_sha}"
    continue
  fi
  if ! tar -tJf "${restored}" > "${EVIDENCE_DIR}/logs/${base}.tar-list.txt" 2>&1; then
    record_result FAIL "tar listing failed for restored ${base}"
    continue
  fi
  record_result PASS "inspect ${base} (${pkg_name} ${pkg_version}; layer ${layer_digest}; restored SHA-256 matches)"

  lower_name="$(printf '%s' "${pkg_name}" | tr '[:upper:]' '[:lower:]')"
  case "${lower_name}" in
    *cert-manager*) release="cert-manager"; namespace="cert-manager" ;;
    *nifikop*|*nifi-kop*) release="nifikop"; namespace="nifikop" ;;
    *postgres*) release="postgres"; namespace="postgres" ;;
    *) release="$(printf '%s' "${lower_name}" | tr -c 'a-z0-9-' '-' | sed 's/-*$//')"; namespace="${release}" ;;
  esac
  INSPECT_FILES+=("${file}")
  INSPECT_NAMES+=("${base}")
  INSPECT_RELEASES+=("${release}")
  INSPECT_NAMESPACES+=("${namespace}")
done

# Order deployments so cert-manager is installed before NiFiKop/other CRD-dependent charts.
ordered_files=()
ordered_names=()
ordered_releases=()
ordered_namespaces=()
for target in cert-manager nifikop postgres; do
  for i in "${!INSPECT_FILES[@]}"; do
    if [[ "${INSPECT_RELEASES[$i]}" == "${target}" ]]; then
      ordered_files+=("${INSPECT_FILES[$i]}")
      ordered_names+=("${INSPECT_NAMES[$i]}")
      ordered_releases+=("${INSPECT_RELEASES[$i]}")
      ordered_namespaces+=("${INSPECT_NAMESPACES[$i]}")
    fi
  done
done
for i in "${!INSPECT_FILES[@]}"; do
  case "${INSPECT_RELEASES[$i]}" in
    cert-manager|nifikop|postgres) ;;
    *) ordered_files+=("${INSPECT_FILES[$i]}"); ordered_names+=("${INSPECT_NAMES[$i]}"); ordered_releases+=("${INSPECT_RELEASES[$i]}"); ordered_namespaces+=("${INSPECT_NAMESPACES[$i]}") ;;
  esac
done

if [[ "${#ordered_files[@]}" -gt 0 ]]; then
  echo "==> Logging skopeo into ${ZOT_HOST}:${ZOT_PORT} (password via stdin)"
  login_log="${EVIDENCE_DIR}/logs/skopeo-login.txt"
  if ! printf '%s' "${ZOT_PASSWORD}" | "${SKOPEO}" login --username "${ZOT_USER}" --password-stdin "https://${ZOT_HOST}:${ZOT_PORT}" > "${login_log}" 2>&1; then
    record_result FAIL "skopeo login to https://${ZOT_HOST}:${ZOT_PORT} (see ${login_log})"
  fi
fi

for i in "${!ordered_files[@]}"; do
  file="${ordered_files[$i]}"
  base="${ordered_names[$i]}"
  release="${ordered_releases[$i]}"
  namespace="${ordered_namespaces[$i]}"
  log="${EVIDENCE_DIR}/logs/${base}.deploy.txt"
  echo "==> Deploying ${base} as release ${release} in namespace ${namespace}"
  # Ensure the namespace exists, has the Zot pull secret copied from default, and its default SA references it.
  if ! "${KUBECTL}" --kubeconfig "${KUBECONFIG}" get namespace "${namespace}" >/dev/null 2>&1; then
    "${KUBECTL}" --kubeconfig "${KUBECONFIG}" create namespace "${namespace}" >/dev/null
  fi
  if ! "${KUBECTL}" --kubeconfig "${KUBECONFIG}" -n default get secret "${PULL_SECRET}" -o json \
      | jq 'del(.metadata.namespace, .metadata.resourceVersion, .metadata.uid, .metadata.creationTimestamp, .metadata.managedFields)' \
      | "${KUBECTL}" --kubeconfig "${KUBECONFIG}" -n "${namespace}" apply -f - >/dev/null 2>&1; then
    record_result FAIL "copying pull secret ${PULL_SECRET} into ${namespace}"
    continue
  fi
  sa_ready=0
  for _ in $(seq 1 120); do
    if "${KUBECTL}" --kubeconfig "${KUBECONFIG}" -n "${namespace}" get serviceaccount default >/dev/null 2>&1; then
      sa_ready=1
      break
    fi
    sleep 1
  done
  if [[ "${sa_ready}" -ne 1 ]] || ! "${KUBECTL}" --kubeconfig "${KUBECONFIG}" -n "${namespace}" patch serviceaccount default --type merge \
      -p "{\"imagePullSecrets\":[{\"name\":\"${PULL_SECRET}\"}]}" >/dev/null 2>&1; then
    record_result FAIL "patching default ServiceAccount in ${namespace}"
    continue
  fi
  if ! "${KOD_BIN}" deploy -p "${file}" \
      -r "https://${ZOT_HOST}:${ZOT_PORT}" \
      -n "${namespace}" -d "${release}" \
      -s "${PULL_SECRET}" --wait > "${log}" 2>&1; then
    record_result FAIL "deploy ${base} (see ${log})"
    continue
  fi
  record_result PASS "deploy command ${base}"

  helm_status_log="${EVIDENCE_DIR}/logs/${base}.helm-status.txt"
  helm_list_log="${EVIDENCE_DIR}/logs/${base}.helm-list.json"
  if ! "${HELM}" --kubeconfig "${KUBECONFIG}" status "${release}" -n "${namespace}" > "${helm_status_log}" 2>&1; then
    record_result FAIL "helm status ${release} (see ${helm_status_log})"
    continue
  fi
  if ! "${HELM}" --kubeconfig "${KUBECONFIG}" list -n "${namespace}" -o json > "${helm_list_log}" 2>&1; then
    record_result FAIL "helm list ${namespace} (see ${helm_list_log})"
    continue
  fi
  if ! jq -e --arg r "${release}" '.[] | select(.name == $r and .status == "deployed")' "${helm_list_log}" >/dev/null; then
    record_result FAIL "helm release ${release} is not deployed in ${namespace}"
    continue
  fi

  pods_log="${EVIDENCE_DIR}/logs/${base}.pods.json"
  ready=0
  deadline=$((SECONDS + WAIT_TIMEOUT))
  while (( SECONDS < deadline )); do
    if "${KUBECTL}" --kubeconfig "${KUBECONFIG}" get pods -n "${namespace}" -o json > "${pods_log}" 2>/dev/null; then
      if jq -e '
        . as $p |
        ($p.items | length) > 0 and
        (([$p.items[] | select(.status.phase != "Running" and .status.phase != "Succeeded")] | length) == 0) and
        (([$p.items[] | select(.status.phase == "Running") | select(((.status.conditions // []) | map(select(.type == "Ready" and .status == "True")) | length) == 1)] | length) ==
         ([$p.items[] | select(.status.phase == "Running")] | length))
      ' "${pods_log}" >/dev/null 2>&1; then
        ready=1
        break
      fi
    fi
    sleep 5
  done
  if [[ "${ready}" -ne 1 ]]; then
    record_result FAIL "pod readiness ${release} in ${namespace} within ${WAIT_TIMEOUT}s (see ${pods_log})"
    continue
  fi

  images_file="${EVIDENCE_DIR}/logs/${base}.images.txt"
  jq -r '.items[] | ((.spec.containers // []) + (.spec.initContainers // []))[] | .image' "${pods_log}" | sort -u > "${images_file}"
  if [[ ! -s "${images_file}" ]]; then
    record_result FAIL "no container images found in pods for ${release}"
    continue
  fi
  non_zot=0
  while IFS= read -r image; do
    [[ -z "${image}" ]] && continue
    if [[ "${image}" != "${ZOT_HOST}:${ZOT_PORT}/"* ]]; then
      echo "Non-Zot image reference in ${release}: ${image}" >> "${EVIDENCE_DIR}/logs/${base}.non-zot-images.txt"
      non_zot=$((non_zot + 1))
    fi
  done < "${images_file}"
  if [[ "${non_zot}" -gt 0 ]]; then
    record_result FAIL "image references for ${release} do not all point at ${ZOT_HOST}:${ZOT_PORT}"
    continue
  fi
  record_result PASS "deployment verification ${release} in ${namespace} (Helm deployed, pods Ready, images from Zot)"

  if [[ "${CLEANUP_ON_SUCCESS}" == "1" ]]; then
    "${HELM}" --kubeconfig "${KUBECONFIG}" uninstall "${release}" -n "${namespace}" > "${EVIDENCE_DIR}/logs/${base}.cleanup.txt" 2>&1 || true
    "${KUBECTL}" --kubeconfig "${KUBECONFIG}" delete namespace "${namespace}" >> "${EVIDENCE_DIR}/logs/${base}.cleanup.txt" 2>&1 || true
  fi
done

echo "==> Summary (${SUMMARY_FILE})"
cat "${SUMMARY_FILE}"
if [[ "${failures}" -gt 0 ]]; then
  echo "FAILED: ${failures} check(s) failed; evidence in ${EVIDENCE_DIR}" >&2
  exit 1
fi
echo "PASSED: all .kodoci inspection and deployment checks; evidence in ${EVIDENCE_DIR}"
