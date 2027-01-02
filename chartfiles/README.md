# Chart values and hints files

This folder contains officially supported examples for Helm charts that need extra values to
deploy cleanly on secure or offline clusters, plus guidance on Kod hints files.

## Chart values files

Use a chart values file with `kod package -f`:

| Chart | Values file | Purpose |
|-------|-------------|---------|
| kube-prometheus-stack | `chartfiles/kube-prometheus-stack/values.yaml` | Disables the node-exporter host root filesystem mount on secure clusters and enables Grafana persistence |
| prometheus | `chartfiles/prometheus/values.yaml` | Disables the node-exporter host root filesystem mount on secure clusters |
| cert-manager | `chartfiles/cert-manager/values.yaml` | Enables CRD installation |
| loki | `chartfiles/loki/values.yaml` | Loki 22.8.3 from the grafana-community repository: Monolithic single-binary filesystem configuration, with test, canary, cache, gateway and rollout-operator components disabled and the chart-default test and kubectl image tags pinned |
| rabbitmq | `chartfiles/rabbitmq/values.yaml` | groundhog2k RabbitMQ 2.3.12: pins the RabbitMQ and busybox init image tags away from `stable`, sets `imagePullSecrets` and supplies the required Erlang cookie and credentials |
| gatekeeper | `chartfiles/gatekeeper/values.yaml` | Gatekeeper 3.24.0 Recipe A: pins `image.release`/`crdRepository` to v3.24.0, disables the post-install webhook probe and mirrors the namespace-labelling job image and pull secrets |
| kyverno | `chartfiles/kyverno/values.yaml` | Kyverno 3.10.0: sets `global.image.registry` to ghcr.io so all controller, hook and test images come from one registry, and adds `global.imagePullSecrets` |
| strimzi | `chartfiles/strimzi/values.yaml` | Strimzi Kafka operator 1.4.0: pins the operator and Kafka 4.4.0 operand image tags explicitly (the chart computes operand tags as `<tagPrefix>-kafka-<version>`) and adds `image.imagePullSecrets` |
| psmdb-operator | `chartfiles/psmdb-operator/values.yaml` | Percona Server for MongoDB operator 1.24.0: pins the operator image and adds `imagePullSecrets` |
| psmdb-db | `chartfiles/psmdb-db/values.yaml` | Percona Server for MongoDB 1.24.0 database: pins the server, operator init, backup agent and Fluent Bit log collector images, overrides `imagePullPolicy` to `IfNotPresent` and uses a single-member replica set |
| traefik | `chartfiles/traefik/values.yaml` | Pins the default Traefik image explicitly because Traefik 43.4.0 derives image defaults inside templates |
| eck-operator | `chartfiles/eck-operator/values.yaml` | Commented values file declaring the installed Elasticsearch image for offline packaging (ignored by Helm) |
| keycloakx | `chartfiles/keycloakx/values.yaml` | Minimal offline Keycloak start command and dev-file database configuration |
| istio | `chartfiles/istio/base-values.yaml`, `istiod-values.yaml`, `egress-gateway-values.yaml`, `admin-ingress-gateway-values.yaml`, `app-ingress-gateway-values.yaml` | CRD installation, pinned Istio 1.32.2 hub/tag/proxy image and distinct gateway selectors/service types for `examples/istio-kiali/helmfile.yaml` |
| kiali | `chartfiles/kiali/values.yaml` | Kiali 2.36.1 image pin and `deployment.image_pull_secrets` field for offline packaging in the Istio example |
| grafana | `chartfiles/grafana/values.yaml` | Grafana 15.9.0 (Grafana 13.4.1): pins the Grafana image to `13.4.1-distroless` and the disabled image-renderer image tag to `v5.12.15` so packaging needs no `latest` tag |
| metrics-server | `chartfiles/metrics-server/values.yaml` | metrics-server 3.14.0: enables `--kubelet-insecure-tls` so the collector can scrape self-signed MicroK8s kubelets |
| opentelemetry-collector | `chartfiles/opentelemetry-collector/values.yaml` | OpenTelemetry Collector 0.185.2: selects deployment mode and the `otel/opentelemetry-collector-contrib:0.167.0` image with `otelcol-contrib` command |

Example:

```sh
kod package -r oci://ghcr.io/prometheus-community/charts/prometheus -f chartfiles/prometheus/values.yaml
```

The `kyverno` folder also includes a `.kodinfo` example: `chartfiles/kyverno/kyverno.kodinfo`
references `values.yaml` and the chart-local `kod-hints.yaml` (ignoring images from disabled
subcharts) so the chart can be packaged with `kod package -c chartfiles/kyverno/kyverno.kodinfo`.

## Hints files

A hints file summarises the Helm values properties and how they relate to the container images
included in a chart. Normally `kod` discovers these automatically and writes
`CHARTNAME-CHARTVER-hints.yaml` into the package `charts/` folder. That generated file is used
by `kod deploy` to override the chart's image values with the local registry copies.

### Custom hints: `kod-hints.yaml`

To declare images that Kod cannot guess (or to link non-standard configuration elements), add a
`kod-hints.yaml` file next to the chart's `values.yaml`. The `images` entries use the existing
`ContainerImageHint` structure: `parentPath`, `registryPath`, `repositoryPath`, optional `tagPath`
and `digestPath`, plus the `packagedImage` values. `registryPath` and `repositoryPath` are
required; if `packagedImage.registry` is omitted it defaults to `docker.io`, and if
`packagedImage.tag` is omitted it defaults to the chart `appVersion`.

Explicit image ignores use `ignoreImages`. An empty field acts as a wildcard, but each entry
must specify a registry and/or repository:

```yaml
images:
  - parentPath: app.containerRef
    registryPath: registryBase
    repositoryPath: repoName
    tagPath: version
    packagedImage:
      registry: quay.io
      repository: example/special-app
      tag: "1.2.3"
      digest: ""
ignoreImages:
  - registry: docker.io
    repository: example/ignored-app
```

Custom hints are merged into the generated root hints file without replacing automatic
detection, and ignored images are removed from the packaged container list and hints. The source
custom hints file is also copied into the package as
`charts/CHARTNAME-CHARTVER-hints-00N.yaml` for provenance and archive inspection. Numbered
`kod-hints-*.yaml` files beside the chart are also supported.

### Commented values files

A values file supplied with `kod package -f` can contain commented-out YAML image declarations
when image information cannot be guessed normally. Kod scans the commented YAML blocks, reuses
the normal detection rules and stores the resulting overrides as hints, so no separate
`kod-hints.yaml` is needed. The values file itself is still copied into the package for Helm.

Example commented values file:

```yaml
# app:
#   commentedImage:
#     registry: ghcr.io
#     repository: example/from-comments
#     tag: "4.5.6"
```

Pass it with `kod package -f my-commented-values.yaml`.
