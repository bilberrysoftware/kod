# Validated Charts

Below is the validation progress and the tested working versions of kod that support them.

As of kod v0.5.0:

- 9 of the top 10 charts package successfully on 0.5.0 (ingress-nginx is retired by its owner)
- 9 of those are deploy-verified on 0.5.0
- 10 additional `personal needs` charts package successfully; 9 are deploy-verified on 0.5.0 and the Percona MongoDB database is partially verified (operator and database pods started; the CR did not reach full readiness on the single-node VM)

Packaging verification means `kod package` produced a package and container discovery/archives were checked.
Deployment verification means the deployed chart was tested with kod's generated values and containers.

Downloaded-folder sizes below are measured from the combined unpacked `charts/` and `containers/`
directories and the final `.kodpkg` file, in MiB/GiB.

| Source              | Chart                 | Package from | Deployed from | Notes | Links |
|---------------------|-----------------------|---------|--------|-------|-------|
| Artifact.io top ten | kube-prometheus-stack | 0.2.0 | 0.2.0 | 3.7GiB download, 1GiB kodpkg. Requires `package -f chartfiles/kube-prometheus-stack/values.yaml` (see [examples](examples.md)) for node-exporter to work. Deploy-verified (6 pods ready). | [OCI](oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack) - [GitHub] |
| Artifact.io top ten | argo-cd               | 0.2.0 | 0.2.0 | 1GiB download, 262MiB kodpkg. Deploy-verified (7 pods ready). | [OCI](oci://ghcr.io/argoproj/argo-helm/argo-cd) - [Helmfile info](https://github.com/argoproj/argo-helm/blob/main/README.md) - [GitHub](https://github.com/argoproj/argo-helm/tree/main/charts/argo-cd) |
| Artifact.io top ten | cert-manager          | 0.2.0 | 0.2.0 | 271MiB download, 54MiB kodpkg. Requires `package -f chartfiles/cert-manager/values.yaml`. Deploy-verified (3 pods ready). | [Helm](https://charts.jetstack.io/cert-manager) - [GitHub] |
| Artifact.io top ten | postgresql            | 0.2.0 | 0.2.0 | 403MiB download, 92MiB kodpkg. Standalone postgres chart. Deploy-verified (1 pod ready). | [Helm](https://raw.githubusercontent.com/hansehe/postgres-helm/master/helm/charts/postgres/postgres) - [GitHub](https://github.com/hansehe/postgres-helm/tree/master/helm/postgres) |
| Artifact.io top ten | traefik               | 0.3.0 | 0.3.0 | 219.0 MiB download, 41.4 MiB kodpkg. Chart 43.4.0 with `chartfiles/traefik/values.yaml` (explicit image pin); `deployment.imagePullSecrets` support. Deploy-verified (1 pod ready); LoadBalancer external IP remains pending on MicroK8s without MetalLB. | [Helm](https://traefik.github.io/charts) - [GitHub](https://github.com/traefik/traefik-helm-chart) |
| Artifact.io top ten | redis                 | 0.3.0 | 0.3.0 | 59.7 MiB download, 12.1 MiB kodpkg. OT Redis Operator chart `redis-operator` 0.28.1; `imageName`/`imageTag`/`initContainerImageTag` and `redisOperator.imagePullSecrets` supported. Deploy-verified (1 pod ready). | [Helm](https://ot-container-kit.github.io/helm-charts/redis-operator) - [GitHub](https://github.com/OT-CONTAINER-KIT/redis-operator) |
| Artifact.io top ten | ingress-nginx         | N/A | N/A | Retired by owner. | [Retired 24 Mar 2026](https://kubernetes.io/blog/2025/11/11/ingress-nginx-retirement/) |
| Artifact.io top ten | loki                  | 0.3.0 | 0.5.0 | Chart 22.8.3 from the grafana-community repository. Recipe `chartfiles/loki/values.yaml` uses Monolithic mode with local filesystem storage, disables test, canary, cache, gateway and rollout-operator components, and pins the chart-default test image (3.7.11) and empty kubectl hook tag (v1.35.6) because Kod scans chart defaults. 11 images packaged. 168.1 MiB kodpkg (unpacked download size not recorded). Deploy-verified (1 pod ready). | [Helm](https://grafana-community.github.io/helm-charts) - [GitHub](https://github.com/grafana-community/helm-charts/tree/main/charts/loki) |
| Artifact.io top ten | keycloak              | 0.3.0 | 0.3.0 | 2.48 GiB download, 893.5 MiB kodpkg. `codecentric/keycloakx` 7.4.1 with `chartfiles/keycloakx/values.yaml` for the required start command and dev-file database; numeric `dbchecker.image.tag` handled safely. Deploy-verified (1 pod ready). | [Helm](https://codecentric.github.io/helm-charts) - [GitHub](https://github.com/codecentric/helm-charts) |
| Artifact.io top ten | prometheus            | 0.2.0 | 0.2.0 | 719MiB download, 224MiB kodpkg. Requires `package -f chartfiles/prometheus/values.yaml`. Deploy-verified (5 pods ready). | [OCI](oci://ghcr.io/prometheus-community/charts/prometheus) - [Helm](https://prometheus-community.github.io/helm-charts/prometheus) - [GitHub] |
| Personal Needs      | istio                 | 0.4.0 | 0.4.0 | Helmfile example with Istio 1.32.2 `base`, `istiod` and three `gateway` releases (egress ClusterIP; admin and app ingress LoadBalancer, external IPs pending). Uses `examples/istio-kiali/helmfile.yaml` and `chartfiles/istio/`; proxyv2 injection and pull-secret format detection covered. Same Helmfile package as Kiali: 166.2 MiB kodpkg (unpacked download size not recorded). Deploy-verified (all releases; pods ready). | [Helm-base](https://blob.istio.io/istio-release/charts) - [GitHub](https://github.com/istio/istio) |
| Personal Needs      | kiali                 | 0.4.0 | 0.4.0 | Kiali 2.36.1 deployed in `istio-system` with the Istio Helmfile example and verified readiness-only (`deployment.image_pull_secrets` string-list detection). Ingress exposure via Istio Gateway/VirtualService is out of scope. Same Helmfile package as Istio: 166.2 MiB kodpkg (unpacked download size not recorded). | [Helm](https://kiali.org/helm-charts/kiali-server) - [GitHub](https://github.com/kiali/kiali) |
| Personal Needs      | kafka operator        | 0.5.0 | 0.5.0 | Strimzi `strimzi-kafka-operator` 1.4.0. Recipe `chartfiles/strimzi/values.yaml` pins the operator image and the Kafka 4.4.0 operand image tags (`1.4.0-kafka-4.4.0`); operand images (kafka, kafka-bridge 1.3.0, buildah and maven-builder 1.4.0) are packaged. Operator pod ready (operator-only tier); a Kafka custom-resource deployment is not verified because the chart's rendered image-map env vars point at quay.io and are not rewritten by Kod's value hints. 948.9 MiB kodpkg (unpacked download size not recorded). | [OCI](oci://quay.io/strimzi-helm/strimzi-kafka-operator) - [Helm](https://strimzi.io/charts/) - [GitHub](https://github.com/strimzi/strimzi-kafka-operator) |
| Personal Needs      | NiFiKop operator      | 0.2.0 | 0.3.0 | 79.8 MiB download, 28.3 MiB kodpkg. Chart 1.18.0; requires cert-manager CRDs; nested `image.imagePullSecrets` hint. Deploy-verified (1 pod ready). | [OCI](oci://ghcr.io/konpyutaika/helm-charts/nifikop) - [GitHub](https://github.com/konpyutaika/nifikop) |
| Personal Needs      | elastic cloud Operator | 0.2.0 | 0.3.0 | 1.54 GiB download, 619.5 MiB kodpkg. ECK operator 3.6.0 with `chartfiles/eck-operator/values.yaml` (declares the installed Elasticsearch image for packaging). Deploy-verified (1 pod ready). | [Helm](https://helm.elastic.co/eck-operator) - [GitHub](https://github.com/elastic/cloud-on-k8s) |
| Personal Needs      | RabbitMQ              | 0.5.0 | 0.5.0 | groundhog2k/rabbitmq 2.3.12 (app 4.4.2). Recipe `chartfiles/rabbitmq/values.yaml` pins `image.tag` 4.4.2 and `initImage.tag` 1.37.0, adds `imagePullSecrets` and supplies the required Erlang cookie and credentials. Deploy-verified (1 pod ready). 96.2 MiB kodpkg (unpacked download size not recorded). | [Helm](https://groundhog2k.github.io/helm-charts) - [GitHub](https://github.com/groundhog2k/helm-charts) |
| Personal Needs      | OPA Gatekeeper        | 0.3.0 | 0.5.0 | Chart 3.24.0 with Recipe A `chartfiles/gatekeeper/values.yaml`: `image.release` v3.24.0, `image.crdRepository` hook image, `postInstall.probeWebhook.enabled: false`, and the `postInstall.labelNamespace` image and pull secrets mirrored. Deploy-verified (4 pods ready). 58.4 MiB kodpkg (unpacked download size not recorded). | [Helm](https://open-policy-agent.github.io/gatekeeper/charts) - [GitHub](https://github.com/open-policy-agent/gatekeeper) |
| Personal Needs      | kyverno               | 0.5.0 | 0.5.0 | Official `kyverno` chart 3.10.0 (app v1.20.0) from `oci://ghcr.io/kyverno/charts/kyverno`. Recipe `chartfiles/kyverno/values.yaml` sets `global.image.registry: ghcr.io`, `global.imagePullSecrets` and `imagePullSecrets: null`. Packaged from a local extracted chart copy with a chart-local `kod-hints.yaml` ignoring disabled-subchart images (the remote OCI package fails on unavailable Bitnami images from the disabled reports-server/postgresql subcharts). Deploy-verified (4 pods ready). 126.8 MiB kodpkg (unpacked download size not recorded). | [OCI](oci://ghcr.io/kyverno/charts/kyverno) - [Helm](https://kyverno.github.io/kyverno/) - [GitHub](https://github.com/kyverno/kyverno) |
| Personal Needs      | Postgres Operator     | 0.1.0 | 0.1.0 | cloudnative-pg operator chart 0.28.0; chart archive packaged locally. Deploy-verified (1 pod ready). 22.4 MiB kodpkg (unpacked download size not recorded). | [TGZ](https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz) - [GitHub](https://github.com/cloudnative-pg/charts) |
| Personal Needs      | MongoDB Operator      | 0.5.0 | 0.5.0 (partial) | Percona `psmdb-operator` 1.24.0 and `psmdb-db` 1.24.0. Recipes `chartfiles/psmdb-operator/values.yaml` and `chartfiles/psmdb-db/values.yaml` pin the server (8.3.17-5), operator init (1.24.0), backup agent (2.17.1) and Fluent Bit log collector (5.2.1-1) images, override `imagePullPolicy` to `IfNotPresent`, use a single-member replica set and set `unsafeFlags.replsetSize: true`. Both packages verified and deployed; operator pod ready and `psmdb-db-rs0-0`/`psmdb-db-cfg-0` 4/4 Running, but the default config-server replica set size (3) could not fully schedule on the single-node VM and the CR status remained `error`. Operator: 250 MiB download, 55.2 MiB kodpkg. Database: 2.93 GiB download, 730 MiB kodpkg. See the SSPL footnote below. | [Helm](https://percona.github.io/percona-helm-charts/) - [GitHub](https://github.com/percona/percona-helm-charts) |
| Popular on Artifact Hub | grafana | ? | ? | Blocked in the S04 VM run: no chartfile recipe for disabling/pinning the optional `image-renderer` `latest` image was created; not attempted. Grafana-community chart 15.9.0 (Grafana 13.4.1). | [Helm](https://grafana-community.github.io/helm-charts) - [OCI](oci://ghcr.io/grafana-community/helm-charts/grafana) - [GitHub](https://github.com/grafana-community/helm-charts) |
| Popular on Artifact Hub | external-secrets | 0.6.0-dev | 0.6.0-dev | Official chart 3.0.0 (v3.0.0) from `oci://ghcr.io/external-secrets/charts/external-secrets`. Packaged and deployed on the S04 MicroK8s/Zot VM with `--wait`; Helm status deployed, 3 pods ready (operator, cert-controller, webhook). Templated CRDs (`installCRDs` default true) and the optional vendored Bitwarden subchart (off by default) were handled. | [Helm](https://charts.external-secrets.io) - [OCI](oci://ghcr.io/external-secrets/charts/external-secrets) - [GitHub](https://github.com/external-secrets/external-secrets) |
| Popular on Artifact Hub | metrics-server | 0.6.0-dev | ? (deploy failed) | kubernetes-sigs chart 3.14.0 (0.9.0) packaged successfully from the HTTPS repository; deploy images copied to the local Zot and Helm installed, but the pod stayed `0/1 Running` and `kod deploy --wait` timed out after 300s (`Error: context canceled`); not deploy-verified in S04. | [Helm](https://kubernetes-sigs.github.io/metrics-server) - [GitHub](https://github.com/kubernetes-sigs/metrics-server) |
| Popular on Artifact Hub | cilium | ? | ? | Blocked in the S04 VM run: OCI-only chart 1.20.6 has many init containers/about 10 quay.io/cilium images and replacing single-node MicroK8s networking is cluster-disruptive; not attempted. | [Helm](https://helm.cilium.io) - [OCI](oci://quay.io/cilium/charts/cilium) - [GitHub](https://github.com/cilium/cilium) |
| Popular on Artifact Hub | metallb | ? | ? | Blocked in the S04 VM run: no chartfile values recipe for disabling frr-k8s / configuring L2-L3 and the single-node VM has no MetalLB test setup; not attempted. | [Helm](https://metallb.github.io/metallb) - [OCI](oci://quay.io/metallb/chart/metallb) - [GitHub](https://github.com/metallb/metallb) |
| Popular on Artifact Hub | karpenter | ? | ? | Blocked in the S04 VM run: OCI-only 1.16.0 is AWS-provider specific with `crds/`; no AWS cluster is available for a meaningful deploy trial; not attempted. | [OCI](oci://public.ecr.aws/karpenter/karpenter) - [GitHub](https://github.com/aws/karpenter-provider-aws) |
| Popular on Artifact Hub | opentelemetry-collector | ? | ? | Blocked in the S04 VM run: chart 0.185.2 has no default `image.repository`; a values recipe pinning the collector image is required and was not created; not attempted. | [Helm](https://open-telemetry.github.io/opentelemetry-helm-charts) - [OCI](oci://ghcr.io/open-telemetry/opentelemetry-helm-charts/opentelemetry-collector) - [GitHub](https://github.com/open-telemetry/opentelemetry-helm-charts) |
| Popular on Artifact Hub | tigera-operator | ? | ? | Blocked in the S04 VM run: Calico OSS operator v3.33.1 requires pre-applying separate CRD-only charts and a pre-delete hook; not attempted in the time/disk budget. | [Helm](https://docs.tigera.io/calico/charts) - [OCI](oci://quay.io/calico/charts/tigera-operator) - [GitHub](https://github.com/projectcalico/calico) |
| Popular on Artifact Hub | vault | ? | ? | Blocked in the S04 VM run: chart 0.35.0/Vault 2.2.2 requires redistribution review (chart MPL-2.0, Vault BUSL-1.1) and injector setup; not attempted. | [Helm](https://helm.releases.hashicorp.com) - [GitHub](https://github.com/hashicorp/vault-helm) |
| Popular on Artifact Hub | longhorn | ? | ? | Blocked in the S04 VM run: chart 1.13.1 has templated CRDs/upgrade hooks and about 10 longhornio images; disk/time and single-node storage-cluster requirements were not attempted. | [Helm](https://charts.longhorn.io) - [GitHub](https://github.com/longhorn/charts) |
| Popular on Artifact Hub | rook-ceph | ? | ? | Blocked in the S04 VM run: chart 1.21.5/vendored Ceph CSI operator and CRDs need a multi-node Ceph storage trial; not attempted on the single-node VM. | [Helm](https://charts.rook.io/release) - [GitHub](https://github.com/rook/rook) |
| Popular on Artifact Hub | velero | ? | ? | Blocked in the S04 VM run: chart 12.2.6/v1.18.2 has 13 CRDs, upgrade-crds/cleanup hooks and needs a backup target; not attempted. | [Helm](https://velero-io.github.io/helm-chart) - [GitHub](https://github.com/velero-io/helm-chart) |
| Popular on Artifact Hub | keda | 0.6.0-dev | 0.6.0-dev | Chart 2.21.2 from the HTTPS kedacore repository. Packaged and deployed on the S04 MicroK8s/Zot VM with `--wait`; Helm status deployed, 3 pods ready (operator, metrics-apiserver, admission-webhooks), including self-generated webhook certificates and six templated CRDs. | [Helm](https://kedacore.github.io/charts) - [GitHub](https://github.com/kedacore/charts) |
| Popular on Artifact Hub | gitlab | ? | ? | Blocked in the S04 VM run: chart 10.7.0/v19.7.0 is very heavy (13 vendored subcharts, multiple hook Jobs, proprietary `ee/` components) and requires licence/redistribution review; not attempted in the VM disk/time budget. | [Helm](https://charts.gitlab.io) - [OCI](oci://registry.gitlab.com/charts/charts.gitlab.io/release/gitlab) - [GitHub](https://github.com/gitlab-org/charts/gitlab) |

**SSPL footnote (MongoDB):** the Percona charts are Apache-2.0, but the MongoDB server and Percona Server for MongoDB images are SSPL v1; mirroring them into `.kodpkg` archives or a customer registry may carry SSPL redistribution obligations — review before redistribution.

## Future validated charts planned

## Helmfile examples

S05 added support for Helmfile 1.10 local bases/environments/release templates,
restricted `.gotmpl`, local sub-Helmfiles and `--selector`. The table records
the source/licence/maintenance review and offline package/resolution trials for
selected public maintained examples (Helmfile official repository, MIT,
maintained commit `1d6ac9c481f457d89ee73e4bff94b8343dad1978` at 2027-01-01; and
`zufardhiyaulhaq/community-ops`, Apache-2.0, maintained push 2027-01-01).
`cloudposse-archives/helmfiles` (Apache-2.0) was reviewed but is archived since
2024-03-21 and excluded as a maintained example. Live VM deploy for all S05
examples is explicitly deferred to S07 (Boudica node offline); no S05
pod-readiness claim is made.

| Example / source | Features | Package / resolution result | Deploy | Notes |
|------------------|----------|-----------------------------|--------|-------|
| [helmfile/helmfile `examples/deployments/local`](https://github.com/helmfile/helmfile/tree/main/examples/deployments/local) | static local chart + relative values path | **Package PASS** with real Helmfile 1.10.0 trial harness | Deferred to S07 | Official MIT example; local paths-example chart and `values.yaml` resolved and packaged. |
| [helmfile/helmfile `issue-2599-default-inherit`](https://github.com/helmfile/helmfile/tree/main/test/integration/test-cases/issue-2599-default-inherit) | `templates`, `defaultInherit`, `inherit`/`except`, local `raw` chart | **Package PASS** (2 releases) | Deferred to S07 | Official maintained integration fixture; template inheritance resolved via Helmfile 1.10. |
| [helmfile/helmfile `inherits-subhelmfile` `helmfile-env.yaml`](https://github.com/helmfile/helmfile/tree/main/test/integration/test-cases/inherits-subhelmfile) | `environments` + local gotmpl sub-Helmfile child, env inheritance, local `raw` chart | **Package PASS** | Deferred to S07 | Official maintained fixture; local sub-Helmfile gotmpl and environment values resolved offline. |
| [helmfile/helmfile `v1-subhelmfile-multi-bases-with-array-values`](https://github.com/helmfile/helmfile/tree/main/test/integration/test-cases/v1-subhelmfile-multi-bases-with-array-values) | gotmpl root/sub-Helmfile, multiple bases, `--environment dev`, templated values | **Offline resolution PASS**; package not run | Deferred to S07 | Resolved release/values/chart mapping verified; remote `incubator/raw` chart repository not fetched in this trial. |
| [helmfile/helmfile `issue-2544`](https://github.com/helmfile/helmfile/tree/main/test/integration/test-cases/issue-2544) | per-sub-Helmfile `selectors` | **Rejected as designed** | n/a | Kod rejects per-sub-Helmfile selectors per approved D4; use root `--selector`. |
| [helmfile/helmfile `issue-1172-selector-required-env`](https://github.com/helmfile/helmfile/tree/main/test/integration/test-cases/issue-1172-selector-required-env) | gotmpl with `requiredEnv` + selector labels | **Rejected as designed** | n/a | Kod rejects unsafe host environment template functions (`requiredEnv`) per D3. |
| [helmfile/helmfile `examples/remote`](https://github.com/helmfile/helmfile/tree/main/examples/remote) | remote `git::` sub-Helmfile/chart | **Rejected as designed** | n/a | Remote sources are unsupported; only local bundled Helmfile trees are accepted. |
| [community-ops home-lab-kubernetes-01](https://github.com/zufardhiyaulhaq/community-ops/tree/master/clusters/home-lab-kubernetes-01) | static Helmfile, remote Argo CD chart repo, local release values file | **Offline resolution PASS** (1 release, chart/version/values resolved) | Deferred to S07 | Apache-2.0 maintained example; packaging/live deploy needs remote chart/image fetch and VM, deferred to S07. |
| [cloudposse-archives/helmfiles](https://github.com/cloudposse-archives/helmfiles) | archived Cloud Posse Helmfile collection | **Not selected (maintenance blocker)** | n/a | Apache-2.0 but archived since 2024-03-21; excluded from maintained-example support claims. |
| S05 local fixtures (`examples/helmfile-multifile/`, selector fixture, gotmpl/bases/templates fixture) | local sub-Helmfile, `--selector` `-sel-<8hex>`, gotmpl/environments/templates | **Package/resolution PASS** in real Helmfile 1.10 tests | Not VM-deployed in S05 | Repository example + hermetic/real-Helmfile fixture tests; see `examples/helmfile-multifile/README.md`. |

Next validation steps:

- packaging and deployment trials for the untested popular Artifact Hub rows listed at the bottom of the main table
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

