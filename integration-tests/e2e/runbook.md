# Runbook — Kod v0.6.0 end-of-sprint three-VM E2E validation

This procedure was executed on Boudica (`192.168.99.16`) with VMware Workstation
Pro. It validates the accepted S01–S05 candidate (`feature/22-ease-of-use-oci`,
initially `6dc0bee`; any later defect-fix commits are recorded in the report)
on three fresh Ubuntu 26.04.1 LTS VMs, a three-node MicroK8s cluster, Zot
installed by `kod package-zot`/`deploy-zot`, and the offline CLI bundle
installed by `kod package-tools`/`deploy-tools`.

## 1. Lab facts and what is automated

- Lab directory: `D:\AgentWork\kod-e2e-2027-01-01` (Boudica). No VM images,
  archives or private keys are committed to git or placed in this repository.
- VMs: `kod-e2e-1` (control plane, Zot, driver), `kod-e2e-2` and `kod-e2e-3`
  (workers); each 4 vCPU, 8192 MB RAM, 100 GiB virtual disk converted as thin
  `twoGbMaxExtentSparse` split VMDKs.
- Network: bridged VMnet0 was attempted first and produced no reachable guest
  traffic. The verified NAT fallback was used: VMnet8, subnet
  `172.16.46.0/24`, static addresses `172.16.46.71` (VM1), `.72` (VM2), `.73`
  (VM3) outside the VMware DHCP pool, gateway `172.16.46.2`, DNS
  `172.16.46.2, 8.8.8.8`, guest interface `ens160`.
- **Automated:** `scripts/provision-boudica-lab.sh` creates the lab seeds, thin
  VMDKs and VMX files from the clean Ubuntu cloud image (run from WSL Ubuntu on
  Boudica; VMware `vmrun.exe` start/snapshot steps are manual commands shown
  below). `bootstrap-guest.sh`, `setup-microk8s-three-node.sh`,
  `install-zot-from-package.sh`, `install-tools-from-package.sh`,
  `run-sequence.py` and `collect-evidence.sh` automate guest setup, package
  installation, the serial sequence and evidence collection. What was actually
  run manually during S07 (for example `vmrun` starts, cloud-init seed
  regeneration and MicroK8s reset/join recovery on VM3) is recorded in the
  report and lab metadata.
- Old VMs (`D:\VMs\apt-cache`, `D:\AgentWork\kod-kodoci-e2e-*`) are never
  started, stopped, modified or deleted by this procedure.

## 2. Provision and boot the three VMs

1. On Boudica host, start the three VMs:

   ```powershell
   & 'D:\apps\VMware\VMware Workstation\vmrun.exe' -T ws start 'D:\AgentWork\kod-e2e-2027-01-01\kod-e2e-1.vmx' nogui
   & 'D:\apps\VMware\VMware Workstation\vmrun.exe' -T ws start 'D:\AgentWork\kod-e2e-2027-01-01\kod-e2e-2.vmx' nogui
   & 'D:\apps\VMware\VMware Workstation\vmrun.exe' -T ws start 'D:\AgentWork\kod-e2e-2027-01-01\kod-e2e-3.vmx' nogui
   ```

2. From WSL Ubuntu on Boudica, copy the lab SSH key to a private `/tmp` path
   (DrvFS does not enforce 0600) and confirm all three VMs respond:

   ```sh
   cp /mnt/d/AgentWork/kod-e2e-2027-01-01/ssh/id_ecdsa /tmp/s07.key && chmod 600 /tmp/s07.key
   ssh -i /tmp/s07.key ubuntu@172.16.46.71 hostname
   ssh -i /tmp/s07.key ubuntu@172.16.46.72 hostname
   ssh -i /tmp/s07.key ubuntu@172.16.46.73 hostname
   ```

3. Run `scripts/bootstrap-guest.sh` on each VM (via sudo). It installs
   `ca-certificates curl openssl jq tar xz-utils apache2-utils
   golang-github-containers-common` and `snapd` and enables NTP. The
   `golang-github-containers-common` package supplies Ubuntu's standard
   `/etc/containers/policy.json` required by the bundled Skopeo binary; this OS
   prerequisite is needed because `package-tools` bundles binaries, not
   `/etc/containers` configuration.

## 3. Three-node MicroK8s cluster

- Install `microk8s --classic` (1.35/stable, held) on all three VMs.
- VM1: `microk8s status --wait-ready --timeout 180`,
  `microk8s enable dns hostpath-storage`, export `microk8s config` to
  `/home/ubuntu/.kube/config` (0600, owner ubuntu).
- Workers: reset any fresh-install standalone cluster with
  `microk8s stop` / `microk8s reset --destroy-storage` if necessary, then join
  with a **single-use** token from `microk8s add-node --token-ttl 3600`:
  `microk8s join 172.16.46.71:25000/<token> --worker`.
- Gate: `kubectl get nodes -o wide` shows `kod-e2e-1`, `kod-e2e-2`,
  `kod-e2e-3` all `Ready`; `microk8s status` shows `dns` and
  `hostpath-storage` enabled; all system pods Running.
- Note from the actual run: `microk8s reset` can hang deleting the CNI manifest
  on a freshly installed worker. Kill the stuck reset/kubectl delete process and
  run `microk8s join` (this succeeded on VM3); record the recovery in evidence.

## 4. Candidate binary, signatures and trust anchor

- Build the candidate binary from the accepted branch and record its SHA-256.
- Generate **fresh per-run** signing keys and a trust anchor on the signing host
  or VM1, outside git, with mode 0600 for private keys and 0700 for the signing
  directory. Never commit keys or reuse production keys. The sequence run used
  VM1-local ephemeral P-521/P-384/ML-DSA-87 keys and a 7-day trust anchor.
- `deploy-zot` and `deploy-tools` verify signed archives against the trust
  anchor (`--trust-anchor` or `KOD_TRUST_ANCHOR_FILE`). The runner signs packages
  and populate outputs with `KOD_SIGNING_IDENTITY`, `KOD_SIGNING_KEY_P521_FILE`,
  `KOD_SIGNING_KEY_P384_FILE` and `KOD_SIGNING_KEY_MLDSA87_FILE`, and verifies
  with the matching anchor.

## 5. Zot through Kod packages

1. Build the Zot archive with `kod package-zot` using Zot 2.1.24 and `zli`; the
   signed archive and sidecars (`*.sha256`, `*.sig.json`, `*.sbom.sig.json`)
   are recorded by SHA-256.
2. Create a per-run random Zot username/password and bcrypt htpasswd file
   (for example with `openssl rand` and `htpasswd -i -B -c`) under
   `~/.config/kod-e2e/` mode 0600; never echo the password to logs or chat.
3. On VM1 as sudo, deploy with flags equivalent to:

   ```sh
   kod deploy-zot -p <kod-zot archive> --listen 172.16.46.71 --port 5000 \
     --san 172.16.46.71 --san kod-e2e-1 --htpasswd <htpasswd file> \
     --prefix /usr/local --config-dir /etc/zot --data-dir /var/lib/zot \
     --trust-anchor <trust anchor>
   ```

4. Verify `systemctl is-active zot.service`, TLS certificate ECDSA P-521 with
   the IP/hostname SANs, TLS `/v2/` returns 401 unauthenticated, and plain HTTP
   does not serve the registry.
5. Export `/etc/zot/tls/ca.crt` to all three nodes:
   install as `/usr/local/share/ca-certificates/kod-zot-ca.crt` and run
   `update-ca-certificates`; add
   `/var/snap/microk8s/current/args/certs.d/172.16.46.71:5000/{ca.crt,hosts.toml}`
   with `server = "https://172.16.46.71:5000"` and capabilities
   `["pull", "resolve"]`. Restart MicroK8s to load containerd config and wait
   for all nodes Ready. Do not use insecure or plain-HTTP registry flags.
6. Configure per-run registry auth for Skopeo (`~/.config/containers/auth.json`),
   Helm (`~/.config/helm/registry/config.json`) and ORAS/Docker
   (`~/.docker/config.json`) using password stdin; all files mode 0600. The
   Docker config is also the source for `kod-zot-pull` namespace secrets (built
   with `kubectl create secret ... --from-file=.dockerconfigjson=<file>`; the
   secret YAML is never logged).
7. Smoke test: ORAS artifact push/pull roundtrip; copy a tiny pause image into
   Zot with Skopeo (`registry.k8s.io/pause:3.10`); create a `kod-zot-pull`
   secret and patch the default ServiceAccount in a temporary namespace; confirm
   a three-node DaemonSet (image from Zot) rolls out with all pods Running, then
   delete the smoke namespace.

## 6. Offline CLI tools through Kod packages

- Build the tools archive with candidate `kod package-tools --os linux --arch
  amd64` on a connected build host where `skopeo` is on `PATH`. The S07 bundle
  contained Skopeo 1.21.0-dev, Helm 3.22.2, Helmfile 1.10.0, kubectl 1.38.0,
  ORAS 1.5.0 and candidate Kod v0.5.0 (the version string at `6dc0bee`), with
  sidecars and SBOM.
- Transfer the archive, sidecars, candidate `kod` binary and trust anchor to the
  VMs (S07 used a temporary HTTP server on the gateway LAN address to the guest
  NAT network, then verified SHA-256).
- Install on all three with
  `sudo kod deploy-tools -p <archive> --prefix /opt/kod-tools --trust-anchor <anchor>`;
  verify `/opt/kod-tools/bin/{kod,helm,helmfile,kubectl,oras,skopeo}`. Use
  `/opt/kod-tools/bin` first on `PATH` for all sequence commands.
- Skopeo note: `skopeo` fails with a missing trust policy unless
  `/etc/containers/policy.json` exists; provide it via the `containers-common`
  OS prerequisite above (never with an insecure registry bypass).

## 7. Frozen manifest and runner

- The manifest is `integration-tests/e2e/sequence-v0.6.0.yaml`, frozen after
  S05 acceptance with candidate commit `6dc0bee`. Every passing chart row in
  `docs/docs/reference/validated.md` (20 charts, including S04
  `external-secrets` and `keda`) and eight documented Helmfile examples
  (Getting Started, Istio/Kiali, helmfile-multifile and five S05 maintained
  examples) are entries. `metrics-server` (failed readiness), S04 blocked
  popular rows, Bitnami/retired charts and deferred S06 are recorded as
  exclusions.
- Copy the repository tree (`chartfiles`, `examples`, `integration-tests/e2e`)
  to VM1, for example `~/kod-e2e/repo`; the runner resolves repo-relative
  `-c`/`-f` paths to absolute paths and runs `kod package` in a per-case working
  directory. Evidence is written outside the repository.
- Validate with
  `python3 integration-tests/e2e/scripts/check-manifest.py` (or
  `run-sequence.py --check-manifest`); then run the sequence serially on VM1:

  ```sh
  export PATH=/opt/kod-tools/bin:$PATH
  python3 integration-tests/e2e/scripts/run-sequence.py \
    --manifest integration-tests/e2e/sequence-v0.6.0.yaml \
    --repo-root /home/ubuntu/kod-e2e/repo \
    --evidence-dir /home/ubuntu/kod-e2e/evidence/<run-id> \
    --trust-anchor /home/ubuntu/.config/kod-e2e/signing/kod-trust-anchor.yaml \
    --signing-env /home/ubuntu/.config/kod-e2e/signing.env \
    --docker-config /home/ubuntu/.docker/config.json \
    --kubeconfig /home/ubuntu/.kube/config \
    --tools-dir /opt/kod-tools/bin
  ```

- Runner controls: `--case ID` (repeatable), `--after ID`/`--from ID`,
  `--fail-fast`, `--keep-failed` (retains namespaces and working archives for
  triage), `--keep-artifacts`, `--resume` (skip cases recorded passed in
  `progress.ndjson`), `--force`, `--dry-run` and `--evidence-dir`. Cases are
  strictly serial.
- For each case the runner:
  1. Deletes any prior listed namespaces (never `default`), captures CRDs,
     creates the namespaces, applies the `kod-zot-pull` secret from the Docker
     config and patches the default ServiceAccount.
  2. Runs pre-package repository commands, then `kod --ci --trust-anchor ...
     package --cleanup` (candidate defaults: `.kodpkg` plus `.kodoci` expected),
     inspects `.kodoci` with `kod oci inspect --json` and verifies the `.kodpkg`
     signature.
  3. Runs `kod populate --no-docker-fallback` to require OCI Helm chart storage
     and checks `kod-oci-charts.yaml` inside the `.kodapp`.
  4. Runs `kod deploy --wait -s kod-zot-pull` from the `.kodapp` (chart: `-n`,
     `-d`, optional `-f`; Helmfile: `-f` state-values only).
  5. Verifies every Helm release is `deployed`, every expected pod is Ready
     (Succeeded job pods allowed), and all pod container images come from
     `172.16.46.71:5000`.
  6. Runs `kod destroy`, confirms releases are gone, records retained CRDs and
     namespace ownership/retention, then resets non-default namespaces for the
     next case. Large working archives are removed after the case unless
     `--keep-artifacts`/`--keep-failed` is requested.

## 8. Evidence layout and gates

Evidence lives outside git, e.g. on VM1 under
`/home/ubuntu/kod-e2e/evidence/<run-id>/`:

```text
manifest-frozen.yaml         copy of the frozen manifest used for the run
progress.ndjson              immediate per-event log
summary.json / summary.md    per-case stage status, timing and message
cases/<id>/prepare/          namespace/secret/CRD setup logs
cases/<id>/package.log       package command output
cases/<id>/oci-inspect.log   .kodoci inspection JSON/evidence
cases/<id>/verify-package.log signature/SBOM/checksum verification
cases/<id>/populate.log      populate output; kodapp-listing.txt; kod-oci-charts.yaml.txt
cases/<id>/deploy.log        deploy command output
cases/<id>/verify/           helm status, pods/workloads, images
cases/<id>/destroy/          destroy log, post-destroy status, retained CRDs, cleanup
```

Pass/fail gates per case:

- **Package:** exit 0; `.kodpkg` created; `.kodoci` present by default; OCI
  inspect succeeds; package verify against the trust anchor succeeds.
- **Populate:** exit 0 with `--no-docker-fallback`; `.kodapp` created;
  `kod-oci-charts.yaml` recorded in the archive (S03 chart storage exercised).
- **Deploy:** exit 0 with `--wait`; Helm release status `deployed`.
- **Verify:** expected pods Ready (or Succeeded jobs); for pod-less ConfigMap
  Helmfile fixtures readiness is Helm deployed only; all container images are
  from the Zot registry.
- **Destroy:** exit 0; releases absent; no Kod-owned namespace remains; retained
  cluster-scoped CRDs are recorded explicitly as expected exceptions.
- Overall: every entry has `passed` or an explicit `blocked` result with logs
  and reason; no unrecorded failures. A failure on an entry marked
  `expectedBlocked` is recorded as `blocked`; any other failure is `failed`.
  Product defects are fixed separately, reviewed/committed, and affected cases
  rerun; never relax gates or skip tests to pass.

## 9. Recovery, reruns and cleanup

- Rerun a single entry with `--case <id>`; rerun all non-passed entries with
  `--resume`; continue from a point with `--after <id>`. Progress is appended,
  summary JSON/Markdown is merged and retains earlier case results.
- On failure, logs are preserved; `--keep-failed` retains cluster resources and
  working archives for triage. Without it, namespaces are reset and large
  archives removed.
- Before the sequence starts, take a clean snapshot (`pre-e2e`) of all three
  VMs after Zot/tools/smoke checks (powered-off disk snapshot is sufficient and
  avoids a memory-state image). Record snapshot names.
- After the run, collect a compact archive with
  `scripts/collect-evidence.sh <evidence-dir> <output.tar.gz>` (excludes
  `work/` and `.kodpkg`/`.kodoci`/`.kodapp` archives), copy it to the workspace
  evidence directory, and remove per-run credentials (`zot-credentials`,
  `htpasswd`, signing keys, auth files, pull-secret temp files) when agreed.
- Go/no-go: recommend v0.6.0 PR to `develop` only if every non-excluded entry
  passed or is an explicitly accepted blocked upstream fixture and no
  unresolved product defect remains.
