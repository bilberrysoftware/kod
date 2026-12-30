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
| loki | `chartfiles/loki/values.yaml` | Minimal single-binary filesystem/test-schema configuration because the chart's default SimpleScalable mode expects object storage |
| traefik | `chartfiles/traefik/values.yaml` | Pins the default Traefik image explicitly because Traefik 43.4.0 derives image defaults inside templates |
| eck-operator | `chartfiles/eck-operator/values.yaml` | Commented values file declaring the installed Elasticsearch image for offline packaging (ignored by Helm) |
| keycloakx | `chartfiles/keycloakx/values.yaml` | Minimal offline Keycloak start command and dev-file database configuration |
| istio | `chartfiles/istio/base-values.yaml`, `istiod-values.yaml`, `egress-gateway-values.yaml`, `admin-ingress-gateway-values.yaml`, `app-ingress-gateway-values.yaml` | CRD installation, pinned Istio 1.32.2 hub/tag/proxy image and distinct gateway selectors/service types for `examples/istio-kiali/helmfile.yaml` |
| kiali | `chartfiles/kiali/values.yaml` | Kiali 2.36.1 image pin and `deployment.image_pull_secrets` field for offline packaging in the Istio example |

Example:

```sh
kod package -r oci://ghcr.io/prometheus-community/charts/prometheus -f chartfiles/prometheus/values.yaml
```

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
