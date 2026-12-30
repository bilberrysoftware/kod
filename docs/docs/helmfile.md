# Helmfile support

Kod packages and deploys a **single local Helmfile** offline. With
[helmfile](https://helmfile.readthedocs.io/) you define the order and default
configuration of multiple Helm charts to install. Charts within a Helmfile can
target different Kubernetes namespaces, and the same chart can be installed
multiple times with different release names, namespaces and values.

Kod preserves the original Helmfile, packages each unique chart and all required
container images once, and runs `helmfile sync` at deploy time against
package-local chart paths and release values, so the target environment needs no
chart repository access. Optional namespace configuration and teardown are also
supported.

## Prerequisites

- The external **Helmfile CLI** must be on `PATH`. The tested minimum is
  **Helmfile 1.0.0** (validated with 1.0.0 and 1.10.0). Kod checks the version
  before packaging or deploying a Helmfile package and fails fast with an
  installation hint if it is missing or too old. Kod never downloads Helmfile,
  Helm plugins or charts during packaging or deployment. Follow the
  [Helmfile installation instructions](https://helmfile.readthedocs.io/en/latest/#installation)
  and verify the installation with `helmfile --version`.
- [Helm](https://helm.sh/docs/intro/install/) is required for chart packaging and
  Helmfile release execution.
- [Skopeo](https://github.com/containers/skopeo/blob/main/install.md) is required
  for container image packaging and copying into the target registry.
- `kubectl` with a working kubeconfig is required for deploy-time namespace setup,
  namespace permission checks, pull-secret creation and `kod destroy`.
- The optional `.kodoci` OCI wrapper requires the external
  [ORAS CLI](https://oras.land/docs/installation) v1.5.0 or later on `PATH`; it is
  not needed for `.kodpkg` or `.kodapp` workflows.
- Deploying a `.kodpkg` or `.kodoci` requires a target container registry and a
  `skopeo login` to that registry. A populated `.kodapp` does not require registry
  write credentials or `skopeo`.

## What a Helmfile package contains

`kod package -c ./helmfile.yaml` accepts one local static YAML Helmfile with
`repositories` and `releases` entries:

- Chart references can use a repository name declared in the Helmfile
  `repositories` list, an `oci://` URL, or a local chart folder/archive path
  relative to the Helmfile.
- Release names must be unique; each release requires a chart. Release order,
  namespaces, `createNamespace`, inline values and local release values files are
  preserved. `needs` and release conditions remain authoritative in the preserved
  Helmfile.
- Dynamic Helmfile constructs such as `bases`, `environments`, `templates` and
  top-level `hooks`, and `.gotmpl` Helmfiles, are not supported and are rejected
  clearly.
- Each unique chart is packaged once, with bundled dependency subcharts available
  to Helm and their container images packaged. Dependency subcharts are not added
  to `helmfile.charts`, `helmfile.releases` or `deploy.list` unless they are
  explicitly referenced as Helmfile releases.
- `kod-package.yaml` records `helmfile.charts`, `helmfile.releases` and a nested
  strict-ordered `deploy.list`. Each `deploy.list` entry contains `name`,
  `namespace`, `chart` (packaged chart key) and `version`.
- `-r/--registry` and `--chart-version` are not used with a Helmfile input;
  repositories and chart versions belong in the Helmfile.
- `-f/--values` on `package` and `deploy` is a **Helmfile state-values override
  file**, not a per-chart Helm values file. See [Overrides](#overrides).

Packages may not contain multiple independent Helmfiles, an uber-package of
multiple `.kodpkg` archives, or remote repository access at deploy time. To
package several independent Helmfiles, create one package per Helmfile. Chart
dependencies are not deployed as separate Helmfile releases.

## Packaging a Helmfile

Pass the local Helmfile path to `kod package -c`:

```sh
kod package -c ./helmfile.yaml
```

Optional packaging flags include `--namespaces FILE` to embed a validated
[`kod-namespaces.yaml`](#namespace-configuration-and-teardown), `--oci` to also
create a `.kodoci` wrapper, `-f state-values.yaml` for Helmfile state values,
`--os`/`--arch` for one target platform, and `--hide-registries` for registry
name hiding.

The package uses the existing `.kodpkg` archive with `format: kod-package`,
`formatVersion: "1"` and top-level `arch`. It contains the preserved original
Helmfile under `helmfile/`, materialised release values under
`helmfile/values/`, packaged charts and generated hints under `charts/`, and
container archives under `containers/`. If supplied, the original
`kod-namespaces.yaml` bytes are stored at the package root.

A minimal Helmfile for the
[Helmfile Getting Started](https://helmfile.readthedocs.io/en/latest/#getting-started)
example:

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

Add a second release, another namespace or the same chart with a different
release name and values file, then package and deploy again to update the
installation.

## Populate and deploy-only workflow

For environments where the deployer should not have registry write credentials,
populate the package into a `.kodapp`:

```sh
kod populate -p /tmp/kod-my-helmfile-<version>-linux-amd64.kodpkg \
  -r https://registry.example.com:5000 -o ./my-helmfile.kodapp
```

`kod populate` copies the packaged images to the target registry and writes a
`.kodapp` archive containing the packaged charts, hints, preserved Helmfile
assets, release values, per-chart image values, the optional namespace
configuration file, `kod-package.yaml`, `kod-package-local.yaml` and
`kod-app.yaml`. Deploy the resulting `.kodapp` without `-r` or registry write
access:

```sh
kod deploy -p ./my-helmfile-linux-amd64.kodapp -s kod-zot-pull --create-secret
```

`.kodoci` wrappers created with `kod package --oci` or `kod oci pack` contain the
exact inner `.kodpkg` including its namespace configuration and can be passed
directly to `kod deploy -p`.

## Deploying a Helmfile package

Deploy a Helmfile `.kodpkg`, `.kodoci` or `.kodapp` with `-p`:

```sh
kod deploy -p /tmp/kod-my-helmfile-<version>-linux-amd64.kodpkg \
  -r https://registry.example.com:5000 -s kod-zot-pull --create-secret --cleanup
```

Kod validates the package, applies any namespace configuration (unless
`--no-install`), copies packaged images to the target registry, generates
per-chart image override values, builds an offline Helmfile state by rewriting
only chart and values paths in the preserved Helmfile, and runs `helmfile sync`
with `--concurrency 1 --skip-deps --skip-refresh`. It never scans `charts/` for
installable releases and never contacts a remote chart repository or downloads
Helm plugins during deploy.

- Release names and namespaces come from the Helmfile. **`-d/--deployment` and
  explicit `-n/--namespace` are rejected** for Helmfile packages.
- `-f/--values` files are passed as `helmfile sync --state-values-file` in
  command-line order; see [Overrides](#overrides).
- `-r`, `-j`, `-s`, `--create-secret`, `--no-digests`, `--no-install`,
  `--cleanup`, `--os`/`--arch` and `--allow-latest-tag` keep their existing
  roles.
- The preserved Helmfile remains authoritative for release order, `needs`,
  conditions, namespaces and release values.

### Release ordering and multiple namespaces

Releases run in the order defined by the Helmfile, with `needs` and conditions
honoured by Helmfile itself. The strict-ordered `deploy.list` prevents dependency
subcharts or packaged-only charts from being installed as independent releases.

The same chart can be packaged once and released into multiple namespaces. For
example, three gateway releases can share the `gateway` chart with different
release names, namespaces, service types and selector labels:

```yaml
releases:
  - name: istio-egress-gateway
    namespace: istio-egress-gateway-system
    createNamespace: true
    chart: istio/gateway
    version: 1.32.2
    values:
      - ./chartfiles/istio/egress-gateway-values.yaml
  - name: istio-admin-ingress-gateway
    namespace: istio-admin-ingress-gateway-system
    createNamespace: true
    chart: istio/gateway
    version: 1.32.2
    values:
      - ./chartfiles/istio/admin-ingress-gateway-values.yaml
```

The `gateway` chart is packaged once; its generated image overrides apply to all
three gateway releases, while each release keeps its own values file for service
type and selector labels.

## Overrides

For Helmfile packages, `-f/--values` is a **Helmfile state-values override file**
for both `kod package` and `kod deploy`. It is not an individual chart values
file. Repeat the flag to pass multiple files in order; deploy passes them to
Helmfile as `--state-values-file`. Use release `values` entries in the Helmfile for
per-release chart configuration, and package-time values files for chart-specific
image defaults or detection hints as you would for Helm charts.

Chart images resolved and copied to the local registry are overridden through
Kod-generated per-chart values files, which are applied after each release's
preserved values so the local registry references win. `--no-digests` generates
tag-only image references where required.

## Namespace configuration and teardown

Namespace configuration is opt-in through `kod-namespaces.yaml`. Generate a
starter file (or use [`examples/kod-namespaces.yaml`](https://github.com/bilberrysoftware/kod/blob/main/examples/kod-namespaces.yaml)):

```sh
kod generate namespaces -n myapp --istio
```

`kod generate namespaces` writes `kod-namespaces.yaml` in the current directory
and refuses to overwrite an existing file. With no options it writes a commented
example entry; repeat `-n/--namespace` to pre-fill entries in argument order, and
add `--istio` to set the `istio-injection: enabled` label on each pre-filled
entry. The file format is strict:

```yaml
format: kod-namespaces
formatVersion: "1"
namespaces:
  - name: myapp
    labels:
      istio-injection: enabled
    annotations:
      example.com/owner: platform-team
```

Each namespace entry requires a valid Kubernetes namespace name and optional
string `labels` and `annotations` maps. Duplicate names, unknown fields,
non-string values and reserved Kod ownership keys are rejected. Reserved labels
are `app.kubernetes.io/managed-by`, `app.kubernetes.io/name` and
`app.kubernetes.io/instance`; annotations under `kod.bilberrysoftware.com/` are
also reserved.

Validate and embed the original file bytes unchanged with `--namespaces`:

```sh
kod package -c examples/istio-kiali/helmfile.yaml --namespaces kod-namespaces.yaml
```

At deploy time Kod processes entries in file order after unpacking and validating
the package, and before container copying and Helm/Helmfile execution (and before
Helmfile hooks). Missing namespaces are created with `kubectl` and receive the
user's labels and annotations followed by Kod ownership metadata:

- labels `app.kubernetes.io/managed-by: kod`,
  `app.kubernetes.io/name: <package name>` and
  `app.kubernetes.io/instance: <deployment identity>`;
- annotation `kod.bilberrysoftware.com/package-version: <package version>`.

Deployment identity is the Helmfile package name. Existing namespaces are left
completely unchanged: no labels, annotations or ownership metadata are added.
`--no-install` and `kod populate` do not create or change cluster namespaces.

To have release namespaces owned and later removed by `kod destroy`, list them in
`kod-namespaces.yaml` as well. Namespaces created only by Helmfile's
`createNamespace: true` are not Kod-owned and are left behind by `kod destroy`.
Do not add the `istio-injection` label to Istio control-plane or gateway
namespaces unless your own installation requires it.

Tear down a Helmfile deployment and its Kod-owned namespaces with `kod destroy`:

```sh
kod destroy -p /tmp/kod-istio-kiali-<version>-linux-amd64.kodpkg
```

For Helmfile packages, `kod destroy` rebuilds the offline state from the
preserved Helmfile and runs `helmfile destroy --file <state> --skip-deps
--skip-refresh` (preserving Helmfile's reverse release order and hooks), then
queries namespaces by the full ownership label selector for the package and
instance and deletes only those matches. It does not fall back to the current
`kod-namespaces.yaml` list, so pre-existing or unlabelled namespaces survive.
`-f/--values` passes the same Helmfile state-values override files used at
deploy. `-d` and explicit `-n` are rejected for Helmfile destroy. Release
removal failure aborts before namespace deletion.

If the package has no namespace configuration and Helmfile created namespaces
through `createNamespace: true`, `kod destroy` removes the releases but leaves
those namespaces; delete test namespaces explicitly after confirming no releases
remain. Helmfile and Helm uninstall also leave namespace-scoped resources created
outside releases to their owners; Helm's resource policy retains the Istio CRDs
installed by `istio-base`.

## Limitations

- One local static Helmfile per package; multiple independent Helmfiles and
  uber-packages are not supported.
- Helmfile 1.0.0 or later must be installed on `PATH`; Kod never downloads
  Helmfile, Helm plugins or charts during deploy.
- Remote repository access is not used during deploy; chart references must be
  resolvable and packaged during `kod package`.
- Bundled chart dependencies are packaged for Helm but are not independent
  Helmfile releases.
- Chart image overrides are generated once per unique chart and apply to all
  releases of that chart; per-release configuration belongs in release values.
- Only namespaces explicitly listed in `kod-namespaces.yaml` and created by Kod
  carry ownership metadata. Namespaces created by Helm/Helmfile or already
  existing are not removed by `kod destroy`.
- Ingress `LoadBalancer` services may remain pending an external IP on clusters
  without a load-balancer controller such as MetalLB; this affects service
  exposure rather than release installation.

## Istio and Kiali example

The checked-in example
[`examples/istio-kiali/helmfile.yaml`](https://github.com/bilberrysoftware/kod/blob/main/examples/istio-kiali/helmfile.yaml)
packages Istio 1.32.2 (`base`, `istiod` and three `gateway` releases) plus Kiali
2.36.1 using the official Istio
(`https://blob.istio.io/istio-release/charts`) and Kiali
(`https://kiali.org/helm-charts`) chart repositories. Release-specific values are
under [`chartfiles/istio/`](https://github.com/bilberrysoftware/kod/tree/main/chartfiles/istio)
and [`chartfiles/kiali/`](https://github.com/bilberrysoftware/kod/tree/main/chartfiles/kiali);
see [`examples/istio-kiali/README.md`](https://github.com/bilberrysoftware/kod/blob/main/examples/istio-kiali/README.md)
for the layout and verification notes.

| Order | Release | Namespace | Chart version | Service / purpose |
|-------|---------|-----------|---------------|-------------------|
| 1 | `istio-base` | `istio-system` | `base` 1.32.2 | Installs the Istio CRDs |
| 2 | `istiod` | `istio-system` | `istiod` 1.32.2 | Control plane and gateway injector |
| 3 | `istio-egress-gateway` | `istio-egress-gateway-system` | `gateway` 1.32.2 | Egress gateway, `ClusterIP` |
| 4 | `istio-admin-ingress-gateway` | `istio-admin-ingress-gateway-system` | `gateway` 1.32.2 | Administrative ingress gateway, `LoadBalancer` |
| 5 | `istio-app-ingress-gateway` | `istio-app-ingress-gateway-system` | `gateway` 1.32.2 | Application ingress gateway, `LoadBalancer` |
| 6 | `kiali` | `istio-system` | `kiali-server` 2.36.1 | Kiali readiness only |

Each gateway release has a distinct selector/label pair from its own values file:
`istio-egress-gateway`/`egressgateway`,
`istio-admin-ingress-gateway`/`admin-ingressgateway` and
`istio-app-ingress-gateway`/`app-ingressgateway`. The values files also pin the
Istio `docker.io/istio` hub/tag and `proxyv2` image so discovery and offline
packaging are reproducible. The `gateway` chart is packaged once and released
three times; `istio-base` installs 15 Istio CRDs; `istiod` injects the local
`proxyv2` image into the gateway pods. Kiali is deployed in `istio-system` for
readiness only; no Istio `Gateway` or `VirtualService` resources are created.

A release-less application namespace can be pre-labelled with the Istio injection
label from the checked-in
[`examples/kod-namespaces.yaml`](https://github.com/bilberrysoftware/kod/blob/main/examples/kod-namespaces.yaml),
equivalent to `kod generate namespaces -n myapp --istio`:

```yaml
format: kod-namespaces
formatVersion: "1"
namespaces:
  - name: myapp
    labels:
      istio-injection: enabled
    annotations:
      example.com/owner: platform-team
```

To package, deploy and tear down the example:

```sh
helm repo add istio https://blob.istio.io/istio-release/charts
helm repo add kiali https://kiali.org/helm-charts
kod generate namespaces -n myapp --istio
kod package -c examples/istio-kiali/helmfile.yaml --namespaces kod-namespaces.yaml
kod deploy -p /tmp/kod-istio-kiali-<version>-linux-amd64.kodpkg \
  -r https://registry.example.com:5000 -s kod-zot-pull --create-secret --cleanup
kod destroy -p /tmp/kod-istio-kiali-<version>-linux-amd64.kodpkg
```

Add entries for `istio-system`, `istio-egress-gateway-system`,
`istio-admin-ingress-gateway-system` and `istio-app-ingress-gateway-system` to
`kod-namespaces.yaml` (with empty `labels: {}`/`annotations: {}`) if you want Kod
to create and own those release namespaces so `kod destroy` removes them too.
Namespaces created only by Helmfile's `createNamespace: true` remain after
destroy.

The package contains four unique charts, six releases and three archived images
(`docker.io/istio/pilot:1.32.2`, `docker.io/istio/proxyv2:1.32.2` and
`quay.io/kiali/kiali:v2.36.1` in the verified build; check the package metadata
for your resolved digest values). `deploy.list` is strict-ordered as
`istio-base`, `istiod`, `istio-egress-gateway`,
`istio-admin-ingress-gateway`, `istio-app-ingress-gateway`, `kiali`; the shared
`gateway` chart is not deployed as a dependency-only entry.

Verified offline on a MicroK8s/Zot test environment (MicroK8s v1.35.6, Helm
3.20.0, Helmfile 1.10.0): all six releases reached `deployed` in order, the
istiod, three gateway and Kiali pods were Ready, gateway selectors and service
types matched the table, and all pod images came from the local registry. The
`.kodoci` and `.kodapp` deploy-only paths were also verified, including
namespace configuration and teardown. The ingress `LoadBalancer` services remain
`<pending>` for an external IP without MetalLB; test teardown retained the 15
cluster-scoped Istio CRDs while removing the releases and Kod-owned namespaces.

For repeatable automation, see
[`integration-tests/istio-kiali/README.md`](https://github.com/bilberrysoftware/kod/blob/main/integration-tests/istio-kiali/README.md).

## Next steps

You can now:-

- Read other [Command Examples](reference/examples.md)
- Read the [Istio and Kiali example notes](https://github.com/bilberrysoftware/kod/blob/main/examples/istio-kiali/README.md)
