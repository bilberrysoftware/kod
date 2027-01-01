# Validated Charts

Below is the validation progress and the tested working versions of kod that support them.

As of kod v0.5.0:

- 9 of the top 10 charts package successfully on 0.5.0 (ingress-nginx is retired by its owner; Loki now uses the grafana-community 22.8.3 chart)
- 9 of those are deploy-verified on 0.5.0
- 10 additional `personal needs` charts package successfully; 9 are deploy-verified on 0.5.0 and the Percona MongoDB database is partially verified (operator and database pods started; the CR did not reach full readiness on the single-node VM)

Packaging verification means `kod package` produced a package and container discovery/archives were checked.
Deployment verification means the deployed chart was tested with kod's generated values and containers.
The 0.3.0 chart work (Traefik, OT Redis Operator, Loki, keycloakx, OPA Gatekeeper, plus ECK and
NiFiKop package re-verification) covers the package work below. Traefik, OT Redis Operator, keycloakx,
ECK Operator and NiFiKop were deploy-verified in 0.3.0 on a MicroK8s cluster with a local Zot registry.
Loki and OPA Gatekeeper deployment checks did not complete in 0.3.0; OPA Gatekeeper was later deploy-verified on 0.5.0.
The 0.4.0 Helmfile example was deploy-verified on MicroK8s/Zot with Istio 1.32.2 (base, istiod and
three gateway releases) and Kiali 2.36.1, including namespace configuration and teardown paths.
The final 0.5.0 validation run used the MicroK8s/Zot test VM with signed, fail-closed packages.
Every successful package passed `kod verify` (default `p521+ml-dsa87`; outer `.sha256`, sumfile,
archive signature, SBOM signature and SBOM validation) and `sha256sum -c`. No chart used
`--no-digests` or `--allow-latest-tag`; latest-tag failures were retried first with
`--resolve-latest-tag` as recorded below. Charts were validated across the final fix commits as
fixes were found; the binary hash used for each chart is recorded in the run table. S01 VM
digest-integrity rechecks for NiFiKop, cert-manager, standalone PostgreSQL, Prometheus and
kube-prometheus-stack were also recorded before the S07 fail-closed format. Kod 0.5.0 fails closed
on packages without the new integrity metadata; v0.3.0/v0.4.0 archives must be re-packaged. S07
supply-chain integrity, S10 tools/Zot verification, S11 `--resolve-latest-tag` and S12 external
tar handling are covered by the hermetic test suite. Real-download tools/Zot integration and
real-registry `--resolve-latest-tag` integration were not run in this environment;
`--resolve-latest-tag` has fake-skopeo test coverage only. Local archive verification used GNU tar
1.35; macOS bsdtar was verified by Graham.

## Kod 0.5.0 validation run

| Chart | Package | Deploy | Flags and notes |
|-------|---------|--------|-----------------|
| kube-prometheus-stack 84.4.0 | PASS | PASS (6 pods ready) | Default failed on `busybox:latest`; `--resolve-latest-tag` resolved `grafana-image-renderer:latest` to `v5.12.15-amd64` and busybox to its verified alias. No `--no-digests`/`--allow-latest-tag`. Binary `443e509`. |
| argo-cd 9.5.2 | PASS | PASS (7 pods ready) | No flags. Binary `91e3c4f`. |
| cert-manager v1.22.0 | PASS | PASS (3 pods ready) | No flags. Binary `f2ff796`. |
| postgresql 0.1.1 | PASS | PASS (1 pod ready) | Pinned chart archive packaged locally after the documented remote `.tgz` example was rejected by validation. No flags. Binary `5b1efdf`. |
| traefik 43.4.0 | PASS | PASS (1 pod ready) | No flags. Binary `e3d6930`. |
| redis-operator 0.28.1 | PASS | PASS (1 pod ready) | No flags. Binary `e3d6930`. |
| loki 7.8.0 | FAIL | not run | Default failed on latest tags; `--resolve-latest-tag` resolved `enterprise-provisioner` and `loki-helm-test`, then packaging failed on `quay.io/minio/minio:RELEASE.2024-12-18T13-15-44Z` (upstream unauthorized). Row pending replacement with Loki 22.8.3. Binary `e3d6930`. |
| keycloakx 7.4.1 | PASS | PASS (1 pod ready) | No flags. Binary `e3d6930`. |
| prometheus 29.4.0 | PASS | PASS (5 pods ready) | Default failed on `busybox:latest`; `--resolve-latest-tag` resolved it to `uclibc`. No `--no-digests`/`--allow-latest-tag`. Binary `443e509`. |
| istio 1.32.2 (Helmfile) | PASS | PASS (all releases; pods ready) | No flags; Helmfile created namespaces before secrets after fix. Binary `47ee882`. |
| kiali 2.36.1 (Helmfile) | PASS | PASS (pods ready) | Same Istio/Kiali Helmfile package. Binary `47ee882`. |
| NiFiKop 1.18.0 | PASS | PASS (1 pod ready) | Requires cert-manager CRDs; deployed after cert-manager. No flags. Binary `f2ff796`. |
| ECK Operator 3.6.0 | PASS | PASS (1 pod ready) | No flags; ECK CRDs recreated on a healthy API server after a MicroK8s restart. Binary `e3d6930`. |
| OPA Gatekeeper 3.22.2 | PASS | PASS (4 pods ready) | No flags. Binary `e3d6930`. |
| OPA Gatekeeper 3.24.0 (replacement) | PASS | PASS (4 pods ready) | No flags. Recipe A `chartfiles/gatekeeper/values.yaml` (image.release v3.24.0, crdRepository hook, probeWebhook disabled, labelNamespace image and pull secrets mirrored). The pre-install CRD hook image is now rewritten to the local registry after the `crdRepository` detection fix. Binary `675cd15`. |
| RabbitMQ 2.3.12 (replacement) | PASS | PASS (1 pod ready) | groundhog2k/rabbitmq from `https://groundhog2k.github.io/helm-charts`. No flags. Recipe pins `image.tag` 4.4.2 and `initImage.tag` 1.37.0 (away from `stable`) and adds `imagePullSecrets`. Binary `4047c35`. |
| loki 22.8.3 (replacement) | PASS | PASS (1 pod ready) | grafana-community chart; Monolithic/filesystem recipe `chartfiles/loki/values.yaml`. No flags: the recipe pins the chart-default `test.image.tag` 3.7.11 and the empty-tag `defaults.statefulSetRecreateJob.image.tag` to v1.35.6, because Kod scans chart defaults even for disabled components. The package carries 11 images discovered from chart defaults (test, canary, cache, gateway and rollout-operator components are disabled in the render). Binary `04107c5`. |
| kyverno 3.10.0 (replacement) | PASS | PASS (4 pods ready) | Official `kyverno` chart from `oci://ghcr.io/kyverno/charts/kyverno`; row renamed from Kyverno Operator. No flags. Packaged from a local extracted chart copy with a chart-local `kod-hints.yaml` ignoring disabled-subchart images (reports-server/postgresql Bitnami images return 403 at ghcr.io; the OCI remote package fails on them). Recipe `chartfiles/kyverno/values.yaml` sets `global.image.registry: ghcr.io`, `global.imagePullSecrets` and `imagePullSecrets: null`. Binary `675cd15`. |
| Strimzi Kafka operator 1.4.0 (replacement) | PASS | PASS (operator pod ready; operator-only tier) | No flags. Recipe `chartfiles/strimzi/values.yaml` pins the operator image and the Kafka 4.4.0 operand image tags (`1.4.0-kafka-4.4.0`) and adds `image.imagePullSecrets`. The package was built before the recipe dropped `image.registry: quay.io`; deploy succeeded with a deploy-time `-f` override setting `image.registry: ""` so Kod's generated `defaultImageRegistry` (local registry) applies. Operand images (kafka 1.4.0-kafka-4.4.0, kafka-bridge 1.3.0, buildah and maven-builder 1.4.0) are packaged. A Kafka custom-resource deployment was not run: the chart renders operand image maps into env vars that Kod's value hints do not rewrite. Binary `675cd15`. |
| Percona psmdb-operator 1.24.0 + psmdb-db 1.24.0 (replacement) | PASS | PARTIAL | No flags. `chartfiles/psmdb-operator/values.yaml` pins the operator image; `chartfiles/psmdb-db/values.yaml` pins the server 8.3.17-5, operator init 1.24.0, backup agent 2.17.1 and Fluent Bit log collector 5.2.1-1 images, overrides `imagePullPolicy` to `IfNotPresent`, sets a single-member replica set and `unsafeFlags.replsetSize: true`. Both packages passed `kod verify` and deployed. Operator pod ready; `psmdb-db-rs0-0` and `psmdb-db-cfg-0` reached 4/4 Running, but the chart's default config-server replica set size (3) left `psmdb-db-cfg-1` Pending on the single-node VM and the PerconaServerMongoDB CR status stayed `error` (the deploy-time override set `unsafeFlags.replsetSize: true` on the already-built package). The chart's disabled pmm client image is also detected and packaged (5 images). Binary `675cd15`. |
| Postgres Operator 0.28.0 | PASS | PASS (1 pod ready) | No flags. Binary `5b1efdf`. |
| Helmfile website example (Prometheus 29.4.0) | PASS | PASS (5 pods ready) | Default failed on `busybox:latest`; `--resolve-latest-tag` used. Alertmanager PVC needed the hostpath helper image and became ready after the VM reboot. No `--no-digests`/`--allow-latest-tag`. Binary `47ee882`. |
Downloaded-folder sizes below are measured from the combined unpacked `charts/` and `containers/`
directories and the final `.kodpkg` file, in MiB/GiB.

| Source              | Chart                 | Package since | Deploy since | Notes                                                                                                                                                 | Links                                                                                                                                                                                                                             |
|---------------------|-----------------------|---------------|--------------|-------------------------------------------------------------------------------------------------------------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| Artifact.io top ten | kube-prometheus-stack | 0.2.0         | 0.2.0        | 3.7GiB download, 1GiB kodpkg. Requires custom values file (use `package -f chartfiles/kube-prometheus-stack/values.yaml` or see [examples](examples.md)) for node-exporter to work.                                                               | [OCI](oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack) - [GitHub]                                                                                                                                                    |
| Artifact.io top ten | argo-cd               | 0.2.0         | 0.2.0        | 1GiB download, 262MiB kodpkg.                                                                                                                         | [OCI](oci://ghcr.io/argoproj/argo-helm/argo-cd) - [Helmfile info](https://github.com/argoproj/argo-helm/blob/main/README.md) - [GitHub](https://github.com/argoproj/argo-helm/tree/main/charts/argo-cd)                                                                                          |
| Artifact.io top ten | cert-manager          | 0.2.0         | 0.2.0        | 271MiB download, 54MiB kodpkg. Requires `package -f chartfiles/cert-manager/values.yaml`                                                                    | [Helm](https://charts.jetstack.io/cert-manager) - [GitHub]                                                                                                                                                                           |
| Artifact.io top ten | postgresql            | 0.2.0         | 0.2.0        | 403MiB download, 92MiB kodpkg. Standalone postgres chart. Non-Bitnami alternative used.                                                                                 | [Helm](https://raw.githubusercontent.com/hansehe/postgres-helm/master/helm/charts/postgres/postgres) - [GitHub](https://github.com/hansehe/postgres-helm/tree/master/helm/postgres)                                                  |
| Artifact.io top ten | traefik               | 0.3.0         | 0.3.0        | 219.0 MiB download, 41.4 MiB kodpkg. Package verified with chart 43.4.0 plus `chartfiles/traefik/values.yaml` (explicit image pin); `deployment.imagePullSecrets` support added. Deploy-verified in 0.3.0 on MicroK8s/Zot (LoadBalancer external IP remains pending on MicroK8s without MetalLB). | [Helm](https://traefik.github.io/charts) - [GitHub](https://github.com/traefik/traefik-helm-chart) |
| Artifact.io top ten | redis                 | 0.3.0         | 0.3.0        | 59.7 MiB download, 12.1 MiB kodpkg. Non-Bitnami OT Redis Operator chart `redis-operator` 0.28.1 package verified; `imageName`/`imageTag`/`initContainerImageTag` and `redisOperator.imagePullSecrets` supported. Deploy-verified in 0.3.0 on MicroK8s/Zot. | [Helm](https://ot-container-kit.github.io/helm-charts/redis-operator) - [GitHub](https://github.com/OT-CONTAINER-KIT/redis-operator) |
| Artifact.io top ten | ingress-nginx         | N/A           | N/A          | Retired by owner.                                                                                                                                     | [Retired 24 Mar 2026](https://kubernetes.io/blog/2025/11/11/ingress-nginx-retirement/)                                                                                                                                            |
| Artifact.io top ten | loki                  | 0.5.0         | 0.5.0        | Chart 22.8.3 from the grafana-community repository (Grafana moved the OSS Loki chart there from `grafana/helm-charts`, whose 7.8.0 chart is now GEL-only; the old 7.8.0 row failed in 0.5.0 on unavailable upstream MinIO). Recipe `chartfiles/loki/values.yaml` uses Monolithic mode with local filesystem storage and disables test, canary, cache, gateway and rollout-operator components; the recipe also pins the chart-default test image (3.7.11) and empty kubectl hook tag (v1.35.6) because Kod scans chart defaults. Deploy-verified on 0.5.0 on MicroK8s/Zot (1 pod ready). | [Helm](https://grafana-community.github.io/helm-charts) - [GitHub](https://github.com/grafana-community/helm-charts/tree/main/charts/loki) |
| Artifact.io top ten | keycloak              | 0.3.0         | 0.3.0        | 2.48 GiB download, 893.5 MiB kodpkg. Non-Bitnami, non-OLM chart `codecentric/keycloakx` 7.4.1 package verified (numeric `dbchecker.image.tag` handled safely). Deploy-verified in 0.3.0 on MicroK8s/Zot with `chartfiles/keycloakx/values.yaml` for the required start command and dev-file database. | [Helm](https://codecentric.github.io/helm-charts) - [GitHub](https://github.com/codecentric/helm-charts) |
| Artifact.io top ten | prometheus            | 0.2.0         | 0.2.0        | 719MiB download, 224MiB kodpkg. Requires `package -f chartfiles/prometheus/values.yaml` | [OCI](oci://ghcr.io/prometheus-community/charts/prometheus) - [Helm](https://prometheus-community.github.io/helm-charts/prometheus) - [GitHub]                                                                                          |
| Personal Needs      | istio                 | 0.4.0         | 0.4.0        | Helmfile example verified on MicroK8s/Zot with 1.32.2 `base`, `istiod` and three `gateway` releases (egress ClusterIP; admin and app ingress LoadBalancer, external IPs pending). Uses `examples/istio-kiali/helmfile.yaml` and `chartfiles/istio/`; proxyv2 injection and pull-secret format detection covered. | [Helm-base](https://blob.istio.io/istio-release/charts) - [GitHub](https://github.com/istio/istio) |
| Personal Needs      | kiali                 | 0.4.0         | 0.4.0        | Kiali 2.36.1 deployed in `istio-system` with the Istio Helmfile example and verified readiness-only on MicroK8s/Zot (`deployment.image_pull_secrets` string-list detection). Ingress exposure via Istio Gateway/VirtualService is out of scope. | [Helm](https://kiali.org/helm-charts/kiali-server) - [GitHub](https://github.com/kiali/kiali) |
| Personal Needs      | kafka operator        | 0.5.0         | 0.5.0        | Strimzi `strimzi-kafka-operator` 1.4.0 operator package and deploy verified on 0.5.0 (operator pod ready; operator-only tier). Recipe `chartfiles/strimzi/values.yaml` pins the operator and Kafka 4.4.0 operand image tags (`1.4.0-kafka-4.4.0`); operand images (kafka, kafka-bridge 1.3.0, buildah and maven-builder 1.4.0) are packaged. A Kafka custom-resource deployment was not verified: the chart's rendered image-map env vars point at quay.io and are not rewritten by Kod's value hints. | [OCI](oci://quay.io/strimzi-helm/strimzi-kafka-operator) - [Helm](https://strimzi.io/charts/) - [GitHub](https://github.com/strimzi/strimzi-kafka-operator) |
| Personal Needs      | NiFiKop operator      | 0.2.0         | 0.3.0        | 79.8 MiB download, 28.3 MiB kodpkg. Chart 1.18.0 package re-verified in 0.3.0; nested `image.imagePullSecrets` hint retained. Deploy-verified in 0.3.0 on MicroK8s/Zot. | [OCI](oci://ghcr.io/konpyutaika/helm-charts/nifikop) - [GitHub](https://github.com/konpyutaika/nifikop) |
| Personal Needs      | elastic cloud Operator | 0.2.0         | 0.3.0        | 1.54 GiB download, 619.5 MiB kodpkg. ECK operator 3.6.0 package re-verified in 0.3.0; `chartfiles/eck-operator/values.yaml` declares the installed Elasticsearch image for packaging. Deploy-verified in 0.3.0 on MicroK8s/Zot. | [Helm](https://helm.elastic.co/eck-operator) - [GitHub](https://github.com/elastic/cloud-on-k8s) |
| Personal Needs      | RabbitMQ              | 0.5.0         | 0.5.0        | groundhog2k/rabbitmq 2.3.12 (app 4.4.2). There is no official RabbitMQ Helm chart: the maintainers refuse to host one (issues #1637/#2092) and the operator repo ships plain manifests only. Recipe `chartfiles/rabbitmq/values.yaml` pins `image.tag` 4.4.2 and `initImage.tag` 1.37.0 (away from `stable`), adds `imagePullSecrets` and supplies the required Erlang cookie and credentials. Deploy-verified on 0.5.0 on MicroK8s/Zot (1 pod ready). | [Helm](https://groundhog2k.github.io/helm-charts) - [GitHub](https://github.com/groundhog2k/helm-charts) |
| Personal Needs      | OPA Gatekeeper        | 0.5.0         | 0.5.0        | Chart 3.24.0 deploy-verified on 0.5.0 (4 pods ready) with Recipe A `chartfiles/gatekeeper/values.yaml`: `image.release` v3.24.0, `image.crdRepository` hook image, `postInstall.probeWebhook.enabled: false` and the `postInstall.labelNamespace` image and pull secrets mirrored. Chart 3.22.2 was also package and deploy-verified earlier in 0.5.0. | [Helm](https://open-policy-agent.github.io/gatekeeper/charts) - [GitHub](https://github.com/open-policy-agent/gatekeeper) |
| Personal Needs      | kyverno               | 0.5.0         | 0.5.0        | Official `kyverno` chart 3.10.0 (app v1.20.0) from `oci://ghcr.io/kyverno/charts/kyverno`; the old Kyverno Operator row is renamed because no `kyverno/kyverno-operator` project exists (only a stale OLM bundle). Recipe `chartfiles/kyverno/values.yaml` sets `global.image.registry: ghcr.io` (collapsing the reg.kyverno.io and ghcr.io image sources), `global.imagePullSecrets` and `imagePullSecrets: null`. Packaged from a local extracted chart copy with a chart-local `kod-hints.yaml` that ignores disabled-subchart images: the remote OCI package fails on unavailable Bitnami images from the disabled reports-server/postgresql subcharts. Deploy-verified on 0.5.0 on MicroK8s/Zot (4 pods ready). | [OCI](oci://ghcr.io/kyverno/charts/kyverno) - [Helm](https://kyverno.github.io/kyverno/) - [GitHub](https://github.com/kyverno/kyverno) |
| Personal Needs      | Postgres Operator     | 0.1.0         | 0.1.0        | cloudnative-pg operator.                                                                                                                              | [TGZ](https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz) - [GitHub](https://github.com/cloudnative-pg/charts)                                                              |
| Personal Needs      | MongoDB Operator      | 0.5.0         | 0.5.0 (partial) | Percona `psmdb-operator` 1.24.0 and `psmdb-db` 1.24.0; the official community-operator chart is archived/deprecated. Recipe `chartfiles/psmdb-operator/values.yaml` pins the operator image; `chartfiles/psmdb-db/values.yaml` pins the server (8.3.17-5), operator init (1.24.0), backup agent (2.17.1) and Fluent Bit log collector (5.2.1-1) images, overrides `imagePullPolicy` to `IfNotPresent`, uses a single-member replica set and sets `unsafeFlags.replsetSize: true`. Both packages verified and deployed; operator pod ready and `psmdb-db-rs0-0`/`psmdb-db-cfg-0` reached 4/4 Running, but the default config-server replica set size (3) could not fully schedule on the single-node VM and the CR status remained `error`. See the SSPL footnote below. | [Helm](https://percona.github.io/percona-helm-charts/) - [GitHub](https://github.com/percona/percona-helm-charts) |
| Popular on Artifact Hub | grafana | ? | ? | Source identified, untested. grafana-community chart 15.9.0 (Grafana 13.4.1) after the OSS chart moved from `grafana/helm-charts`; image-renderer is optional with a `latest` default — pin or disable it. | [Helm](https://grafana-community.github.io/helm-charts) - [OCI](oci://ghcr.io/grafana-community/helm-charts/grafana) - [GitHub](https://github.com/grafana-community/helm-charts) |
| Popular on Artifact Hub | external-secrets | ? | ? | Source identified, untested. Official chart 3.0.0 (v3.0.0); templated CRDs (`installCRDs` default true); single ghcr.io image plus an optional vendored Bitwarden subchart (off by default). | [Helm](https://charts.external-secrets.io) - [OCI](oci://ghcr.io/external-secrets/charts/external-secrets) - [GitHub](https://github.com/external-secrets/external-secrets) |
| Popular on Artifact Hub | metrics-server | ? | ? | Source identified, untested. kubernetes-sigs chart 3.14.0 (0.9.0); images on registry.k8s.io; no hooks or CRDs. | [Helm](https://kubernetes-sigs.github.io/metrics-server) - [GitHub](https://github.com/kubernetes-sigs/metrics-server) |
| Popular on Artifact Hub | cilium | ? | ? | Source identified, untested. Cilium 1.20.6 chart (OCI only, `quay.io/cilium/charts/cilium`); CRDs created at runtime by the operator; many init containers and about 10 quay.io/cilium images. | [Helm](https://helm.cilium.io) - [OCI](oci://quay.io/cilium/charts/cilium) - [GitHub](https://github.com/cilium/cilium) |
| Popular on Artifact Hub | metallb | ? | ? | Source identified, untested. Chart 0.16.2; vendored crds subchart plus frr-k8s enabled by default (disable it for a simple L2/L3 test). | [Helm](https://metallb.github.io/metallb) - [OCI](oci://quay.io/metallb/chart/metallb) - [GitHub](https://github.com/metallb/metallb) |
| Popular on Artifact Hub | karpenter | ? | ? | Source identified, untested. OCI-only current source 1.16.0 (`charts.karpenter.sh` is stale, 2022); CRDs in `crds/` (AWS-only provider). | [OCI](oci://public.ecr.aws/karpenter/karpenter) - [GitHub](https://github.com/aws/karpenter-provider-aws) |
| Popular on Artifact Hub | opentelemetry-collector | ? | ? | Source identified, untested. Chart 0.185.2; `image.repository` has no default, so a values file pinning the collector image is required. | [Helm](https://open-telemetry.github.io/opentelemetry-helm-charts) - [OCI](oci://ghcr.io/open-telemetry/opentelemetry-helm-charts/opentelemetry-collector) - [GitHub](https://github.com/open-telemetry/opentelemetry-helm-charts) |
| Popular on Artifact Hub | tigera-operator | ? | ? | Source identified, untested. Calico OSS operator v3.33.1; official docs require pre-applying the separate CRD-only charts before install; pre-delete hook Job. | [Helm](https://docs.tigera.io/calico/charts) - [OCI](oci://quay.io/calico/charts/tigera-operator) - [GitHub](https://github.com/projectcalico/calico) |
| Popular on Artifact Hub | vault | ? | ? | Source identified, untested. HashiCorp chart 0.35.0 (Vault 2.2.2); chart MPL-2.0 and Vault server BUSL-1.1 — redistribution review needed; injector enabled by default. | [Helm](https://helm.releases.hashicorp.com) - [GitHub](https://github.com/hashicorp/vault-helm) |
| Popular on Artifact Hub | longhorn | ? | ? | Source identified, untested. Chart 1.13.1; templated CRDs and upgrade hooks; about 10 docker.io/longhornio images; supports `global.imageRegistry`. | [Helm](https://charts.longhorn.io) - [GitHub](https://github.com/longhorn/charts) |
| Popular on Artifact Hub | rook-ceph | ? | ? | Source identified, untested. Chart 1.21.5; vendored library and ceph-csi-operator subcharts; templated CRDs; separate rook-ceph-cluster chart. | [Helm](https://charts.rook.io/release) - [GitHub](https://github.com/rook/rook) |
| Popular on Artifact Hub | velero | ? | ? | Source identified, untested. Chart 12.2.6 (Velero 1.18.2) from the velero-io repository (the legacy vmware-tanzu index is stale); 13 CRDs in `crds/` plus upgrade-crds and cleanup hooks. | [Helm](https://velero-io.github.io/helm-chart) - [GitHub](https://github.com/velero-io/helm-chart) |
| Popular on Artifact Hub | keda | ? | ? | Source identified, untested. Chart 2.21.2; six CRDs as normal templates; three ghcr.io/kedacore images; webhook certificates are self-generated. | [Helm](https://kedacore.github.io/charts) - [GitHub](https://github.com/kedacore/charts) |
| Popular on Artifact Hub | gitlab | ? | ? | Source identified, untested. Chart 10.7.0 (GitLab 19.7.0); heavy: 13 vendored subcharts and multiple hook Jobs; MIT chart/core with proprietary `ee/` components. | [Helm](https://charts.gitlab.io) - [OCI](oci://registry.gitlab.com/charts/charts.gitlab.io/release/gitlab) - [GitHub](https://github.com/gitlab-org/charts/gitlab) |

**SSPL redistribution footnote (MongoDB):** the Percona operator chart is Apache-2.0, but the MongoDB server and
Percona Server for MongoDB container images are licensed under SSPL v1. Mirroring these images into `.kodpkg`
archives or a customer registry may carry SSPL redistribution obligations; review this before redistribution.


## Container detection regression baseline

Every chart listed as validated for packaging (see the main table and [examples](examples.md))
has a compact synthetic fixture under `internal/testdata/baseline/<chart>/` and is covered
by the hermetic `internal/imagesearch_baseline_test.go`. The fixtures are original Kod-authored
test data (no vendored upstream chart files or licence text); see
[`internal/testdata/baseline/README.md`](https://github.com/bilberrysoftware/kod/blob/main/internal/testdata/baseline/README.md)
for provenance. Real upstream chart data is checked by the opt-in integration test
`internal/imagesearch_realcharts_integration_test.go`, which downloads pinned chart archives
into temporary directories, verifies pinned SHA-256 checksums and skips cleanly when Helm or
network access is unavailable (`go test -tags=integration -count=1 ./internal -run TestRealChartContainerDetectionBaselineIntegration`).

The existing detection routines in `internal/imagesearch.go` are called by
`internal/importhelm.go` in this order:

- **Option 1** — `FindContainerImagesByImageChildValues` for the top-level `image:` block's
  `registry`, `repository`, `tag` and `digest` children.
- **Option 2** — `FindContainerImagesByImageTagSearch` recursively searches for values keys
  matching `.*[iI]mage$` (for example `image`, `grafana.image`, `server.image`, component
  `image` blocks and nested `imagePullSecrets`).
- **Option 3** — `FindContainerImagesByGlobalRegistryAndComponentName` and
  `FindContainerImageByComponentNameSearchGivenPath` for a top-level `imageRegistry` plus
  `imageRepository` or `imageNamespace`, and component `image.name`, `image.tag` and
  `image.digest` values.

Bundled subcharts are processed with the same Option 1/Option 2 pipeline and their hints are
flattened into the root hints file.

| Chart | Fixture version | Detection path(s) exercised | Baseline test (`internal/imagesearch_baseline_test.go`) | Expected aggregate images / hints | Required `package -f` values file | Example |
|-------|-----------------|----------------------------|---------------------------------------------------------|-----------------------------------|-----------------------------------|---------|
| kube-prometheus-stack | 84.4.0 | Option 2 at root (`*.image` blocks); bundled grafana, kube-state-metrics, prometheus-node-exporter and prometheus-windows-exporter subcharts use Option 1 and Option 2 | `TestContainerDetectionBaselineFullPipeline/kube-prometheus-stack` and `TestContainerDetectionBaselineMethodMapping/kube-prometheus-stack` | 6 images / 6 hints | `chartfiles/kube-prometheus-stack/values.yaml` | `kod package -r oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack -f chartfiles/kube-prometheus-stack/values.yaml` ([details](examples.md#kube-prometheus-stack)) |
| argo-cd | 9.5.2 | Option 2 at root (global, dex, redis, server and extensions `image` blocks); bundled redis-ha subchart uses Option 1 and Option 2 | `TestContainerDetectionBaselineFullPipeline/argo-cd` and `TestContainerDetectionBaselineMethodMapping/argo-cd` | 4 images / 4 hints | None | `kod package -r oci://ghcr.io/argoproj/argo-helm/argo-cd` ([details](examples.md#argo-cd)) |
| cert-manager | v1.22.0 | Option 3 at root (`imageRegistry: quay.io`, `imageNamespace: jetstack`, component `image.name`/`tag`); bundled vault-issuer subchart uses the component-name convention | `TestContainerDetectionBaselineFullPipeline/cert-manager` and `TestContainerDetectionBaselineMethodMapping/cert-manager` | 3 images / 3 hints | `chartfiles/cert-manager/values.yaml` | `kod package -r https://charts.jetstack.io -c cert-manager -f chartfiles/cert-manager/values.yaml` ([details](examples.md#cert-manager)) |
| postgres (Postgresql standalone) | 0.1.1 | Option 1 and Option 2 at root (`image.repository` without a tag; tag defaults to `Chart.appVersion`) | `TestContainerDetectionBaselineFullPipeline/postgres` and `TestContainerDetectionBaselineMethodMapping/postgres` | 1 image / 1 hint | None | `kod package -r https://raw.githubusercontent.com/hansehe/postgres-helm/master/helm/charts/postgres -c postgres` ([details](examples.md#postgres-standalone)) |
| prometheus | 29.4.0 | Option 2 at root (`server.image` and `configmapReload.prometheus.image`); bundled alertmanager, kube-state-metrics, prometheus-node-exporter and prometheus-pushgateway subcharts use Option 1 and Option 2 (including blank `registry: ""` with registry in `repository`) | `TestContainerDetectionBaselineFullPipeline/prometheus` and `TestContainerDetectionBaselineMethodMapping/prometheus` | 6 images / 6 hints | `chartfiles/prometheus/values.yaml` | `kod package -r oci://ghcr.io/prometheus-community/charts/prometheus -f chartfiles/prometheus/values.yaml` ([details](examples.md#prometheus)) |
| cloudnative-pg (Postgres Operator) | 0.28.0 | Option 1 and Option 2 at root (`image.repository`; tag defaults to `Chart.appVersion`); bundled cluster subchart has no detected images | `TestContainerDetectionBaselineFullPipeline/cloudnative-pg` and `TestContainerDetectionBaselineMethodMapping/cloudnative-pg` | 1 image / 1 hint | None | `kod package -c https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz` ([details](examples.md#postgres-operator)) |
| eck-operator (Elastic Cloud Operator) | 3.6.0 | Option 1 and Option 2 at root (`image.repository`; `tag: null` defaults to `Chart.appVersion`); bundled eck-operator-crds subchart has no detected images | `TestContainerDetectionBaselineFullPipeline/eck-operator` and `TestContainerDetectionBaselineMethodMapping/eck-operator` | 1 image / 1 hint (fixture without extra values) | `chartfiles/eck-operator/values.yaml` (optional; declares installed Elasticsearch image) | `kod package -r https://helm.elastic.co -c eck-operator --chart-version 3.6.0 -f chartfiles/eck-operator/values.yaml` |
| loki | 7.8.0 | Option 2 at root (component `image` blocks; `global.imageRegistry: null` leaves Option 3 negative); bundled grafana-agent-operator, minio and rollout-operator subcharts use Option 1 and Option 2 | `TestContainerDetectionBaselineFullPipeline/loki` and `TestContainerDetectionBaselineMethodMapping/loki` | 5 images / 5 hints | `chartfiles/loki/values.yaml` (chart default values are not a working configuration) | `kod package -r https://grafana.github.io/helm-charts -c loki --chart-version 7.8.0 -f chartfiles/loki/values.yaml` ([details](examples.md#loki)) |
| NiFiKop operator | 1.18.0 | Option 1 and Option 2 at root (`image.repository` and `image.tag`); Option 2 also discovers the nested `image.imagePullSecrets` map (`name` and `enabled` flag) | `TestContainerDetectionBaselineFullPipeline/nifikop` and `TestContainerDetectionBaselineMethodMapping/nifikop` | 1 image / 1 hint | None | `kod package -r oci://ghcr.io/konpyutaika/helm-charts -c nifikop` ([details](examples.md#nifikop-operator)) |
| kyverno (detection fixture) | 3.10.0 | Option 1 per-component `image` blocks with unset `registry` and a `defaultRegistry` fallback; nested `global.image.registry` override; explicit-registry `test.image` | `TestKyvernoDefaultRegistryDetection` and `TestKyvernoNestedGlobalImageRegistryOverrideDetection` | 2 images / 2 hints (synthetic fixture) | `chartfiles/kyverno/values.yaml` | `kod package -c ./charts/kyverno --chart-version 3.10.0 -f chartfiles/kyverno/values.yaml` (local extracted chart with a chart-local `kod-hints.yaml`; the remote OCI package fails on disabled-subchart Bitnami images) |
| strimzi-kafka-operator (detection fixture) | 1.4.0 | Option 3 `defaultImage*` with component `image.name`/`tag`; object-list `image.imagePullSecrets` | `TestStrimziDefaultImageConventionDetection` | 4 images / 4 hints (synthetic fixture) | `chartfiles/strimzi/values.yaml` | `kod package -r oci://quay.io/strimzi-helm/strimzi-kafka-operator --chart-version 1.4.0 -f chartfiles/strimzi/values.yaml` |

The replacement charts added in the 0.5.0 validation run (RabbitMQ 2.3.12, Loki 22.8.3, Gatekeeper 3.24.0, Kyverno 3.10.0, Strimzi 1.4.0 and Percona psmdb 1.24.0) have detection fixtures where the detection shape is new (Kyverno `defaultRegistry` and `global.image.registry`, Strimzi object-list `image.imagePullSecrets`, Gatekeeper `image.crdRepository`). Full baseline fixtures for the replacement charts themselves are follow-up work.

The expected aggregate image sets include images discovered in bundled subcharts. Any change
to container detection must keep these baseline tests green; new charts or new detection
paths should add a row here and a matching fixture/test before changing shared logic.

The current definition of 'deployed with kod' is that all containers were from the local registry and all jobs 
completed successfully and all other pods/containers remain in the running state. There has been no functionality
validation of the installed container instances as of v0.3.0 as this is application specific.

Once a chart works with kod, we shall use it and its latest version to revalidate kod on a regular basis. We'd only drop
support for a chart if the author did something drastic that prevented us from continuing support, such as close sourcing
version tags or other information necessary for validation.

## Future validated charts planned

The top-ten monthly most viewed charts on [Artifact Hub](https://artifacthub.io/stats) were reviewed for
v0.3.0 (ingress-nginx is retired). The 0.5.0 validation run completed the replacement work for Loki, RabbitMQ,
OPA Gatekeeper, Kyverno, Kafka (Strimzi) and MongoDB (Percona); see the 0.5.0 validation run table above and the
replacement rows in the main table. The next validation steps are:

- full baseline fixtures for the replacement charts (RabbitMQ, Loki 22.8.3, Gatekeeper 3.24.0, Kyverno, Strimzi, Percona)
- packaging and deployment trials for the untested popular Artifact Hub rows listed at the bottom of the main table
- Strimzi Kafka custom-resource deployment beyond the operator-only tier, and per-chart binary re-runs on the final 0.5.0 binary
- keeping ECK and NiFiKop package/deploy verification current as charts change

See [the Examples page](examples.md) for tested commands and [Features planning](../devguide/planning.md)
for release scheduling. Chart-specific custom hints and commented values examples are available under
`chartfiles/`; built-in per-chart hint libraries are not shipped inside the binary yet.

## A note on Bitnami Charts

A recent change to Broadcom / VMware / Bitnami's chart and container publishing has basically
broken all publicly published Bitnami charts. You can see 
[a discussion on the issue here](https://github.com/bitnami/charts/issues/36459).

The TL;DR is that the helm charts are still accessible via the Bitnami GitHub and website, but the image
repository and tag they point to is incorrect. For example, instead of docker.io/bitnami/redis is now
docker.io/bitnamilegacy/redis and hasn't been updated in 8 months. The only tags available on docker.io/bitnami
are latest and a tag which is a sha256 hash of something. You therefore cannot identify the version from
the tag, and all the references in the Bitnami helm charts are now wrong - so they won't install without help.

Kod v0.3.0 rejects container images tagged `latest` by default; pass `--allow-latest-tag` explicitly if you
intend to override the broken Bitnami references in a values file (Kod 0.5.0 also offers
`--resolve-latest-tag` for a verified non-latest alias tag). For specific named versions you can use
`kod package -f <myvalues.yaml>` for packaging-time values or the supported `kod deploy -f <myvalues.yaml>`
override, manually replacing the broken Bitnami references with tags Broadcom provides. We have not validated
this workflow with Bitnami charts.

In summary, if you want to use opensource charts and opensource container images, avoid the Bitnami charts as they
will now rapidly bitrot and diverge from the opensource image versions as time goes on.

As a result of this licensing change, we cannot validate Bitnami charts to work against kod, and so we'll look
for alternative helm chart and container image providers where the Bitnami charts appear in the most viewed
charts. (They will naturally drop out of the rankings over time, as more people recognise they are 
broken/unavailable to the public).

We therefore DO NOT SUPPORT the use of kod against Bitnami charts, although you're welcome to try it out on them
and let us know if it works. Any issues raised on our project asking us to fix issues with these charts will
result in them being closed as kod is working 'as designed'. Please reproduce any issues on equivalent opensource charts
and report those issues instead, as we can test and validate those.

The following Bitnami charts were previously usable only with the `latest` container tag; they remain
unsupported in v0.3.0 (where `latest` is rejected unless `--allow-latest-tag` is used; Kod 0.5.0 adds
`--resolve-latest-tag` for verified non-latest alias tags):-

- bitnami/mongodb
- bitnami/postgresql
- bitnami/redis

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
`PATH`; the tested minimum is 1.0.0 (validated with 1.0.0 and 1.10.0). Deploy uses
`helmfile sync` against package-local chart paths/values with no remote repository
access. Release names/namespaces come from the Helmfile, so explicit `-d` and `-n`
are rejected for Helmfile packages; `-f` is the Helmfile state-values override file.
Helmfile packages carry an explicit `deploy.list` of installable releases;
bundled chart dependencies remain available to Helm and their images are packaged
but are not deployed as independent releases. Optional `kod-namespaces.yaml`
configuration creates and labels namespaces before Helmfile runs, and `kod destroy`
removes releases and Kod-owned namespaces. Multiple independent Helmfiles are not
supported.

