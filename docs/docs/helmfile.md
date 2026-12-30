# helmfile support

Kod v0.4.0 adds packaging and offline deployment of a **single Helmfile**.
With [helmfile](https://helmfile.readthedocs.io/) you define the order and
default configuration of multiple Helm charts to install. The Helm charts within
a Helmfile can be installed in different Kubernetes namespaces, and the same chart
can be installed multiple times with different release names, namespaces and values.

Helmfile support in this sprint accepts a local Helmfile YAML file with static
YAML `repositories` and `releases` entries. The Helmfile is preserved in the
package, charts and container images are packaged once per unique chart, and
deploy runs `helmfile sync` against package-local chart paths without repository
access.

## Prerequisites

The external Helmfile CLI is required on `PATH`. The documented tested minimum is
**Helmfile 1.0.0** (tested with 1.0.0 and 1.10.0). Kod checks the version before
packaging or deploying a Helmfile package and fails fast with an installation
hint. Kod never downloads Helmfile, Helm plugins or charts during deploy.
Helm is also needed, and container packaging uses `skopeo` as for chart packages.

## Packaging a helmfile as a kod package

Pass the local Helmfile file to `kod package -c`:

```sh
kod package -c ./helmfile.yaml
```

- `-r/--registry` and `--chart-version` are not used with a Helmfile input;
  repositories and chart versions are defined in the Helmfile.
- `-f/--values` is a Helmfile state-values override file (passed to Helmfile's
  state-values handling), not a per-chart Helm values file.
- Chart references can use a repository name declared in the Helmfile
  `repositories` list, an `oci://` URL, or a local chart folder/archive path
  relative to the Helmfile.
- Inline release values and local release values files are preserved in the
  package. Release order, release names, namespaces, `createNamespace` and chart
  versions are recorded in `kod-package.yaml` under `helmfile`.
- `kod-package.yaml` also records a nested `deploy.list`: the strict-ordered
  explicit installable allow-list. Each entry has `name`, `namespace`, `chart`
  (packaged chart key) and `version`. Bundled chart dependencies remain available
  to Helm and their images are packaged, but are not added to `helmfile.charts`,
  `helmfile.releases` or `deploy.list` unless explicitly referenced as Helmfile
  releases. The preserved original Helmfile remains authoritative for release
  order and `needs`/conditions; deploy runs the `helmfile` CLI against an offline
  state derived from it with only chart/value paths rewritten.
- The package uses the existing `.kodpkg` archive and `format`/`formatVersion: "1"`
  and top-level `arch` conventions; `--oci` still creates an unchanged `.kodoci`
  wrapper. `kod populate` creates a `.kodapp` with per-chart image values and the
  preserved Helmfile assets for deploy-only use.

A minimal Helmfile for the [Helmfile Getting Started](https://helmfile.readthedocs.io/en/latest/#getting-started)
example looks like:

```yaml
repositories:
  - name: prometheus-community
    url: https://prometheus-community.github.io/helm-charts
releases:
  - name: my-prometheus
    namespace: monitoring
    createNamespace: true
    chart: prometheus-community/prometheus
    version: 29.4.0
    values:
      - server:
          persistentVolume:
            enabled: false
```

Add a second release (for example `my-grafana` from the `grafana` repository)
and package/deploy again to update the installation.

## Istio and Kiali example

[`examples/istio-kiali/helmfile.yaml`](https://github.com/bilberrysoftware/kod/blob/main/examples/istio-kiali/helmfile.yaml)
is a pinned Istio 1.32.2 plus Kiali 2.36.1 example with six releases in order:
`istio-base`, `istiod`, an egress gateway (`ClusterIP`) in
`istio-egress-gateway-system`, an administrative ingress gateway (`LoadBalancer`)
in `istio-admin-ingress-gateway-system`, an application ingress gateway
(`LoadBalancer`) in `istio-app-ingress-gateway-system`, then Kiali in
`istio-system`. Each gateway release has distinct selector labels from its own
values file under `chartfiles/istio/`; Kiali uses `chartfiles/kiali/values.yaml`.

```sh
kod package -c examples/istio-kiali/helmfile.yaml
kod deploy -p /tmp/kod-istio-kiali-<version>-linux-amd64.kodpkg \
  -r https://zot.kod.test:5000 -s kod-zot-pull --create-secret --cleanup
```

The example packages four charts and three images (`istio/pilot:1.32.2`,
`istio/proxyv2:1.32.2` and `kiali/kiali:v2.36.1`). Kiali is deployed for
readiness only and no Istio `Gateway` or `VirtualService` resources are created.
The ingress LoadBalancer services may remain `<pending>` for an external IP on
MicroK8s without MetalLB. Test cleanup removes the releases and namespaces;
Helm's resource policy retains the 15 documented cluster-scoped Istio CRDs.
See [`examples/istio-kiali/README.md`](https://github.com/bilberrysoftware/kod/blob/main/examples/istio-kiali/README.md)
and [`integration-tests/istio-kiali/run-istio-kiali-e2e.sh`](https://github.com/bilberrysoftware/kod/blob/main/integration-tests/istio-kiali/run-istio-kiali-e2e.sh)
for details and repeatable verification.

## Installing a helmfile kod package

Deploy a Helmfile `.kodpkg`, `.kodoci` or `.kodapp` as usual with `-p`. Kod copies
the packaged images into the target registry (unless using a populated `.kodapp`),
generates package-local chart image override values, builds an offline Helmfile
state file pointing at packaged charts/values, and runs `helmfile sync` in release
order (`--concurrency 1`, with dependency/repository refresh disabled).

```sh
kod deploy -p /tmp/kod-my-helmfile-<version>-linux-amd64.kodpkg \
  -r https://registry.example.com:5000 -s kod-zot-pull
```

- Release names and namespaces come from the Helmfile; **`-d` and explicit `-n`
  are rejected** for Helmfile packages.
- **`-f/--values` is a Helmfile state-values override file** passed to
  `helmfile sync --state-values-file`; it is not an individual chart values
  override. Multiple `-f` files are passed in order.
- `-r`, `-j`, `-s`, `--create-secret`, `--no-digests`, `--no-install`, `--cleanup`,
  `--os`/`--arch` and `--allow-latest-tag` keep their existing roles.
- Deploy uses only packaged charts and values; it does not contact remote chart
  repositories or download Helm plugins.

## Namespace configuration and teardown

Generate an opt-in namespace configuration file (or use
[`examples/kod-namespaces.yaml`](https://github.com/bilberrysoftware/kod/blob/main/examples/kod-namespaces.yaml)),
validate and embed it unchanged at packaging time, and let deploy create and
label any namespaces Kod owns before Helmfile runs:

```sh
kod generate namespaces -n myapp --istio
kod package -c examples/istio-kiali/helmfile.yaml --namespaces kod-namespaces.yaml
kod deploy -p /tmp/kod-istio-kiali-<version>-linux-amd64.kodpkg \
  -r https://zot.kod.test:5000 -s kod-zot-pull --create-secret
kod destroy -p /tmp/kod-istio-kiali-<version>-linux-amd64.kodpkg
```

`kod deploy` applies entries in file order before container copying and before
`helmfile sync`. Only namespaces Kod creates receive the ownership labels
`app.kubernetes.io/managed-by: kod`, `app.kubernetes.io/name: <package>` and
`app.kubernetes.io/instance: <package>` (plus annotation
`kod.bilberrysoftware.com/package-version`); pre-existing namespaces are left
untouched. `kod destroy` removes the Helmfile releases first and then deletes
only namespaces matching that full ownership selector; it preserves pre-existing
or unlabelled namespaces, including a namespace listed in the package file that
already existed. Helmfile packages reject `-d` and explicit `-n` for destroy,
and `-f/--values` passes Helmfile state-values override files.

## Cleaning up a test deployment

For an offline package-generated state file, `helmfile destroy` needs
`--skip-deps --skip-refresh` (the packaged charts have local dependencies and no
repository configuration should be contacted). Helmfile/Helm uninstall removes the
releases but does not remove namespaces created through `createNamespace`; test
cleanup should delete those namespaces explicitly and verify no releases remain.

## Next steps

You can now:-

- Read other [Command Examples](reference/examples.md)
