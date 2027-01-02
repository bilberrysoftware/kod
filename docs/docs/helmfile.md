# Helmfile support

Kod packages and deploys a **local Helmfile tree** offline. With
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
    **Helmfile 1.10.0** (older 1.0.x–1.9.x versions are rejected). Kod checks the version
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
- The `.kodoci` OCI wrapper requires the external
    [ORAS CLI](https://oras.land/docs/installation) v1.5.0 or later on `PATH`; it is
    needed by default for `package` wrapper output but not for `.kodpkg`-only
    output (`--oci=false`) or `.kodapp` workflows (`--no-docker-fallback` refuses
    the legacy fallback when ORAS is unavailable).
- Deploying a `.kodpkg` or `.kodoci` requires a target container registry and a
    `skopeo login` to that registry. A populated `.kodapp` does not require registry
    write credentials or `skopeo`.

## What a Helmfile package contains

`kod package -c ./helmfile.yaml` accepts one local Helmfile (static YAML or
`.yaml.gotmpl`) with `repositories`, optional `bases`/`environments`/`templates`
and `releases`, or a local root Helmfile with `helmfiles:` entries:

- Chart references can use a repository name declared in the Helmfile
    `repositories` list, an `oci://` URL, or a local chart folder/archive path
    relative to the Helmfile.
- Release names must be unique; each release requires a chart. Release order,
    namespaces, `createNamespace`, inline values and local release values files are
    preserved. `needs` and release conditions remain authoritative in the preserved
    Helmfile.
- Helmfile 1.10 constructs supported in v0.6.0: local relative `bases` files, static
    or gotmpl `environments` (default `default`; select with `--environment NAME`
    on `package`), release `templates`/`inherit`/`defaultInherit` and conventional
    release-template local files, restricted `.yaml.gotmpl` state files, local
    relative sub-Helmfiles via `helmfiles:`, and repeatable `--selector` filtering
    on `package`. Advanced Helmfiles are resolved by the external Helmfile 1.10
    CLI; Kod stores a resolved offline state at `helmfile/resolved-helmfile.yaml`
    and preserves local source files under `helmfile/source/`.
- Top-level `hooks`, remote Helmfile/base/sub-Helmfile sources and unsafe
    template functions are rejected; see
    [Unsupported Helmfile features and template functions](#unsupported-helmfile-features-and-template-functions).
- Each unique chart is packaged once, with bundled dependency subcharts available
    to Helm and their container images packaged. Dependency subcharts are not added
    to `helmfile.charts`, `helmfile.releases` or `deploy.list` unless they are
    explicitly referenced as Helmfile releases.
- `kod-package.yaml` records `helmfile.charts`, `helmfile.releases` and a nested
    strict-ordered `deploy.list`. Each `deploy.list` entry contains `name`,
    `namespace`, `chart` (packaged chart key) and `version`; optional
    `helmfile.environment` and `helmfile.selectors` record the selected environment
    and selectors.
- `-r/--registry` and `--chart-version` are not used with a Helmfile input;
    repositories and chart versions belong in the Helmfile.
- `-f/--values` on `package` and `deploy` is a **Helmfile state-values override
    file**, not a per-chart Helm values file. See [Overrides](#overrides).

Packages may not contain an uber-package of multiple `.kodpkg` archives or remote
repository access at deploy time. Local sub-Helmfiles within the root Helmfile
directory are supported; independent Helmfiles outside that tree need one
package per Helmfile. To
package several independent Helmfiles, create one package per Helmfile. Chart
dependencies are not deployed as separate Helmfile releases.

## Packaging a Helmfile

Pass the local Helmfile path to `kod package -c`:

```sh
kod package -c ./helmfile.yaml
```

Optional packaging flags include `--namespaces FILE` to embed a validated
[`kod-namespaces.yaml`](reference/examples.md#namespace-configuration), `--oci=false`
to omit the default `.kodoci` wrapper, `-f state-values.yaml` for Helmfile state values,
`--os`/`--arch` for one target platform, and `--hide-registries` for registry
name hiding. Helmfile inputs also accept `--selector KEY=VALUE` (repeatable;
Helmfile selector syntax with comma AND and repeated OR; built-in `name`,
`namespace`, `chart` labels and release labels) and `--environment NAME`
(default `default`).

`--selector` restricts packaged releases/charts/images to the selected subset and
adds a deterministic `-sel-<8 hex>` suffix to package filenames so different
selections do not overwrite each other (for example
`kod-demo-1.0.0-sel-3a4e78df-linux-amd64.kodpkg`). The selected package deploys
only the selected releases; there is no deploy-time selector flag. `.kodapp`
default filenames inherit the same selector suffix.
Helmfile fixture and maintained-example trial results are recorded in the
[Helmfile examples table](reference/validated.md#helmfile-examples).

Multi-Helmfile example: [`examples/helmfile-multifile/`](https://github.com/bilberrysoftware/kod/blob/main/examples/helmfile-multifile/README.md)
shows a local root Helmfile with a local sub-Helmfile and chart; package it with
`kod package -c examples/helmfile-multifile/helmfile.yaml --oci=false`.

The package uses the existing `.kodpkg` archive with `format: kod-package`,
`formatVersion: "1"` and top-level `arch`. It contains the preserved original
Helmfile (or the resolved offline state for advanced Helmfile constructs) under
`helmfile/`, local source Helmfiles under `helmfile/source/` for advanced inputs,
materialised release values under
`helmfile/values/`, packaged charts and generated hints under `charts/`, and
container archives under `containers/`. If supplied, the original
`kod-namespaces.yaml` bytes are stored at the package root.

### Helmfile website Getting Started example

The minimal Helmfile from the
[Helmfile Getting Started](https://helmfile.readthedocs.io/en/latest/#getting-started)
example is:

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
`kod-app.yaml`. When the target registry supports OCI Helm chart artefacts,
populate also uploads each unique packaged chart to `kod/charts/<chart-name>:<chart-version>`
and records the optional `kod-oci-charts.yaml` in the `.kodapp`; bundled charts
remain in the `.kodapp` for compatibility and fallback. If OCI chart storage is
unavailable, populate warns and uses the bundled charts unless
`--no-docker-fallback` is set (which fails before copying images). See
[OCI artefact targets](reference/oci-artefacts.md).

Deploy the resulting `.kodapp` without `-r` or registry write access:

```sh
kod deploy -p ./my-helmfile-linux-amd64.kodapp -s kod-zot-pull --create-secret
```

If `kod-oci-charts.yaml` is present, deploy rewrites matching Helmfile release
charts to the stored `oci://` references and exact versions. The deploy host
then needs read access to the target registry and standard Helm registry
authentication (for example `helm registry login`) so Helmfile can pull the
charts; release order, namespaces, values precedence, `needs` and conditions are
unchanged. There is no source internet access requirement.

`.kodoci` wrappers created by default with `kod package` (or explicitly with
`kod package --oci`, `--oci=false` omits them) or `kod oci pack` contain the
exact inner `.kodpkg` including its namespace configuration and can be passed
directly to `kod deploy -p`.

Helmfile `--wait`: `kod deploy --wait` appends `--wait` to `helmfile sync` (Helmfile 1.10.0
validated) and prints a waiting progress message; without `--wait` the default sync behaviour is
unchanged. Helm authentication for Helmfile chart fetches uses the same preconfigured Helm
credentials; Kod never prompts for or records secrets.

## Unsupported Helmfile features and template functions

Kod rejects the following Helmfile constructs and template functions explicitly
(never silently accepting or executing them):

- **Top-level `hooks`** — Helmfile top-level hooks run host commands; rejected
    for offline/host-execution safety. Normal Helm chart hooks remain Helm chart
    behaviour.
- **Remote or non-local sources** — `bases`, `helmfiles` and release values/
    secrets references using `https://`, `http://`, `git::`, `s3::`, `gs::`,
    `azblob::`, `vals::`, absolute paths or paths escaping the Helmfile root are
    rejected. Only local relative files in the root Helmfile directory tree are
    bundled.
- **Remote secret providers and release `secrets`** — `sops`, `vals`, external
    secret backends and release `secrets` entries are not supported.
- **Globs and per-sub-Helmfile selectors** — glob patterns in `helmfiles:`/`bases`
    and per-sub-Helmfile selector blocks are not supported; selectors are applied
    on `package` with `--selector`.
- **`--args`/arbitrary Helm argument passthrough** — removed by Helmfile v1 and
    not supported by Kod; Helmfile experimental features are not enabled.
- **Legacy `charts.yaml`, `helmfile charts` and `helmfile delete`** — not used;
    Kod requires a local Helmfile path and uses `sync`/`destroy`.
- **Templated files without `.yaml.gotmpl`** — Helmfile 1.10 forbids implicit
    template rendering of `.yaml`; use the `.gotmpl` extension (and `---` document
    separation between `environments` and `releases` where Helmfile requires it).
- **Unsafe Go template functions** — `exec`, `env`, `expandenv`, `requiredEnv`, `readFile`,
    `isFile`, `readDir`, `httpGet`, `httpPost`, `fetchSecretValue`, `secret`-style,
    `sops`, `vals` and `git` function calls are rejected in Helmfile `.gotmpl`
    state/bases; Kod runs Helmfile with `HELMFILE_DISABLE_INSECURE_FEATURES=true`
    and allows only ordinary Helmfile state templating over bundled local inputs.
- **Multiple Helmfiles outside one root tree** and **remote chart repositories
    at deploy time** — package one root Helmfile per `.kodpkg`; all chart and image
    access is packaged and deploy remains offline.

Helm 4 mode remains opt-in with `--helm4` (Helm 3 is the default); Helmfile
`--helm4` passes `--helm-binary <helm4 path>` to `helmfile sync`/`destroy`.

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
    `--cleanup`, `--os`/`--arch`, `--allow-latest-tag` and `--resolve-latest-tag` keep their existing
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

Namespace generation, validation, optional `--namespaces` packaging, ownership
labels and `kod destroy` cleanup are covered generally in
[Namespace configuration](reference/examples.md#namespace-configuration) and
[kod destroy](reference/examples.md#kod-destroy).

Helmfile-specific note: namespaces created only by Helmfile's
`createNamespace: true` are not Kod-owned and remain after `kod destroy`; list
them in `kod-namespaces.yaml` if you want Kod to create, own and remove them.

## Limitations

- One local static Helmfile per package; multiple independent Helmfiles and
    uber-packages are not supported.
- Helmfile 1.10.0 or later must be installed on `PATH`; Kod never downloads
    Helmfile, Helm plugins or charts during deploy.
- Remote repository access is not used during deploy; chart references must be
    resolvable and packaged during `kod package`.
- Bundled chart dependencies are packaged for Helm but are not independent
    Helmfile releases.
- Chart image overrides are generated once per unique chart and apply to all
    releases of that chart; per-release configuration belongs in release values.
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

Namespace configuration is optional for this example; see
[Namespace configuration](reference/examples.md#namespace-configuration) for
`kod-namespaces.yaml` generation, the checked-in example and ownership rules.
Namespaces created only by the Helmfile `createNamespace: true` setting remain
after `kod destroy`.

To package and deploy the example:

```sh
helm repo add istio https://blob.istio.io/istio-release/charts
helm repo add kiali https://kiali.org/helm-charts
kod package -c examples/istio-kiali/helmfile.yaml
kod deploy -p /tmp/kod-istio-kiali-<version>-linux-amd64.kodpkg \
  -r https://registry.example.com:5000 -s kod-zot-pull --create-secret --cleanup
```

To include namespace configuration, pass `--namespaces kod-namespaces.yaml` when
packaging; see [Namespace configuration](reference/examples.md#namespace-configuration)
and [kod destroy](reference/examples.md#kod-destroy).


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
