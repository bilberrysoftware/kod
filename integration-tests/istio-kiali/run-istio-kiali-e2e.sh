#!/usr/bin/env bash
set -euo pipefail

# Istio 1.32.2 plus Kiali 2.36.1 offline Helmfile E2E check.
# Skips with exit 0 when required tools, network, Kubernetes or registry access
# are unavailable; set REQUIRE_ENV=1 to make those preconditions fail instead.

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
KOD_BIN="${KOD_BIN:-$(command -v kod || true)}"
HELMFILE_PATH="${HELMFILE_PATH:-${REPO_ROOT}/examples/istio-kiali/helmfile.yaml}"
REGISTRY_URL="${REGISTRY_URL:-}"
PULL_SECRET="${PULL_SECRET:-kod-zot-pull}"
PROJECT="${PROJECT:-kod/containers}"
EVIDENCE_DIR="${EVIDENCE_DIR:-${PWD}/istio-kiali-evidence}"
TIMEOUT_SECONDS="${TIMEOUT_SECONDS:-300}"
CLEANUP="${CLEANUP:-1}"
REQUIRE_ENV="${REQUIRE_ENV:-0}"
CLEANUP_ACTIVE=0

require_or_skip() {
  local message="$1"
  if [[ "${REQUIRE_ENV}" == "1" ]]; then
    echo "FAIL: ${message}" >&2
    exit 1
  fi
  echo "SKIP: ${message}"
  exit 0
}

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

cleanup() {
  if [[ "${CLEANUP}" != "1" || "${CLEANUP_ACTIVE}" != "1" ]]; then
    return
  fi
  {
    helm uninstall -n istio-system kiali --ignore-not-found || true
    helm uninstall -n istio-app-ingress-gateway-system istio-app-ingress-gateway --ignore-not-found || true
    helm uninstall -n istio-admin-ingress-gateway-system istio-admin-ingress-gateway --ignore-not-found || true
    helm uninstall -n istio-egress-gateway-system istio-egress-gateway --ignore-not-found || true
    helm uninstall -n istio-system istiod --ignore-not-found || true
    helm uninstall -n istio-system istio-base --ignore-not-found || true
    kubectl delete namespace istio-app-ingress-gateway-system istio-admin-ingress-gateway-system istio-egress-gateway-system istio-system --wait=true || true
    echo "== releases after cleanup"
    helm list -A
    echo "== namespaces after cleanup"
    kubectl get namespaces
    echo "== documented Istio CRDs retained"
    kubectl get crd -o name | grep -c 'istio.io' || true
    echo "== Istio webhooks and cluster roles after cleanup"
    kubectl get mutatingwebhookconfiguration,validatingwebhookconfiguration -o name 2>/dev/null | grep istio || true
    kubectl get clusterrole,clusterrolebinding -o name 2>/dev/null | grep istio || true
  } > "${EVIDENCE_DIR}/cleanup.txt" 2>&1
}

trap cleanup EXIT

if [[ -z "${KOD_BIN}" || ! -x "${KOD_BIN}" ]]; then
  require_or_skip "KOD_BIN is not set and kod is not on PATH"
fi
for tool in helm helmfile skopeo kubectl; do
  if ! command -v "${tool}" >/dev/null 2>&1; then
    require_or_skip "${tool} is not on PATH"
  fi
done
if [[ -z "${REGISTRY_URL}" ]]; then
  require_or_skip "REGISTRY_URL is not set"
fi
if [[ ! -f "${HELMFILE_PATH}" ]]; then
  require_or_skip "Helmfile not found at ${HELMFILE_PATH}"
fi
if ! helmfile version >/dev/null 2>&1; then
  require_or_skip "helmfile CLI cannot run"
fi
if ! curl -fsSL --max-time 10 https://blob.istio.io/istio-release/charts/index.yaml >/dev/null 2>&1; then
  require_or_skip "Istio chart repository is unavailable"
fi
if ! curl -fsSL --max-time 10 https://kiali.org/helm-charts/index.yaml >/dev/null 2>&1; then
  require_or_skip "Kiali chart repository is unavailable"
fi
if ! kubectl cluster-info >/dev/null 2>&1; then
  require_or_skip "Kubernetes cluster is unavailable"
fi
if ! skopeo login --get-login "${REGISTRY_URL}" >/dev/null 2>&1; then
  require_or_skip "skopeo is not logged in to ${REGISTRY_URL}"
fi

mkdir -p "${EVIDENCE_DIR}"
echo "==> Packaging Istio/Kiali Helmfile"
PACKAGE_LOG="${EVIDENCE_DIR}/package.log"
"${KOD_BIN}" package -c "${HELMFILE_PATH}" > "${PACKAGE_LOG}" 2>&1
PACKAGE_PATH="$(grep '^Package written to ' "${PACKAGE_LOG}" | tail -1 | sed 's/^Package written to //')"
if [[ -z "${PACKAGE_PATH}" || ! -f "${PACKAGE_PATH}" ]]; then
  fail "package path was not reported or does not exist (see ${PACKAGE_LOG})"
fi
echo "Packaged ${PACKAGE_PATH}"

CLEANUP_ACTIVE=1
echo "==> Deploying ${PACKAGE_PATH}"
"${KOD_BIN}" deploy -p "${PACKAGE_PATH}" -r "${REGISTRY_URL}" -j "${PROJECT}" \
  -s "${PULL_SECRET}" --create-secret --cleanup > "${EVIDENCE_DIR}/deploy.log" 2>&1

declare -A RELEASE_NS=(
  [istio-base]=istio-system
  [istiod]=istio-system
  [istio-egress-gateway]=istio-egress-gateway-system
  [istio-admin-ingress-gateway]=istio-admin-ingress-gateway-system
  [istio-app-ingress-gateway]=istio-app-ingress-gateway-system
  [kiali]=istio-system
)
for release in istio-base istiod istio-egress-gateway istio-admin-ingress-gateway istio-app-ingress-gateway kiali; do
  helm_status="$(helm status "${release}" -n "${RELEASE_NS[${release}]}")"
  grep -q 'STATUS: deployed' <<< "${helm_status}" || fail "release ${release} is not deployed"
done

kubectl wait --for=condition=Ready pod -l app=istiod -n istio-system --timeout="${TIMEOUT_SECONDS}s"
kubectl wait --for=condition=Ready pod -l app=istio-egress-gateway -n istio-egress-gateway-system --timeout="${TIMEOUT_SECONDS}s"
kubectl wait --for=condition=Ready pod -l app=istio-admin-ingress-gateway -n istio-admin-ingress-gateway-system --timeout="${TIMEOUT_SECONDS}s"
kubectl wait --for=condition=Ready pod -l app=istio-app-ingress-gateway -n istio-app-ingress-gateway-system --timeout="${TIMEOUT_SECONDS}s"
kubectl wait --for=condition=Ready pod -l app.kubernetes.io/name=kiali -n istio-system --timeout="${TIMEOUT_SECONDS}s"

[[ "$(kubectl get svc istio-egress-gateway -n istio-egress-gateway-system -o jsonpath='{.spec.type}')" == "ClusterIP" ]] || fail "egress gateway service is not ClusterIP"
[[ "$(kubectl get svc istio-admin-ingress-gateway -n istio-admin-ingress-gateway-system -o jsonpath='{.spec.type}')" == "LoadBalancer" ]] || fail "admin gateway service is not LoadBalancer"
[[ "$(kubectl get svc istio-app-ingress-gateway -n istio-app-ingress-gateway-system -o jsonpath='{.spec.type}')" == "LoadBalancer" ]] || fail "app gateway service is not LoadBalancer"

check_gateway_labels() {
  local ns="$1" deploy="$2" want_app="$3" want_istio="$4"
  local match_app selector_app selector_istio pod_label
  match_app="$(kubectl get deployment "${deploy}" -n "${ns}" -o jsonpath='{.spec.selector.matchLabels.app}')"
  selector_app="$(kubectl get svc "${deploy}" -n "${ns}" -o jsonpath='{.spec.selector.app}')"
  selector_istio="$(kubectl get svc "${deploy}" -n "${ns}" -o jsonpath='{.spec.selector.istio}')"
  pod_label="$(kubectl get pods -n "${ns}" -l "app=${deploy}" -o jsonpath='{.items[0].metadata.labels.istio}')"
  [[ "${match_app}" == "${want_app}" && "${selector_app}" == "${want_app}" && "${selector_istio}" == "${want_istio}" && "${pod_label}" == "${want_istio}" ]] \
    || fail "gateway selector/labels mismatch for ${deploy}"
}
check_gateway_labels istio-egress-gateway-system istio-egress-gateway istio-egress-gateway egressgateway
check_gateway_labels istio-admin-ingress-gateway-system istio-admin-ingress-gateway istio-admin-ingress-gateway admin-ingressgateway
check_gateway_labels istio-app-ingress-gateway-system istio-app-ingress-gateway istio-app-ingress-gateway app-ingressgateway

REGISTRY_HOST="${REGISTRY_URL#https://}"
REGISTRY_HOST="${REGISTRY_HOST#http://}"
for ns in istio-system istio-egress-gateway-system istio-admin-ingress-gateway-system istio-app-ingress-gateway-system; do
  images="$(kubectl get pods -n "${ns}" -o yaml | awk '/^[[:space:]]+image: /{print $2}' | sort -u)"
  [[ -n "${images}" ]] || fail "no pod images found in ${ns}"
  while IFS= read -r image; do
    case "${image}" in
      "${REGISTRY_HOST}"/*) ;;
      *) fail "pod image ${image} in ${ns} is not from ${REGISTRY_HOST}" ;;
    esac
  done <<< "${images}"
done

if [[ -n "$(kubectl get gateways.networking.istio.io,virtualservices.networking.istio.io -A -o name 2>/dev/null)" ]]; then
  fail "unexpected Istio Gateway or VirtualService resources found"
fi

{
  echo "== helm list"
  helm list -A
  echo "== pods"
  kubectl get pods -A -o wide
  echo "== services and selectors"
  kubectl get svc -A --show-labels
  echo "== pod images"
  for ns in istio-system istio-egress-gateway-system istio-admin-ingress-gateway-system istio-app-ingress-gateway-system; do
    echo "-- ${ns}"
    kubectl get pods -n "${ns}" -o yaml | awk '/^[[:space:]]+image: /{print $2}' | sort -u
  done
  echo "== istio crd resources"
  kubectl get gateways.networking.istio.io,virtualservices.networking.istio.io -A 2>&1 || true
  echo "== kiali readiness"
  kubectl get pods -n istio-system -l app.kubernetes.io/name=kiali -o wide
} > "${EVIDENCE_DIR}/cluster-evidence.txt"

echo "PASS: Istio and Kiali E2E deployment verified (evidence in ${EVIDENCE_DIR})"
