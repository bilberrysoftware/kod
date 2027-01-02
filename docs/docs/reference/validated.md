# Validated Charts

Below is the validation progress and the tested working versions of kod that support them.

As of kod v0.6.0, validation ran on a **three-node** MicroK8s v1.35.6 cluster with Zot 2.1.24 as
the target OCI registry, Helm v3.22.2 and Helmfile 1.10.0:

- **23 of 23 chart cases tested in v0.6.0 passed** package, populate, deploy and verification.
- **5 of 5 Helmfile cases tested in v0.6.0 passed** package and deploy.
- The executed v0.6.0 sequence was 28 cases (23 chart cases and 5 Helmfile cases); **all 28 passed**.

Rows in the tables below with `?` in the version columns were not tested in this release. In the chart table, the MongoDB Operator row covers two chart cases (`psmdb-operator` and `psmdb-db`), while the Istio and Kiali rows are the releases of the single `istio-kiali` Helmfile case.

Packaging verification means `kod package` produced a package and container discovery/archives were checked.
Deployment verification means the deployed chart was tested with kod's generated values and containers.
Every passing chart case was deployed to the three-node cluster and verified with all pods ready and images
pulled from the target Zot registry. `Package from` and `Deployed from` are the first kod versions that
passed that stage; a later release that retests a chart does not change them.

Downloaded-folder sizes below are measured from the combined unpacked `charts/` and `containers/`
directories and the final `.kodpkg` file, in MiB/GiB.

| Source              | Chart                 | Package from | Deployed from | v0.6.0 result | Notes | Links |
|---------------------|-----------------------|---------|--------|--------|-------|-------|
| Artifact.io top ten | kube-prometheus-stack | 0.2.0 | 0.2.0 | Passed | 3.7GiB download, 1GiB kodpkg. Requires `package -f chartfiles/kube-prometheus-stack/values.yaml` (see [examples](examples.md)) for node-exporter to work. Deploy-verified (6 pods ready). | [OCI](oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack) - [GitHub] |
| Artifact.io top ten | argo-cd               | 0.2.0 | 0.2.0 | Passed | 1GiB download, 262MiB kodpkg. Deploy-verified (7 pods ready); registry plus namespace image values are accepted. | [OCI](oci://ghcr.io/argoproj/argo-helm/argo-cd) - [Helmfile info](https://github.com/argoproj/argo-helm/blob/main/README.md) - [GitHub](https://github.com/argoproj/argo-helm/tree/main/charts/argo-cd) |
| Artifact.io top ten | cert-manager          | 0.2.0 | 0.2.0 | Passed | 271MiB download, 54MiB kodpkg. Requires `package -f chartfiles/cert-manager/values.yaml`. Deploy-verified (3 pods ready). | [Helm](https://charts.jetstack.io/cert-manager) - [GitHub] |
| Artifact.io top ten | postgresql            | 0.2.0 | 0.2.0 | Passed | 403MiB download, 92MiB kodpkg. Standalone postgres chart. Deploy-verified (1 pod ready). | [Helm](https://raw.githubusercontent.com/hansehe/postgres-helm/master/helm/charts/postgres/postgres) - [GitHub](https://github.com/hansehe/postgres-helm/tree/master/helm/postgres) |
| Artifact.io top ten | traefik               | 0.3.0 | 0.3.0 | Passed | 219.0 MiB download, 41.4 MiB kodpkg. Chart 43.4.0 with `chartfiles/traefik/values.yaml` (explicit image pin); `deployment.imagePullSecrets` support. Deploy-verified (1 pod ready); LoadBalancer external IP remains pending on MicroK8s without MetalLB. | [Helm](https://traefik.github.io/charts) - [GitHub](https://github.com/traefik/traefik-helm-chart) |
| Artifact.io top ten | redis                 | 0.3.0 | 0.3.0 | Passed | 59.7 MiB download, 12.1 MiB kodpkg. OT Redis Operator chart `redis-operator` 0.28.1; `imageName`/`imageTag`/`initContainerImageTag` and `redisOperator.imagePullSecrets` supported. Deploy-verified (1 pod ready). | [Helm](https://ot-container-kit.github.io/helm-charts/redis-operator) - [GitHub](https://github.com/OT-CONTAINER-KIT/redis-operator) |
| Artifact.io top ten | ingress-nginx         | N/A | N/A | N/A — retired | Retired by owner. | [Retired 24 Mar 2026](https://kubernetes.io/blog/2025/11/11/ingress-nginx-retirement/) |
| Artifact.io top ten | loki                  | 0.3.0 | 0.5.0 | Passed | Chart 22.8.3 from the grafana-community repository. Recipe `chartfiles/loki/values.yaml` uses Monolithic mode with local filesystem storage, disables test, canary, cache, gateway and rollout-operator components, and pins the chart-default test image (3.7.11) and empty kubectl hook tag (v1.35.6) because Kod scans chart defaults. 11 images packaged. 168.1 MiB kodpkg (unpacked download size not recorded). Deploy-verified (1 pod ready). | [Helm](https://grafana-community.github.io/helm-charts) - [GitHub](https://github.com/grafana-community/helm-charts/tree/main/charts/loki) |
| Artifact.io top ten | keycloak              | 0.3.0 | 0.3.0 | Passed | 2.48 GiB download, 893.5 MiB kodpkg. `codecentric/keycloakx` 7.4.1 with `chartfiles/keycloakx/values.yaml` for the required start command and dev-file database; numeric `dbchecker.image.tag` handled safely. Deploy-verified (1 pod ready). | [Helm](https://codecentric.github.io/helm-charts) - [GitHub](https://github.com/codecentric/helm-charts) |
| Artifact.io top ten | prometheus            | 0.2.0 | 0.2.0 | Passed | 719MiB download, 224MiB kodpkg. Requires `package -f chartfiles/prometheus/values.yaml`. Deploy-verified (5 pods ready). | [OCI](oci://ghcr.io/prometheus-community/charts/prometheus) - [Helm](https://prometheus-community.github.io/helm-charts/prometheus) - [GitHub] |
| Personal Needs      | istio                 | 0.4.0 | 0.4.0 | Passed (Helmfile case) | Helmfile example with Istio 1.32.2 `base`, `istiod` and three `gateway` releases (egress ClusterIP; admin and app ingress LoadBalancer, external IPs pending). Uses `examples/istio-kiali/helmfile.yaml` and `chartfiles/istio/`; proxyv2 injection and pull-secret format detection covered. Same Helmfile package as Kiali: 166.2 MiB kodpkg (unpacked download size not recorded). Deploy-verified (all releases; pods ready). | [Helm-base](https://blob.istio.io/istio-release/charts) - [GitHub](https://github.com/istio/istio) |
| Personal Needs      | kiali                 | 0.4.0 | 0.4.0 | Passed (Helmfile case) | Kiali 2.36.1 deployed in `istio-system` with the Istio Helmfile example and verified readiness-only (`deployment.image_pull_secrets` string-list detection). Ingress exposure via Istio Gateway/VirtualService is out of scope. Same Helmfile package as Istio: 166.2 MiB kodpkg (unpacked download size not recorded). | [Helm](https://kiali.org/helm-charts/kiali-server) - [GitHub](https://github.com/kiali/kiali) |
| Personal Needs      | kafka operator        | 0.5.0 | 0.5.0 | Passed | Strimzi `strimzi-kafka-operator` 1.4.0. Recipe `chartfiles/strimzi/values.yaml` pins the operator image and the Kafka 4.4.0 operand image tags (`1.4.0-kafka-4.4.0`); operand images (kafka, kafka-bridge 1.3.0, buildah and maven-builder 1.4.0) are packaged. Deploy-verified on the three-node cluster (operator pod ready, operator-only tier); a Kafka custom-resource deployment is not verified because the chart's rendered image-map env vars point at quay.io and are not rewritten by Kod's value hints. 948.9 MiB kodpkg (unpacked download size not recorded). | [OCI](oci://quay.io/strimzi-helm/strimzi-kafka-operator) - [Helm](https://strimzi.io/charts/) - [GitHub](https://github.com/strimzi/strimzi-kafka-operator) |
| Personal Needs      | NiFiKop operator      | 0.2.0 | 0.3.0 | Passed | 79.8 MiB download, 28.3 MiB kodpkg. Chart 1.18.0; requires cert-manager CRDs; nested `image.imagePullSecrets` hint. Deploy-verified (1 pod ready) with cert-manager installed as a retained prerequisite. | [OCI](oci://ghcr.io/konpyutaika/helm-charts/nifikop) - [GitHub](https://github.com/konpyutaika/nifikop) |
| Personal Needs      | elastic cloud Operator | 0.2.0 | 0.3.0 | Passed | 1.54 GiB download, 619.5 MiB kodpkg. ECK operator 3.6.0 with `chartfiles/eck-operator/values.yaml` (declares the installed Elasticsearch image for packaging). Deploy-verified (1 pod ready). | [Helm](https://helm.elastic.co/eck-operator) - [GitHub](https://github.com/elastic/cloud-on-k8s) |
| Personal Needs      | RabbitMQ              | 0.5.0 | 0.5.0 | Passed | groundhog2k/rabbitmq 2.3.12 (app 4.4.2). Recipe `chartfiles/rabbitmq/values.yaml` pins `image.tag` 4.4.2 and `initImage.tag` 1.37.0, adds `imagePullSecrets` and supplies the required Erlang cookie and credentials. Deploy-verified (1 pod ready). 96.2 MiB kodpkg (unpacked download size not recorded). | [Helm](https://groundhog2k.github.io/helm-charts) - [GitHub](https://github.com/groundhog2k/helm-charts) |
| Personal Needs      | OPA Gatekeeper        | 0.3.0 | 0.5.0 | Passed | Chart 3.24.0 with Recipe A `chartfiles/gatekeeper/values.yaml`: `image.release` v3.24.0, `image.crdRepository` hook image, `postInstall.probeWebhook.enabled: false`, and the `postInstall.labelNamespace` image and pull secrets mirrored. Deploy-verified (4 pods ready). 58.4 MiB kodpkg (unpacked download size not recorded). | [Helm](https://open-policy-agent.github.io/gatekeeper/charts) - [GitHub](https://github.com/open-policy-agent/gatekeeper) |
| Personal Needs      | kyverno               | 0.5.0 | 0.5.0 | Passed | Official `kyverno` chart 3.10.0 (app v1.20.0) from `oci://ghcr.io/kyverno/charts/kyverno`. Recipe `chartfiles/kyverno/values.yaml` sets `global.image.registry: ghcr.io`, `global.imagePullSecrets` and `imagePullSecrets: null`. Packaged from the `chartfiles/kyverno/kyverno.kodinfo` OCI chart recipe with chart-local `kod-hints.yaml` ignoring disabled-subchart images. Deploy-verified (4 pods ready). 126.8 MiB kodpkg (unpacked download size not recorded). | [OCI](oci://ghcr.io/kyverno/charts/kyverno) - [Helm](https://kyverno.github.io/kyverno/) - [GitHub](https://github.com/kyverno/kyverno) |
| Personal Needs      | Postgres Operator     | 0.1.0 | 0.1.0 | Passed | cloudnative-pg operator chart 0.28.0 packaged from its HTTPS chart archive URL. Deploy-verified (1 pod ready). 22.4 MiB kodpkg (unpacked download size not recorded). | [TGZ](https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz) - [GitHub](https://github.com/cloudnative-pg/charts) |
| Personal Needs      | MongoDB Operator      | 0.5.0 | 0.5.0 (partial) | Passed (both charts) | Percona `psmdb-operator` 1.24.0 and `psmdb-db` 1.24.0. Recipes `chartfiles/psmdb-operator/values.yaml` and `chartfiles/psmdb-db/values.yaml` pin the server (8.3.17-5), operator init (1.24.0), backup agent (2.17.1) and Fluent Bit log collector (5.2.1-1) images, override `imagePullPolicy` to `IfNotPresent`, use a single-member replica set and set `unsafeFlags.replsetSize: true`. Both packages verified and deployed on the three-node cluster in v0.6.0; the v0.5.0 result was partial. `psmdb-operator` is used as a retained prerequisite for `psmdb-db`, whose operator and database pods were verified ready. Operator: 250 MiB download, 55.2 MiB kodpkg. Database: 2.93 GiB download, 730 MiB kodpkg. See the SSPL footnote below. | [Helm](https://percona.github.io/percona-helm-charts/) - [GitHub](https://github.com/percona/percona-helm-charts) |
| Popular on Artifact Hub | grafana | 0.6.0 | 0.6.0 | Passed | Grafana-community chart 15.9.0 (Grafana 13.4.1) with `chartfiles/grafana/values.yaml` pinning `image.tag` to `13.4.1-distroless` and the disabled `imageRenderer` image tag to `v5.12.15`. Deploy-verified (1 pod ready). | [Helm](https://grafana-community.github.io/helm-charts) - [OCI](oci://ghcr.io/grafana-community/helm-charts/grafana) - [GitHub](https://github.com/grafana-community/helm-charts) |
| Popular on Artifact Hub | external-secrets | 0.6.0 | 0.6.0 | Passed | Official chart 3.0.0 (v3.0.0) from `oci://ghcr.io/external-secrets/charts/external-secrets`. Packaged and deploy-verified on the three-node MicroK8s/Zot cluster with `--wait`; Helm status deployed, 3 pods ready (operator, cert-controller, webhook). Templated CRDs (`installCRDs` default true) and the optional vendored Bitwarden subchart (off by default) were handled. | [Helm](https://charts.external-secrets.io) - [OCI](oci://ghcr.io/external-secrets/charts/external-secrets) - [GitHub](https://github.com/external-secrets/external-secrets) |
| Popular on Artifact Hub | metrics-server | 0.6.0 | 0.6.0 | Passed | kubernetes-sigs chart 3.14.0 (metrics-server 0.9.0) with `chartfiles/metrics-server/values.yaml` adding `--kubelet-insecure-tls` for MicroK8s kubelet scraping. Deploy-verified (1 pod ready). | [Helm](https://kubernetes-sigs.github.io/metrics-server) - [GitHub](https://github.com/kubernetes-sigs/metrics-server) |
| Popular on Artifact Hub | cilium | ? | ? | Not tested | Not tested in v0.6.0: chart 1.20.6 is OCI-only with many init containers and about 10 quay.io/cilium images; replacing cluster networking is cluster-disruptive. | [Helm](https://helm.cilium.io) - [OCI](oci://quay.io/cilium/charts/cilium) - [GitHub](https://github.com/cilium/cilium) |
| Popular on Artifact Hub | metallb | ? | ? | Not tested | Not tested in v0.6.0: no chartfile values recipe for disabling frr-k8s or configuring L2/L3, and no MetalLB L2/L3 lab setup. | [Helm](https://metallb.github.io/metallb) - [OCI](oci://quay.io/metallb/chart/metallb) - [GitHub](https://github.com/metallb/metallb) |
| Popular on Artifact Hub | karpenter | ? | ? | Not tested | Not tested in v0.6.0: chart 1.16.0 is AWS-provider specific with `crds/`; no AWS cluster is available for a meaningful deploy trial. | [OCI](oci://public.ecr.aws/karpenter/karpenter) - [GitHub](https://github.com/aws/karpenter-provider-aws) |
| Popular on Artifact Hub | opentelemetry-collector | 0.6.0 | 0.6.0 | Passed | OpenTelemetry Collector chart 0.185.2 (appVersion 0.167.0) with `chartfiles/opentelemetry-collector/values.yaml` selecting `mode: deployment` and `otel/opentelemetry-collector-contrib:0.167.0` with `command.name: otelcol-contrib`. Deploy-verified (1 pod ready). | [Helm](https://open-telemetry.github.io/opentelemetry-helm-charts) - [OCI](oci://ghcr.io/open-telemetry/opentelemetry-helm-charts/opentelemetry-collector) - [GitHub](https://github.com/open-telemetry/opentelemetry-helm-charts) |
| Popular on Artifact Hub | tigera-operator | ? | ? | Not tested | Not tested in v0.6.0: Calico OSS operator v3.33.1 requires pre-applying separate CRD-only charts and a pre-delete hook. | [Helm](https://docs.tigera.io/calico/charts) - [OCI](oci://quay.io/calico/charts/tigera-operator) - [GitHub](https://github.com/projectcalico/calico) |
| Popular on Artifact Hub | vault | ? | ? | Not tested | Not tested in v0.6.0: chart 0.35.0/Vault 2.2.2 requires redistribution review (chart MPL-2.0, Vault BUSL-1.1) and injector setup. | [Helm](https://helm.releases.hashicorp.com) - [GitHub](https://github.com/hashicorp/vault-helm) |
| Popular on Artifact Hub | longhorn | ? | ? | Not tested | Not tested in v0.6.0: chart 1.13.1 has templated CRDs/upgrade hooks and about 10 longhornio images; requires storage-cluster setup. | [Helm](https://charts.longhorn.io) - [GitHub](https://github.com/longhorn/charts) |
| Popular on Artifact Hub | rook-ceph | ? | ? | Not tested | Not tested in v0.6.0: chart 1.21.5/vendored Ceph CSI operator and CRDs need a multi-node Ceph storage trial. | [Helm](https://charts.rook.io/release) - [GitHub](https://github.com/rook/rook) |
| Popular on Artifact Hub | velero | ? | ? | Not tested | Not tested in v0.6.0: chart 12.2.6/v1.18.2 has 13 CRDs, upgrade-crds/cleanup hooks and needs a backup target. | [Helm](https://velero-io.github.io/helm-chart) - [GitHub](https://github.com/velero-io/helm-chart) |
| Popular on Artifact Hub | keda | 0.6.0 | 0.6.0 | Passed | Chart 2.21.2 from the HTTPS kedacore repository. Packaged and deploy-verified on the three-node MicroK8s/Zot cluster with `--wait`; Helm status deployed, 3 pods ready (operator, metrics-apiserver, admission-webhooks), including self-generated webhook certificates and six templated CRDs. | [Helm](https://kedacore.github.io/charts) - [GitHub](https://github.com/kedacore/charts) |
| Popular on Artifact Hub | gitlab | ? | ? | Not tested | Not tested in v0.6.0: chart 10.7.0/v19.7.0 is very heavy (13 vendored subcharts, multiple hook Jobs, proprietary `ee/` components) and requires licence/redistribution review. | [Helm](https://charts.gitlab.io) - [OCI](oci://registry.gitlab.com/charts/charts.gitlab.io/release/gitlab) - [GitHub](https://github.com/gitlab-org/charts/gitlab) |

**SSPL footnote (MongoDB):** the Percona charts are Apache-2.0, but the MongoDB server and Percona Server for MongoDB images are SSPL v1; mirroring them into `.kodpkg` archives or a customer registry may carry SSPL redistribution obligations — review before redistribution.

## Future validated charts planned

## Helmfile examples

v0.6.0 supports Helmfile 1.10 local bases/environments/release templates, restricted `.gotmpl`,
local sub-Helmfiles and `--selector`. The five Helmfile examples in the v0.6.0 validation sequence
all passed package and deploy on the three-node MicroK8s/Zot cluster; the Helmfile official
repository examples are pinned at maintained commit
`1d6ac9c481f457d89ee73e4bff94b8343dad1978` (2027-01-01, MIT).

| Example / source | Features | v0.6.0 result | Notes |
|------------------|----------|---------------|-------|
| Repository getting-started fixture (`integration-tests/e2e/helmfiles/getting-started/helmfile.yaml`) | Helmfile with remote Prometheus chart repository | **Pass** (package and deploy) | Packaged with the Prometheus chart and verified on the three-node cluster. |
| Repository `examples/helmfile-multifile/` | local sub-Helmfile, multifile state values | **Pass** (package and deploy) | Repository example; no pods expected; verified via Helmfile sync. |
| [examples/istio-kiali](https://github.com/bilberrysoftware/kod) | Istio base/istiod/gateway releases plus Kiali | **Pass** (package and deploy) | See the Istio and Kiali rows in the main table; LoadBalancer external IPs remain pending without MetalLB. |
| [helmfile/helmfile `issue-2599-default-inherit`](https://github.com/helmfile/helmfile/tree/main/test/integration/test-cases/issue-2599-default-inherit) | `templates`, `defaultInherit`, `inherit`/`except`, local `raw` chart | **Pass** (package and deploy) | Official maintained integration fixture; template inheritance resolved via Helmfile 1.10. |
| [helmfile/helmfile `inherits-subhelmfile` `helmfile-env.yaml`](https://github.com/helmfile/helmfile/tree/main/test/integration/test-cases/inherits-subhelmfile) | `environments` + local gotmpl sub-Helmfile child, env inheritance, local `raw` chart | **Pass** (package and deploy) | Official maintained fixture; local sub-Helmfile gotmpl and environment values resolved offline. |

Next validation steps:

- packaging and deployment trials for the remaining untested popular Artifact Hub rows listed in the main table
- Strimzi Kafka custom-resource deployment beyond the operator-only tier
- baseline fixtures for the remaining validated charts (RabbitMQ, Loki 22.8.3, Gatekeeper 3.24.0, Kyverno, Strimzi, Percona)

See [the Examples page](examples.md) for tested commands and [Features planning](../devguide/planning.md)
for release scheduling. Chart-specific custom hints and commented values examples are available under
`chartfiles/`; built-in per-chart hint libraries are not shipped inside the binary yet.

## A note on Bitnami Charts

Broadcom / VMware / Bitnami's chart and container publishing change left the public Bitnami charts pointing at
incorrect image references (for example `docker.io/bitnamilegacy/*` with stale or missing tags). Kod does not
support or validate Bitnami charts; use an equivalent open-source chart and image source instead. Issues raised
asking Kod to fix Bitnami charts are closed.

## Using specific container versions

The package command supports the `-f my/custom/values.yaml` option. This means you can manually replace
the values that specify the container registry, repository (name), and version (tag) references yourself
by adding them to a custom values file and passing this to the package command. Package-time `-f` values are
included in the package and applied before generated image overrides. Deployment-time `kod deploy -f` values
are also supported for runtime overrides.

If you don't know the location of the container references, run `kod package` against the chart once, and all
of the relevant references will be listed in the `/tmp/kod-package-MYCHART-CHARTVERSION/charts/MYCHART-CHARTVERSION-hints.yaml` file. You can then create the values file and run package again with the `-f` option pointing to your new values file.
Custom hints can also be supplied with a chart-local `kod-hints.yaml` (see [methods](../devguide/methods.md)).

## Using specific chart versions

Use the `--chart-version` (`-v`) option on `kod package` to pin a chart version
from an HTTPS or OCI repository, or to validate that a local chart folder or
`.tgz` archive matches a required version:

```sh
kod package -r oci://ghcr.io/prometheus-community/charts/prometheus --chart-version 29.4.0
kod package -r https://charts.jetstack.io -c cert-manager --chart-version v1.22.0
kod package -c ./charts/cert-manager --chart-version v1.22.0
```

For remote repositories the version is passed to `helm pull --version`; for
local charts the `Chart.yaml` version is checked and a mismatch fails packaging.

## Hints files and custom hints

A hints file is normally generated by `kod package` after discovery of container-image-related values in a
Helm chart's `values.yaml`. It is embedded in every package as
`charts/CHARTNAME-CHARTVER-hints.yaml` so `kod deploy` does not need a separate hints file.

For charts that Kod cannot detect automatically, add a chart-local `kod-hints.yaml` next to the chart's
`values.yaml` (see [methods](../devguide/methods.md) and `chartfiles/README.md`). Custom hints can declare
`images`, `imagePullSecrets` and `ignoreImages`, are merged with automatic discovery without replacing it,
and are copied into the package as `charts/CHARTNAME-CHARTVER-hints-00x.yaml`. Numbered `kod-hints-*.yaml`
files beside the chart are also supported. Commented-out YAML image declarations in a `kod package -f`
values file are scanned using the same detection rules, so a separate hints file is not always required.

The project maintains chart-specific examples in `chartfiles/`; built-in per-chart hint libraries are not
shipped inside the `kod` binary yet.

## Known to not work

The below are known to be fundamentally incompatible with kod:-

- None known yet

If the chart is not yet tested as working it's because we've identified, for example, a container reference
mechanism in a chart that we haven't added support for yet. This effectively means we plan on supporting those
chart in a future version of kod.

## Helm features

Kod uses Helm for chart retrieval during `kod package` (`helm repo add`, `helm repo update`, and `helm pull`
for HTTPS and OCI chart repositories, including `--chart-version`/`-v`), and for installation during
`kod deploy` (`helm upgrade --install` with generated `-f` values files, `--create-namespace`, optional
`--wait`, and deploy-time `-f` overrides). Other Helm options can be used by unpacking the package or via
`kod deploy -f` values overrides.

## Helmfile features

Kod supports packaging and offline deployment of **one Helmfile per package**
(see [Helmfile support](../helmfile.md)). The external Helmfile CLI is required on
`PATH`; the tested minimum is 1.10.0 (older 1.0.x–1.9.x rejected; validated with 1.10.0). Deploy uses
`helmfile sync` against package-local chart paths/values with no remote repository
access. Release names/namespaces come from the Helmfile, so explicit `-d` and `-n`
are rejected for Helmfile packages; `-f` is the Helmfile state-values override file.
Helmfile packages carry an explicit `deploy.list` of installable releases;
bundled chart dependencies remain available to Helm and their images are packaged
but are not deployed as independent releases. Optional `kod-namespaces.yaml`
configuration creates and labels namespaces before Helmfile runs, and `kod destroy`
removes releases and Kod-owned namespaces. Multiple independent Helmfiles are not
supported.
