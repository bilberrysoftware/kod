#!/bin/sh
set -eu

ZOT_VERSION='@ZOT_VERSION@'
PREFIX="${PREFIX:-/usr/local}"
LISTEN="127.0.0.1"
PORT="5000"
CONFIG_DIR="/etc/zot"
DATA_DIR="/var/lib/zot"
TLS_DIR=""
CERT_FILE=""
KEY_FILE=""
HTPASSWD_FILE=""
VALIDITY_DAYS="825"
REGENERATE_CERT=0
UPGRADE=0
UNINSTALL=0
PURGE=0
SANS=""
TMP_CFG=""

usage() {
  cat <<'EOF'
Usage: ./install.sh [options]
  --prefix DIR          Binary install prefix (default /usr/local)
  --listen ADDR         Zot listen address (default 127.0.0.1; wildcard rejected)
  --port PORT           Zot listen port (default 5000)
  --config-dir DIR      Zot configuration directory (default /etc/zot)
  --data-dir DIR        Zot storage root (default /var/lib/zot)
  --tls-dir DIR         Managed TLS directory (default <config-dir>/tls)
  --san DNS|IP          Additional SAN (repeatable)
  --cert FILE           Custom server certificate path (with --key)
  --key FILE            Custom server private key path (with --cert)
  --htpasswd FILE       htpasswd file (required for non-loopback listen)
  --validity-days N     Generated leaf certificate validity (default 825)
  --regenerate-cert     Explicitly replace an existing managed certificate pair
  --upgrade             Explicitly replace managed config/unit and restart Zot
  --uninstall           Stop/disable Zot and remove the managed systemd unit
  --purge               With --uninstall, also remove managed config, data and user
  --ci                  Accepted for non-interactive CI compatibility (no prompts are used)
  -h, --help            Show this help
EOF
}

fail() {
  echo "install.sh: $1" >&2
  exit 1
}

cleanup() {
  if [ -n "${TMP_CFG:-}" ] && [ -f "${TMP_CFG:-}" ]; then
    rm -f "$TMP_CFG"
  fi
}
trap cleanup EXIT HUP INT TERM

need_value() {
  if [ "$#" -lt 2 ] || [ -z "$2" ]; then
    fail "$1 requires a value"
  fi
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --prefix) need_value "$1" "${2:-}"; PREFIX="$2"; shift 2 ;;
    --prefix=*) PREFIX="${1#--prefix=}"; shift ;;
    --listen) need_value "$1" "${2:-}"; LISTEN="$2"; shift 2 ;;
    --listen=*) LISTEN="${1#--listen=}"; shift ;;
    --port) need_value "$1" "${2:-}"; PORT="$2"; shift 2 ;;
    --port=*) PORT="${1#--port=}"; shift ;;
    --config-dir) need_value "$1" "${2:-}"; CONFIG_DIR="$2"; shift 2 ;;
    --config-dir=*) CONFIG_DIR="${1#--config-dir=}"; shift ;;
    --data-dir) need_value "$1" "${2:-}"; DATA_DIR="$2"; shift 2 ;;
    --data-dir=*) DATA_DIR="${1#--data-dir=}"; shift ;;
    --tls-dir) need_value "$1" "${2:-}"; TLS_DIR="$2"; shift 2 ;;
    --tls-dir=*) TLS_DIR="${1#--tls-dir=}"; shift ;;
    --san) need_value "$1" "${2:-}"; SANS="$SANS $2"; shift 2 ;;
    --san=*) SANS="$SANS ${1#--san=}"; shift ;;
    --cert) need_value "$1" "${2:-}"; CERT_FILE="$2"; shift 2 ;;
    --cert=*) CERT_FILE="${1#--cert=}"; shift ;;
    --key) need_value "$1" "${2:-}"; KEY_FILE="$2"; shift 2 ;;
    --key=*) KEY_FILE="${1#--key=}"; shift ;;
    --htpasswd) need_value "$1" "${2:-}"; HTPASSWD_FILE="$2"; shift 2 ;;
    --htpasswd=*) HTPASSWD_FILE="${1#--htpasswd=}"; shift ;;
    --validity-days) need_value "$1" "${2:-}"; VALIDITY_DAYS="$2"; shift 2 ;;
    --validity-days=*) VALIDITY_DAYS="${1#--validity-days=}"; shift ;;
    --regenerate-cert) REGENERATE_CERT=1; shift ;;
    --upgrade) UPGRADE=1; shift ;;
    --uninstall) UNINSTALL=1; shift ;;
    --purge) PURGE=1; shift ;;
    --ci) shift ;;
    -h|--help) usage; exit 0 ;;
    *) fail "unknown argument: $1" ;;
  esac
done

if [ "$(id -u)" -ne 0 ]; then
  fail "must be run as root (kod never invokes sudo automatically)"
fi
if [ "$(uname -s 2>/dev/null || echo unknown)" != "Linux" ]; then
  fail "unsupported host OS; this package requires Linux amd64 (Ubuntu)"
fi
case "$(uname -m 2>/dev/null || echo unknown)" in
  x86_64|amd64) ;;
  *) fail "unsupported host architecture; this package requires x86_64/amd64" ;;
esac
SCRIPT_DIR="$(CDPATH= cd "$(dirname "$0")" && pwd)"

[ -n "$TLS_DIR" ] || TLS_DIR="$CONFIG_DIR/tls"

validate_value() {
  case "$1" in
    ""|*[!A-Za-z0-9._/@:+-]*) fail "invalid value: $1" ;;
  esac
}

validate_dir() {
  case "$1" in
    /|/etc|/var|/usr|/home|/root|/tmp) fail "unsafe directory path: $1" ;;
    /*) ;;
    *) fail "directory path must be absolute: $1" ;;
  esac
}

for value in "$PREFIX" "$LISTEN" "$PORT" "$CONFIG_DIR" "$DATA_DIR" "$TLS_DIR" "$VALIDITY_DAYS"; do
  validate_value "$value"
done
validate_dir "$PREFIX"
validate_dir "$CONFIG_DIR"
validate_dir "$DATA_DIR"
validate_dir "$TLS_DIR"
case "$PORT" in
  *[!0-9]*) fail "port must be numeric" ;;
esac
if [ "$PORT" -lt 1 ] || [ "$PORT" -gt 65535 ]; then
  fail "port must be between 1 and 65535"
fi
case "$VALIDITY_DAYS" in
  *[!0-9]*) fail "validity-days must be numeric" ;;
esac
if [ "$VALIDITY_DAYS" -lt 1 ]; then
  fail "validity-days must be positive"
fi
case "$LISTEN" in
  0.0.0.0|::|\*) fail "wildcard listen addresses are not allowed" ;;
esac
case "$LISTEN" in
  127.*|::1) LOOPBACK=1 ;;
  *) LOOPBACK=0 ;;
esac
for san in $SANS; do
  validate_value "$san"
done

if [ "$PURGE" -eq 1 ] && [ "$UNINSTALL" -ne 1 ]; then
  fail "--purge requires --uninstall"
fi
if [ -n "$CERT_FILE" ] || [ -n "$KEY_FILE" ]; then
  if [ -z "$CERT_FILE" ] || [ -z "$KEY_FILE" ]; then
    fail "--cert and --key must be supplied together"
  fi
  validate_value "$CERT_FILE"
  validate_value "$KEY_FILE"
fi
if [ -n "$HTPASSWD_FILE" ]; then
  validate_value "$HTPASSWD_FILE"
fi
if [ "$LOOPBACK" -eq 0 ] && [ -z "$HTPASSWD_FILE" ] && [ "$UNINSTALL" -ne 1 ]; then
  fail "non-loopback listen address $LISTEN requires --htpasswd"
fi

UNIT_FILE="${KOD_ZOT_UNIT_FILE:-/etc/systemd/system/zot.service}"
UNIT_MARKER="# Managed by kod package-zot"
TIMESTAMP="$(date -u +%Y%m%dT%H%M%SZ)"

if [ "$UNINSTALL" -eq 1 ]; then
  if command -v systemctl >/dev/null 2>&1; then
    systemctl stop zot.service >/dev/null 2>&1 || true
    systemctl disable zot.service >/dev/null 2>&1 || true
  fi
  if [ -f "$UNIT_FILE" ]; then
    if grep -qF "$UNIT_MARKER" "$UNIT_FILE"; then
      rm -f "$UNIT_FILE"
    else
      fail "refusing to remove unmanaged systemd unit $UNIT_FILE"
    fi
  fi
  if command -v systemctl >/dev/null 2>&1; then
    systemctl daemon-reload || true
  fi
  if [ "$PURGE" -eq 1 ]; then
    rm -rf "$CONFIG_DIR" "$DATA_DIR" "$TLS_DIR"
    if id -u zot >/dev/null 2>&1; then
      userdel zot >/dev/null 2>&1 || true
    fi
    if getent group zot >/dev/null 2>&1; then
      groupdel zot >/dev/null 2>&1 || true
    fi
    echo "Uninstalled Zot and purged managed config, data and service user."
  else
    echo "Uninstalled Zot service; preserved $CONFIG_DIR and $DATA_DIR."
  fi
  exit 0
fi

command -v openssl >/dev/null 2>&1 || fail "openssl is required on the target host"
command -v systemctl >/dev/null 2>&1 || fail "systemctl is required on the target host"
openssl ecparam -name secp521r1 -noout >/dev/null 2>&1 || fail "system openssl does not support secp521r1 (ECDSA P-521)"

for required in "$SCRIPT_DIR/bin/zot" "$SCRIPT_DIR/bin/zli" "$SCRIPT_DIR/config/zot-config.json.template"; do
  [ -f "$required" ] || fail "missing package file: $required"
done
[ -x "$SCRIPT_DIR/bin/zot" ] || fail "package bin/zot is not executable"
[ -x "$SCRIPT_DIR/bin/zli" ] || fail "package bin/zli is not executable"

if ! getent group zot >/dev/null 2>&1; then
  groupadd --system zot || fail "could not create zot group"
fi
if ! id -u zot >/dev/null 2>&1; then
  useradd --system --gid zot --home-dir "$DATA_DIR" --shell /usr/sbin/nologin zot || fail "could not create zot user"
fi

mkdir -p "$PREFIX/bin" "$CONFIG_DIR" "$TLS_DIR" "$DATA_DIR"
chown root:zot "$CONFIG_DIR" "$TLS_DIR"
chmod 0750 "$CONFIG_DIR" "$TLS_DIR"
chown zot:zot "$DATA_DIR"
chmod 0750 "$DATA_DIR"

install_file() {
  src="$1"; dest="$2"; mode="$3"
  [ -f "$src" ] || fail "missing $src"
  tmp="${dest}.tmp.$$"
  rm -f "$tmp"
  cp "$src" "$tmp" || fail "could not copy $src"
  chmod "$mode" "$tmp"
  mv -f "$tmp" "$dest" || fail "could not install $dest"
}

install_file "$SCRIPT_DIR/bin/zot" "$PREFIX/bin/zot" 0755
install_file "$SCRIPT_DIR/bin/zli" "$PREFIX/bin/zli" 0755

backup_file() {
  file="$1"
  if [ -f "$file" ]; then
    backup="${file}.bak.${TIMESTAMP}"
    cp -p "$file" "$backup" || fail "could not back up $file"
    echo "Backed up $file to $backup"
  fi
}

HOST_SHORT="$(hostname 2>/dev/null || echo localhost)"
HOST_FQDN="$(hostname -f 2>/dev/null || echo "$HOST_SHORT")"
REQUIRED_SANS=""

add_san() {
  case " $REQUIRED_SANS " in
    *" $1 "*) ;;
    *) REQUIRED_SANS="$REQUIRED_SANS $1" ;;
  esac
}

normalise_san() {
  case "$1" in
    DNS:*|IP:*) printf '%s' "$1" ;;
    *:*)
      case "$1" in
        *[!0-9a-fA-F:.]*) printf 'DNS:%s' "$1" ;;
        *) printf 'IP:%s' "$1" ;;
      esac
      ;;
    *)
      case "$1" in
        *[!0-9.]*) printf 'DNS:%s' "$1" ;;
        *) printf 'IP:%s' "$1" ;;
      esac
      ;;
  esac
}

add_san "DNS:localhost"
add_san "DNS:$HOST_SHORT"
add_san "DNS:$HOST_FQDN"
add_san "IP:127.0.0.1"
if [ "$LISTEN" != "127.0.0.1" ]; then
  add_san "$(normalise_san "$LISTEN")"
fi
for san in $SANS; do
  add_san "$(normalise_san "$san")"
done
SAN_VALUE=""
for san in $REQUIRED_SANS; do
  if [ -z "$SAN_VALUE" ]; then SAN_VALUE="$san"; else SAN_VALUE="$SAN_VALUE,$san"; fi
done

cert_p521() {
  text="$(openssl x509 -in "$1" -noout -text 2>/dev/null || true)"
  case "$text" in
    *"id-ecPublicKey"*) ;;
    *) return 1 ;;
  esac
  case "$text" in
    *"secp521r1"*) return 0 ;;
    *) return 1 ;;
  esac
}

cert_key_match() {
  cert_pub="$(openssl x509 -in "$1" -pubkey -noout 2>/dev/null || true)"
  key_pub="$(openssl pkey -in "$2" -pubout 2>/dev/null || true)"
  [ -n "$cert_pub" ] && [ "$cert_pub" = "$key_pub" ]
}

cert_covers_sans() {
  for san in $REQUIRED_SANS; do
    value="${san#*:}"
    case "$san" in
      DNS:*) openssl x509 -in "$1" -noout -checkhost "$value" >/dev/null 2>&1 || return 1 ;;
      IP:*) openssl x509 -in "$1" -noout -checkip "$value" >/dev/null 2>&1 || return 1 ;;
      *) return 1 ;;
    esac
  done
  return 0
}

key_not_world_readable() {
  perms="$(stat -c %a "$1" 2>/dev/null || echo 777)"
  world=$((perms % 10))
  [ "$world" -lt 4 ]
}

readable_by_zot() {
  if command -v runuser >/dev/null 2>&1; then
    runuser -u zot -- test -r "$1" >/dev/null 2>&1
  else
    test -r "$1"
  fi
}

CERT_PATH="$TLS_DIR/server.crt"
KEY_PATH="$TLS_DIR/server.key"
CERT_REUSED=0

if [ -n "$CERT_FILE" ]; then
  [ -f "$CERT_FILE" ] || fail "custom certificate not found: $CERT_FILE"
  [ -f "$KEY_FILE" ] || fail "custom private key not found: $KEY_FILE"
  key_not_world_readable "$KEY_FILE" || fail "custom private key is world-readable: $KEY_FILE"
  readable_by_zot "$CERT_FILE" || fail "custom certificate is not readable by the zot user: $CERT_FILE"
  readable_by_zot "$KEY_FILE" || fail "custom private key is not readable by the zot user: $KEY_FILE"
  cert_key_match "$CERT_FILE" "$KEY_FILE" || fail "custom certificate and private key do not match"
  openssl x509 -in "$CERT_FILE" -noout -checkend 0 >/dev/null 2>&1 || fail "custom certificate is expired"
  if ! cert_p521 "$CERT_FILE"; then
    echo "Warning: custom certificate is not ECDSA P-521" >&2
  fi
  cert_covers_sans "$CERT_FILE" || fail "custom certificate does not cover the required SANs: $SAN_VALUE"
  CERT_PATH="$CERT_FILE"
  KEY_PATH="$KEY_FILE"
else
  if [ "$REGENERATE_CERT" -eq 0 ] && [ -f "$CERT_PATH" ] && [ -f "$KEY_PATH" ]; then
    if cert_key_match "$CERT_PATH" "$KEY_PATH" && openssl x509 -in "$CERT_PATH" -noout -checkend 2592000 >/dev/null 2>&1 && cert_p521 "$CERT_PATH" && cert_covers_sans "$CERT_PATH"; then
      CERT_REUSED=1
      echo "Reusing existing managed Zot certificate pair in $TLS_DIR"
    else
      fail "existing managed certificate/key in $TLS_DIR is invalid, near expiry, not P-521 or does not cover required SANs; use --regenerate-cert"
    fi
  else
    if [ -f "$CERT_PATH" ] || [ -f "$KEY_PATH" ]; then
      [ "$REGENERATE_CERT" -eq 1 ] || fail "incomplete managed certificate pair in $TLS_DIR; use --regenerate-cert"
    fi
    umask 077
    if [ "$REGENERATE_CERT" -eq 1 ]; then
      backup_file "$TLS_DIR/ca.crt"
      backup_file "$TLS_DIR/ca.key"
      backup_file "$TLS_DIR/server.crt"
      backup_file "$TLS_DIR/server.key"
    fi
    if [ -f "$TLS_DIR/ca.crt" ] && [ -f "$TLS_DIR/ca.key" ]; then
      if ! cert_key_match "$TLS_DIR/ca.crt" "$TLS_DIR/ca.key" || ! openssl x509 -in "$TLS_DIR/ca.crt" -noout -checkend 0 >/dev/null 2>&1 || ! cert_p521 "$TLS_DIR/ca.crt"; then
        if [ "$REGENERATE_CERT" -eq 1 ]; then
          rm -f "$TLS_DIR/ca.crt" "$TLS_DIR/ca.key"
        else
          fail "existing managed CA in $TLS_DIR is invalid; use --regenerate-cert"
        fi
      fi
    elif [ -f "$TLS_DIR/ca.crt" ] || [ -f "$TLS_DIR/ca.key" ]; then
      if [ "$REGENERATE_CERT" -eq 1 ]; then
        rm -f "$TLS_DIR/ca.crt" "$TLS_DIR/ca.key"
      else
        fail "incomplete managed CA in $TLS_DIR; use --regenerate-cert"
      fi
    fi
    if [ ! -f "$TLS_DIR/ca.crt" ] || [ ! -f "$TLS_DIR/ca.key" ]; then
      openssl ecparam -name secp521r1 -genkey -noout -out "$TLS_DIR/ca.key" >/dev/null 2>&1 || fail "could not generate CA key"
      openssl req -x509 -new -key "$TLS_DIR/ca.key" -sha512 -days 3650 -subj "/CN=Kod Zot Local CA" -out "$TLS_DIR/ca.crt" >/dev/null 2>&1 || fail "could not generate CA certificate"
    fi
    openssl ecparam -name secp521r1 -genkey -noout -out "$TLS_DIR/server.key" >/dev/null 2>&1 || fail "could not generate server key"
    openssl req -new -key "$TLS_DIR/server.key" -subj "/CN=$HOST_SHORT" -out "$TLS_DIR/server.csr" >/dev/null 2>&1 || fail "could not create server CSR"
    cat > "$TLS_DIR/openssl-ext.cnf" <<EOF
[v3_req]
subjectAltName = $SAN_VALUE
extendedKeyUsage = serverAuth
keyUsage = critical, digitalSignature
EOF
    openssl x509 -req -in "$TLS_DIR/server.csr" -CA "$TLS_DIR/ca.crt" -CAkey "$TLS_DIR/ca.key" -CAcreateserial -out "$TLS_DIR/server.crt" -days "$VALIDITY_DAYS" -sha512 -extfile "$TLS_DIR/openssl-ext.cnf" -extensions v3_req >/dev/null 2>&1 || fail "could not sign server certificate"
    rm -f "$TLS_DIR/server.csr" "$TLS_DIR/openssl-ext.cnf"
    chmod 0600 "$TLS_DIR/ca.key"
    chown root:root "$TLS_DIR/ca.key"
    chmod 0644 "$TLS_DIR/ca.crt"
    chown root:zot "$TLS_DIR/ca.crt"
    chmod 0640 "$TLS_DIR/server.key"
    chown root:zot "$TLS_DIR/server.key"
    chmod 0644 "$TLS_DIR/server.crt"
    chown root:zot "$TLS_DIR/server.crt"
    chmod 0600 "$TLS_DIR/ca.srl" 2>/dev/null || true
    echo "Generated ECDSA P-521 Zot certificate pair in $TLS_DIR"
  fi
fi

if [ "$CERT_REUSED" -eq 1 ]; then
  chmod 0640 "$KEY_PATH"
  chown root:zot "$KEY_PATH"
  chmod 0644 "$CERT_PATH"
  chown root:zot "$CERT_PATH"
fi

AUTH_BLOCK=""
if [ -n "$HTPASSWD_FILE" ]; then
  [ -f "$HTPASSWD_FILE" ] || fail "htpasswd file not found: $HTPASSWD_FILE"
  [ -s "$HTPASSWD_FILE" ] || fail "htpasswd file is empty: $HTPASSWD_FILE"
  TMP_CFG="${CONFIG_DIR}/.htpasswd.tmp.$$"
  cp "$HTPASSWD_FILE" "$TMP_CFG" || fail "could not copy htpasswd file"
  chmod 0640 "$TMP_CFG"
  chown root:zot "$TMP_CFG"
  if [ -f "$CONFIG_DIR/htpasswd" ] && cmp -s "$TMP_CFG" "$CONFIG_DIR/htpasswd"; then
    rm -f "$TMP_CFG"; TMP_CFG=""
  else
    if [ -f "$CONFIG_DIR/htpasswd" ] && [ "$UPGRADE" -ne 1 ]; then
      rm -f "$TMP_CFG"; TMP_CFG=""
      fail "existing $CONFIG_DIR/htpasswd differs; use --upgrade to replace it"
    fi
    if [ -f "$CONFIG_DIR/htpasswd" ]; then
      backup_file "$CONFIG_DIR/htpasswd"
    fi
    mv -f "$TMP_CFG" "$CONFIG_DIR/htpasswd"
    TMP_CFG=""
  fi
  AUTH_BLOCK=",\"auth\":{\"htpasswd\":{\"path\":\"$CONFIG_DIR/htpasswd\"}}"
fi

TMP_CFG="${CONFIG_DIR}/.config.json.tmp.$$"
sed \
  -e "s|@ZOT_DATA_DIR@|$DATA_DIR|g" \
  -e "s|@ZOT_LISTEN@|$LISTEN|g" \
  -e "s|@ZOT_PORT@|$PORT|g" \
  -e "s|@ZOT_TLS_CERT@|$CERT_PATH|g" \
  -e "s|@ZOT_TLS_KEY@|$KEY_PATH|g" \
  -e "s|@ZOT_AUTH_BLOCK@|$AUTH_BLOCK|g" \
  "$SCRIPT_DIR/config/zot-config.json.template" > "$TMP_CFG" || fail "could not render Zot config"
chmod 0640 "$TMP_CFG"
chown root:zot "$TMP_CFG"
if [ -f "$CONFIG_DIR/config.json" ] && cmp -s "$TMP_CFG" "$CONFIG_DIR/config.json"; then
  rm -f "$TMP_CFG"; TMP_CFG=""
else
  if [ -f "$CONFIG_DIR/config.json" ] && [ "$UPGRADE" -ne 1 ]; then
    rm -f "$TMP_CFG"; TMP_CFG=""
    fail "existing $CONFIG_DIR/config.json differs; use --upgrade to replace it"
  fi
  if [ -f "$CONFIG_DIR/config.json" ]; then
    backup_file "$CONFIG_DIR/config.json"
  fi
  mv -f "$TMP_CFG" "$CONFIG_DIR/config.json"
  TMP_CFG=""
fi

UNIT_TMP="${UNIT_FILE}.tmp.$$"
cat > "$UNIT_TMP" <<EOF
$UNIT_MARKER
[Unit]
Description=Zot OCI Registry (managed by kod)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=zot
Group=zot
ExecStart=$PREFIX/bin/zot serve $CONFIG_DIR/config.json
Restart=on-failure
RestartSec=3
LimitNOFILE=1048576
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=full
ReadWritePaths=$DATA_DIR

[Install]
WantedBy=multi-user.target
EOF
chmod 0644 "$UNIT_TMP"
chown root:root "$UNIT_TMP"
if [ -f "$UNIT_FILE" ] && cmp -s "$UNIT_TMP" "$UNIT_FILE"; then
  rm -f "$UNIT_TMP"
else
  if [ -f "$UNIT_FILE" ] && [ "$UPGRADE" -ne 1 ]; then
    rm -f "$UNIT_TMP"
    fail "existing $UNIT_FILE differs; use --upgrade to replace it"
  fi
  if [ -f "$UNIT_FILE" ]; then
    backup_file "$UNIT_FILE"
  fi
  mv -f "$UNIT_TMP" "$UNIT_FILE"
fi

systemctl daemon-reload || fail "systemctl daemon-reload failed"
systemctl enable zot.service >/dev/null || fail "could not enable zot.service"
systemctl restart zot.service || fail "could not start zot.service"

echo "Installed Zot $ZOT_VERSION into $PREFIX/bin"
"$PREFIX/bin/zot" --version 2>&1 | head -1 || true
"$PREFIX/bin/zli" --version 2>&1 | head -1 || true
echo "Config: $CONFIG_DIR/config.json"
echo "Data: $DATA_DIR"
echo "Certificate: $CERT_PATH"
echo "Private key: $KEY_PATH"
echo "CA certificate: $TLS_DIR/ca.crt (not installed into OS trust; configure client trust explicitly)"
echo "Service: systemctl status zot.service"
