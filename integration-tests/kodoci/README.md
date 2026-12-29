# Kod `.kodoci` end-to-end tests on Zot and MicroK8s

This folder contains repeatable Ubuntu VM setup and test scripts for the optional
`.kodoci` OCI wrapper produced by Kod. They are intended for a fresh Ubuntu 26.04 LTS
VM with no public exposure; do not run them against a production host.

## Files

- `setup-ubuntu-zot-microk8s.sh` — configures a local TLS Zot 2.1.24 registry
  (systemd), local CA/server certificate, htpasswd test user, MicroK8s classic
  mode, containerd CA trust, default namespace pull secret and target-user kubeconfig.
- `run-kodoci-tests.sh` — inspects three `.kodoci` files and deploys them in
  sequence with `kod deploy -p <file.kodoci>`, verifying Helm/pod readiness and
  image references through Zot.

## Setup

Run as root from the target user's sudo session (so `SUDO_USER` is set), or set
`TARGET_USER` explicitly:

```shell
sudo TARGET_USER=kod ./setup-ubuntu-zot-microk8s.sh
```

Useful defaults (override via environment):

- `ZOT_HOST=zot.kod.test`, `ZOT_PORT=5000`, `ZOT_BIND_ADDRESS=127.0.0.1`
- `ZOT_VERSION=2.1.24`, `ORAS_VERSION=1.5.0`, `HELM_VERSION=v3.20.0`
- `PULL_SECRET=kod-zot-pull`

The script generates a local ECDSA P-521 (`secp521r1`) CA and server certificate
with SANs for `ZOT_HOST` and the bind/loopback addresses, installs the CA in the
OS trust store, writes
`/etc/zot/config.json` and `/etc/systemd/system/zot.service`, and adds
`127.0.0.1 zot.kod.test` to `/etc/hosts` if missing. Zot listens only on the
loopback bind address by default and uses htpasswd bcrypt authentication.

Credentials are generated locally and written with mode `0600` to
`/home/<TARGET_USER>/.config/kod-zot/credentials` (`ZOT_USER` and `ZOT_PASSWORD`).
They are not printed. To supply your own values instead, export
`ZOT_TEST_USER` and `ZOT_TEST_PASSWORD` before the first run (or pre-create the
credentials file as the target user).

MicroK8s is installed with `snap install microk8s --classic`, DNS and
hostpath-storage add-ons are enabled, and containerd is configured with
`/var/snap/microk8s/current/args/certs.d/zot.kod.test:5000/` (CA plus
`hosts.toml`). The default namespace ServiceAccount gets the `kod-zot-pull`
imagePullSecret. The kubeconfig is exported to the target user's
`~/.kube/config` with mode `0600`.

The script is idempotent: existing certificates, credentials, binaries and
microk8s installation are reused; rerunning it refreshes configuration and
restarts services safely.

## Creating the three test `.kodoci` files

Use the released Kod v0.2.0 CLI to create each `.kodpkg` (the charts are
NiFiKop, cert-manager and postgresql as documented in
`docs/docs/reference/validated.md`), then wrap each archive with the current
Kod binary:

```shell
# build current Kod on the VM or copy the approved binary to KOD_BIN
KOD_BIN=/path/to/kod

# create v0.2.0 .kodpkg files using the released Kod v0.2.0 CLI, then:
"${KOD_BIN}" oci pack -p /tmp/kod-nifikop-1.17.0.kodpkg --arch amd64 -o /tmp/kodoci/kod-nifikop-1.17.0.kodoci
"${KOD_BIN}" oci pack -p /tmp/kod-cert-manager-v1.20.2.kodpkg --arch amd64 -o /tmp/kodoci/kod-cert-manager-v1.20.2.kodoci
"${KOD_BIN}" oci pack -p /tmp/kod-postgres-0.1.0.kodpkg --arch amd64 -o /tmp/kodoci/kod-postgres-0.1.0.kodoci
```

Do not commit `.kodpkg` or `.kodoci` binaries to the repository; keep them in a
temporary evidence directory such as `/tmp/kodoci`.

## Running the tests

Run as the target user (the owner of `~/.kube/config` and the Zot credentials
file):

```shell
KOD_BIN=/path/to/kod \
KODOCI_DIR=/tmp/kodoci \
./run-kodoci-tests.sh
```

Or pass three explicit files:

```shell
./run-kodoci-tests.sh /tmp/kodoci/*.kodoci
```

Environment overrides: `ZOT_HOST`, `ZOT_PORT`, `ZOT_USER`/`ZOT_PASSWORD`,
`ZOT_CREDENTIALS_FILE`, `KUBECONFIG`, `KUBECTL`, `HELM`, `SKOPEO`, `PULL_SECRET`,
`EVIDENCE_DIR`, `WAIT_TIMEOUT`, `CLEANUP_ON_SUCCESS=1`.

The runner:

1. logs in skopeo to Zot using the credentials file (password via stdin, never
   printed), so `kod deploy` can copy containers through TLS;
2. runs `kod oci inspect -p <file>` and `kod oci inspect --json`, validating the
   JSON report; `kod oci unpack` restores the inner `.kodpkg` and verifies its
   SHA-256 against the layer digest from inspect;
3. deploys in dependency order (cert-manager first, then the others) with
   `kod deploy -p <file.kodoci> --wait -s kod-zot-pull` into per-package
   namespaces (`cert-manager`, `nifikop`, `postgres`), first copying the
   default-namespace pull secret and patching each namespace's default
   ServiceAccount;
4. verifies `helm status`, `helm list`, pod readiness (`kubectl wait`) and that
   every container image reference points at the Zot registry host;
5. writes per-package logs under `EVIDENCE_DIR` and exits non-zero if any
   inspection or deployment fails.

`helm` and `kubectl` use the target user's `KUBECONFIG`; no insecure registry
options are used in the secure path.
