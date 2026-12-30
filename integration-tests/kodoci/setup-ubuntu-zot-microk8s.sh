#!/usr/bin/env bash
# Kod .kodoci end-to-end environment setup for a fresh Ubuntu VM.
# Configures a local TLS Zot registry (systemd), MicroK8s classic mode,
# shared CA trust for OS/containerd, default namespace pull secret and kubeconfig.
set -euo pipefail

if [[ "${EUID}" -ne 0 ]]; then
  echo "Run this script with sudo (or as root)." >&2
  exit 1
fi

ZOT_VERSION="${ZOT_VERSION:-2.1.24}"
ORAS_VERSION="${ORAS_VERSION:-1.5.0}"
HELM_VERSION="${HELM_VERSION:-v3.20.0}"

ZOT_HOST="${ZOT_HOST:-zot.kod.test}"
ZOT_PORT="${ZOT_PORT:-5000}"
ZOT_BIND_ADDRESS="${ZOT_BIND_ADDRESS:-127.0.0.1}"
ZOT_CONFIG_DIR="${ZOT_CONFIG_DIR:-/etc/zot}"
ZOT_TLS_DIR="${ZOT_TLS_DIR:-${ZOT_CONFIG_DIR}/tls}"
ZOT_DATA_DIR="${ZOT_DATA_DIR:-/var/lib/zot}"
ZOT_CA_CERT="${ZOT_CA_CERT:-/usr/local/share/ca-certificates/kod-zot-ca.crt}"
ZOT_SERVICE_USER="${ZOT_SERVICE_USER:-zot}"
PULL_SECRET="${PULL_SECRET:-kod-zot-pull}"
TARGET_USER="${TARGET_USER:-${SUDO_USER:-}}"

if [[ -z "${TARGET_USER}" || "${TARGET_USER}" == "root" ]]; then
  echo "Set TARGET_USER to the non-root VM user (or run the script with sudo from that user)." >&2
  exit 1
fi
if ! getent passwd "${TARGET_USER}" >/dev/null 2>&1; then
  echo "TARGET_USER '${TARGET_USER}' does not exist." >&2
  exit 1
fi
TARGET_HOME="$(getent passwd "${TARGET_USER}" | cut -d: -f6)"
CREDENTIALS_FILE="${TARGET_HOME}/.config/kod-zot/credentials"

ARCH_RAW="$(uname -m)"
case "${ARCH_RAW}" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: ${ARCH_RAW}" >&2; exit 1 ;;
esac

echo "==> Installing prerequisites"
export DEBIAN_FRONTEND=noninteractive
apt-get update -y
apt-get install -y --no-install-recommends \
  curl ca-certificates openssl jq tar xz-utils skopeo apache2-utils golang-go git make

if ! command -v snap >/dev/null 2>&1; then
  echo "snapd is required to install MicroK8s; install snapd and rerun." >&2
  exit 1
fi

install_oras() {
  local installed_version=""
  if [[ -x /usr/local/bin/oras ]]; then
    installed_version="$(/usr/local/bin/oras version 2>/dev/null || true)"
  fi
  if [[ "${installed_version}" == *"Version:"*"${ORAS_VERSION}"* ]]; then
    echo "ORAS ${ORAS_VERSION} already installed"
    return
  fi
  local tmp
  tmp="$(mktemp -d)"
  local file="oras_${ORAS_VERSION}_linux_${ARCH}.tar.gz"
  curl -fsSL -o "${tmp}/${file}" "https://github.com/oras-project/oras/releases/download/v${ORAS_VERSION}/${file}"
  if curl -fsSL -o "${tmp}/checksums.txt" "https://github.com/oras-project/oras/releases/download/v${ORAS_VERSION}/oras_${ORAS_VERSION}_checksums.txt" 2>/dev/null; then
    local expected
    expected="$(awk -v f="${file}" '$2 == f { print $1; exit }' "${tmp}/checksums.txt")"
    if [[ -n "${expected}" ]]; then
      echo "${expected}  ${tmp}/${file}" | sha256sum -c - >/dev/null
    fi
  fi
  tar -xzf "${tmp}/${file}" -C "${tmp}" oras
  install -m 0755 "${tmp}/oras" /usr/local/bin/oras
  rm -rf "${tmp}"
  echo "Installed ORAS: $(/usr/local/bin/oras version | head -1)"
}
install_oras

install_helm() {
  local installed_version=""
  if [[ -x /usr/local/bin/helm ]]; then
    installed_version="$(/usr/local/bin/helm version --short 2>/dev/null || true)"
  fi
  if [[ "${installed_version}" == *"${HELM_VERSION#v}"* ]]; then
    echo "Helm ${HELM_VERSION} already installed"
    return
  fi
  local tmp
  tmp="$(mktemp -d)"
  local file="helm-${HELM_VERSION}-linux-${ARCH}.tar.gz"
  curl -fsSL -o "${tmp}/${file}" "https://get.helm.sh/${file}"
  local checksum
  checksum="$(curl -fsSL "https://get.helm.sh/${file}.sha256sum" | awk '{print $1}')"
  if [[ -n "${checksum}" ]]; then
    echo "${checksum}  ${tmp}/${file}" | sha256sum -c - >/dev/null
  fi
  tar -xzf "${tmp}/${file}" -C "${tmp}"
  install -m 0755 "${tmp}/linux-${ARCH}/helm" /usr/local/bin/helm
  rm -rf "${tmp}"
  echo "Installed Helm: $(/usr/local/bin/helm version --short)"
}
install_helm

install_zot() {
  local installed_version=""
  if [[ -x /usr/local/bin/zot ]]; then
    installed_version="$(/usr/local/bin/zot --version 2>&1 || true)"
  fi
  if [[ "${installed_version}" == *"${ZOT_VERSION}"* ]]; then
    echo "Zot ${ZOT_VERSION} already installed"
    return
  fi
  local tmp
  tmp="$(mktemp -d)"
  local file="zot-linux-${ARCH}"
  curl -fsSL -o "${tmp}/zot" "https://github.com/project-zot/zot/releases/download/v${ZOT_VERSION}/${file}"
  if curl -fsSL -o "${tmp}/checksums.txt" "https://github.com/project-zot/zot/releases/download/v${ZOT_VERSION}/checksums.sha256.txt" 2>/dev/null; then
    local expected
    expected="$(awk -v f="${file}" '$2 == f { print $1; exit }' "${tmp}/checksums.txt")"
    if [[ -n "${expected}" ]]; then
      echo "${expected}  ${tmp}/zot" | sha256sum -c - >/dev/null
    fi
  fi
  install -m 0755 "${tmp}/zot" /usr/local/bin/zot
  rm -rf "${tmp}"
  echo "Installed Zot: $(/usr/local/bin/zot --version 2>&1 | head -1)"
}
install_zot

echo "==> Configuring Zot service user and directories"
if ! id -u "${ZOT_SERVICE_USER}" >/dev/null 2>&1; then
  useradd --system --home-dir "${ZOT_DATA_DIR}" --shell /usr/sbin/nologin "${ZOT_SERVICE_USER}"
fi
install -d -m 0750 -o root -g "${ZOT_SERVICE_USER}" "${ZOT_CONFIG_DIR}" "${ZOT_TLS_DIR}"
install -d -m 0750 -o "${ZOT_SERVICE_USER}" -g "${ZOT_SERVICE_USER}" "${ZOT_DATA_DIR}"

echo "==> Generating shared local CA and server certificate"
if [[ ! -f "${ZOT_TLS_DIR}/ca.crt" || ! -f "${ZOT_TLS_DIR}/ca.key" ]]; then
  # Bilberry cryptographic defaults: ECDSA P-521 (secp521r1), never RSA or Ed25519.
  openssl ecparam -name secp521r1 -genkey -noout -out "${ZOT_TLS_DIR}/ca.key" >/dev/null 2>&1
  openssl req -x509 -new -key "${ZOT_TLS_DIR}/ca.key" -sha512 -days 3650 \
    -subj "/CN=Kod Test Zot CA" -out "${ZOT_TLS_DIR}/ca.crt" >/dev/null 2>&1
  chmod 0600 "${ZOT_TLS_DIR}/ca.key"
  chmod 0644 "${ZOT_TLS_DIR}/ca.crt"
fi
if [[ ! -f "${ZOT_TLS_DIR}/server.key" || ! -f "${ZOT_TLS_DIR}/server.crt" ]]; then
  openssl ecparam -name secp521r1 -genkey -noout -out "${ZOT_TLS_DIR}/server.key" >/dev/null 2>&1
  if [[ "${ZOT_BIND_ADDRESS}" == "127.0.0.1" ]]; then
    SAN_VALUE="DNS:${ZOT_HOST},IP:127.0.0.1"
  else
    SAN_VALUE="DNS:${ZOT_HOST},IP:${ZOT_BIND_ADDRESS},IP:127.0.0.1"
  fi
  cat > "${ZOT_TLS_DIR}/openssl-ext.cnf" <<EOF
[v3_req]
subjectAltName = ${SAN_VALUE}
extendedKeyUsage = serverAuth
keyUsage = critical, digitalSignature
EOF
  openssl req -new -key "${ZOT_TLS_DIR}/server.key" -subj "/CN=${ZOT_HOST}" \
    -out "${ZOT_TLS_DIR}/server.csr" >/dev/null 2>&1
  openssl x509 -req -in "${ZOT_TLS_DIR}/server.csr" -CA "${ZOT_TLS_DIR}/ca.crt" \
    -CAkey "${ZOT_TLS_DIR}/ca.key" -CAcreateserial -out "${ZOT_TLS_DIR}/server.crt" \
    -days 825 -sha512 -extfile "${ZOT_TLS_DIR}/openssl-ext.cnf" -extensions v3_req >/dev/null 2>&1
  chmod 0600 "${ZOT_TLS_DIR}/server.key"
  chmod 0644 "${ZOT_TLS_DIR}/server.crt"
fi
cert_text="$(openssl x509 -in "${ZOT_TLS_DIR}/server.crt" -noout -text)"
if [[ "${cert_text}" != *"id-ecPublicKey"* || "${cert_text}" != *"secp521r1"* ]]; then
  echo "Server certificate is not ECDSA secp521r1; refusing to continue" >&2
  exit 1
fi
chown root:"${ZOT_SERVICE_USER}" "${ZOT_TLS_DIR}"/ca.crt "${ZOT_TLS_DIR}"/server.crt "${ZOT_TLS_DIR}"/server.key
chmod 0640 "${ZOT_TLS_DIR}"/server.key
install -m 0644 "${ZOT_TLS_DIR}/ca.crt" "${ZOT_CA_CERT}"
update-ca-certificates >/dev/null

if ! grep -qE "^[^#]*[[:space:]]${ZOT_HOST}([[:space:]]|$)" /etc/hosts; then
  echo "${ZOT_BIND_ADDRESS} ${ZOT_HOST}" >> /etc/hosts
fi

echo "==> Preparing Zot htpasswd credentials"
FILE_ZOT_USER=""
FILE_ZOT_PASSWORD=""
if [[ -f "${CREDENTIALS_FILE}" ]]; then
  FILE_ZOT_USER="$(sed -n 's/^ZOT_USER=//p' "${CREDENTIALS_FILE}" | head -1)"
  FILE_ZOT_PASSWORD="$(sed -n 's/^ZOT_PASSWORD=//p' "${CREDENTIALS_FILE}" | head -1)"
fi
ZOT_USER="${ZOT_USER:-${ZOT_TEST_USER:-${FILE_ZOT_USER:-kodtest}}}"
ZOT_PASSWORD="${ZOT_PASSWORD:-${ZOT_TEST_PASSWORD:-${FILE_ZOT_PASSWORD:-}}}"
if [[ -z "${ZOT_PASSWORD}" ]]; then
  ZOT_PASSWORD="$(openssl rand -base64 32 | tr -d '=+/:' | cut -c1-32)"
fi
install -d -m 0700 -o "${TARGET_USER}" -g "${TARGET_USER}" "$(dirname "${CREDENTIALS_FILE}")"
umask 077
cat > "${CREDENTIALS_FILE}" <<EOF
ZOT_USER=${ZOT_USER}
ZOT_PASSWORD=${ZOT_PASSWORD}
EOF
chown "${TARGET_USER}:${TARGET_USER}" "${CREDENTIALS_FILE}"
chmod 0600 "${CREDENTIALS_FILE}"
umask 022
if [[ -z "${ZOT_PASSWORD}" ]]; then
  echo "Zot password not available" >&2
  exit 1
fi
htpasswd -B -b -c "${ZOT_CONFIG_DIR}/htpasswd" "${ZOT_USER}" "${ZOT_PASSWORD}" >/dev/null 2>&1
chown root:"${ZOT_SERVICE_USER}" "${ZOT_CONFIG_DIR}/htpasswd"
chmod 0640 "${ZOT_CONFIG_DIR}/htpasswd"

ZOT_CONFIG_TMP="$(mktemp)"
cat > "${ZOT_CONFIG_TMP}" <<EOF
{
  "storage": {
    "rootDirectory": "${ZOT_DATA_DIR}"
  },
  "http": {
    "address": "${ZOT_BIND_ADDRESS}",
    "port": "${ZOT_PORT}",
    "tls": {
      "cert": "${ZOT_TLS_DIR}/server.crt",
      "key": "${ZOT_TLS_DIR}/server.key"
    },
    "auth": {
      "htpasswd": {
        "path": "${ZOT_CONFIG_DIR}/htpasswd"
      }
    }
  },
  "log": {
    "level": "info"
  }
}
EOF
if [[ -f "${ZOT_CONFIG_DIR}/config.json" ]] && cmp -s "${ZOT_CONFIG_TMP}" "${ZOT_CONFIG_DIR}/config.json"; then
  rm -f "${ZOT_CONFIG_TMP}"
else
  install -m 0640 -o root -g "${ZOT_SERVICE_USER}" "${ZOT_CONFIG_TMP}" "${ZOT_CONFIG_DIR}/config.json"
  rm -f "${ZOT_CONFIG_TMP}"
fi

cat > /etc/systemd/system/zot.service <<EOF
[Unit]
Description=Zot OCI Registry (Kod test environment)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${ZOT_SERVICE_USER}
Group=${ZOT_SERVICE_USER}
ExecStart=/usr/local/bin/zot serve ${ZOT_CONFIG_DIR}/config.json
Restart=on-failure
RestartSec=3
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable zot.service >/dev/null
systemctl restart zot.service

echo "==> Waiting for Zot TLS health endpoint"
health_ok=0
for _ in $(seq 1 60); do
  code="$(curl -s -o /dev/null -w '%{http_code}' --cacert "${ZOT_TLS_DIR}/ca.crt" "https://${ZOT_HOST}:${ZOT_PORT}/v2/" || true)"
  if [[ "${code}" == "401" || "${code}" == "200" ]]; then
    health_ok=1
    break
  fi
  sleep 0.5
done
if [[ "${health_ok}" -ne 1 ]]; then
  echo "Zot did not become healthy on https://${ZOT_HOST}:${ZOT_PORT}/v2/" >&2
  systemctl status zot.service --no-pager -l >&2 || true
  exit 1
fi
echo "Zot TLS health endpoint responded (HTTP ${code})"

echo "==> Installing and configuring MicroK8s classic"
if ! command -v microk8s >/dev/null 2>&1; then
  snap install microk8s --classic
fi
snap refresh --hold microk8s 2>/dev/null || true
microk8s status --wait-ready
microk8s enable dns hostpath-storage >/dev/null 2>&1 || true
microk8s status --wait-ready

CERTS_DIR="/var/snap/microk8s/current/args/certs.d/${ZOT_HOST}:${ZOT_PORT}"
install -d -m 0755 "${CERTS_DIR}"
install -m 0644 "${ZOT_TLS_DIR}/ca.crt" "${CERTS_DIR}/ca.crt"
cat > "${CERTS_DIR}/hosts.toml" <<EOF
server = "https://${ZOT_HOST}:${ZOT_PORT}"

[host."https://${ZOT_HOST}:${ZOT_PORT}"]
  capabilities = ["pull", "resolve"]
  ca = "${CERTS_DIR}/ca.crt"
EOF
chmod 0644 "${CERTS_DIR}/hosts.toml"

snap restart microk8s
microk8s status --wait-ready

echo "==> Exporting kubeconfig for ${TARGET_USER}"
install -d -m 0700 -o "${TARGET_USER}" -g "${TARGET_USER}" "${TARGET_HOME}/.kube"
microk8s config > "${TARGET_HOME}/.kube/config"
chown "${TARGET_USER}:${TARGET_USER}" "${TARGET_HOME}/.kube/config"
chmod 0600 "${TARGET_HOME}/.kube/config"
snap alias microk8s.kubectl kubectl >/dev/null 2>&1 || true
if getent group microk8s >/dev/null 2>&1; then
  usermod -a -G microk8s "${TARGET_USER}" 2>/dev/null || true
fi

KUBECTL_BIN="$(command -v kubectl || true)"
if [[ -z "${KUBECTL_BIN}" && -x /snap/bin/microk8s.kubectl ]]; then
  KUBECTL_BIN="/snap/bin/microk8s.kubectl"
fi
if [[ -z "${KUBECTL_BIN}" ]]; then
  echo "kubectl command not available after MicroK8s installation" >&2
  exit 1
fi

echo "==> Waiting for kube-scheduler lease"
scheduler_ready=0
for _ in $(seq 1 60); do
  scheduler_holder="$("${KUBECTL_BIN}" --kubeconfig "${TARGET_HOME}/.kube/config" -n kube-system get lease kube-scheduler -o jsonpath='{.spec.holderIdentity}' 2>/dev/null || true)"
  if [[ -n "${scheduler_holder}" ]]; then
    scheduler_ready=1
    break
  fi
  sleep 2
done
if [[ "${scheduler_ready}" -ne 1 ]]; then
  echo "kube-scheduler did not acquire its lease within 120 seconds" >&2
  exit 1
fi

echo "==> Configuring default namespace imagePullSecret"
"${KUBECTL_BIN}" --kubeconfig "${TARGET_HOME}/.kube/config" -n default create secret docker-registry "${PULL_SECRET}" \
  --docker-server="${ZOT_HOST}:${ZOT_PORT}" \
  --docker-username="${ZOT_USER}" \
  --docker-password="${ZOT_PASSWORD}" \
  --docker-email="kod@localhost" \
  --dry-run=client -o yaml | "${KUBECTL_BIN}" --kubeconfig "${TARGET_HOME}/.kube/config" apply -f - >/dev/null
"${KUBECTL_BIN}" --kubeconfig "${TARGET_HOME}/.kube/config" -n default patch serviceaccount default --type merge \
  -p "{\"imagePullSecrets\":[{\"name\":\"${PULL_SECRET}\"}]}" >/dev/null

echo "==> Verifying user kubeconfig and TLS trust"
sudo -u "${TARGET_USER}" env HOME="${TARGET_HOME}" KUBECONFIG="${TARGET_HOME}/.kube/config" \
  "${KUBECTL_BIN}" get nodes >/dev/null
tls_health_code="$(sudo -u "${TARGET_USER}" env HOME="${TARGET_HOME}" \
  curl -s -o /dev/null -w '%{http_code}' --cacert "${ZOT_CA_CERT}" "https://${ZOT_HOST}:${ZOT_PORT}/v2/" || true)"
if [[ "${tls_health_code}" != "401" && "${tls_health_code}" != "200" ]]; then
  echo "TLS trust verification failed for ${TARGET_USER} (HTTP ${tls_health_code})" >&2
  exit 1
fi

echo "==> Setup complete"
echo "Zot:      https://${ZOT_HOST}:${ZOT_PORT} (systemd zot.service, TLS CA ${ZOT_CA_CERT})"
echo "Zot user/credentials file: ${CREDENTIALS_FILE}"
echo "Kubeconfig: ${TARGET_HOME}/.kube/config"
echo "MicroK8s: $(microk8s version 2>/dev/null | head -1 || true)"
echo "Zot version: $(/usr/local/bin/zot --version 2>&1 | head -1)"
echo "ORAS version: $(/usr/local/bin/oras version | head -1)"
echo "Helm version: $(/usr/local/bin/helm version --short)"
echo "Skopeo version: $(skopeo --version | head -1)"
