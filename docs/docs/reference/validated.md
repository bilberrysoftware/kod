# Validates Charts

Below is the validation progress and the tested, or expected (with ?) working versions of kod that support them.

As of today and kod v0.2.0:-

- 5 of the top 10 work
  - (1 is marked as withdrawn by the author)
- 2 of the additional `personal needs` charts work

| Source              | Chart                 | Package since | Deploy since | Notes                                                                                                                                                 | Links                                                                                                                                                                                                                             |
|---------------------|-----------------------|---------------|--------------|-------------------------------------------------------------------------------------------------------------------------------------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| Artifact.io top ten | kube-prometheus-stack | 0.2.0         | 0.2.0       | 3.7GiB download, 1GiB kodpkg. Requires custom values file (use package -f chartfiles/kube-prometheus-stack/values.yaml or see [examples](examples.md)) for node-exporter to work.                                                               | [OCI](oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack) - [GitHub]                                                                                                                                                    |
| Artifact.io top ten | argo-cd               | 0.2.0         | 0.2.0        | 1GiB download, 262MiB kodpkg.                                                                                                                         | [OCI](oci://ghcr.io/argoproj/argo-helm/argo-cd) - [Helmfile info](https://github.com/argoproj/argo-helm/blob/main/README.md) - [GitHub](https://github.com/argoproj/argo-helm/tree/main/charts/argo-cd)                                                                                          | 
| Artifact.io top ten | cert-manager          | 0.2.0         | 0.2.0        | 271MiB download, 54MiB kodpkg. Requires package -f chartfiles/cert-manager/values.yaml                                                                    | [Helm](https://charts.jetstack.io/cert-manager) - [GitHub]                                                                                                                                                                           |
| Artifact.io top ten | postgresql            | 0.2.0         | 0.2.0        | 403MiB download, 92MiB kodpkg. Cluster. Non-Bitnami alternative used.                                                                                 | [Helm](https://raw.githubusercontent.com/hansehe/postgres-helm/master/helm/charts/postgres/postgres) - [GitHub](https://github.com/hansehe/postgres-helm/tree/master/helm/postgres)                                                  |
| Artifact.io top ten | traefik               | 0.3.0         | ?            | Package verified with chart 43.4.0 plus chartfiles/traefik/values.yaml (explicit image pin); deployment.imagePullSecrets support added.                | [Helm](https://traefik.github.io/charts) - [GitHub](https://github.com/traefik/traefik-helm-chart)                                                                                                                                   |
| Artifact.io top ten | redis                 | 0.3.0         | ?            | Non-Bitnami: OT Redis Operator chart redis-operator 0.28.1 package verified; imageName/imageTag/initContainerImageTag and imagePullSecrets supported. | [Helm](https://ot-container-kit.github.io/helm-charts/redis-operator) - [GitHub](https://github.com/OT-CONTAINER-KIT/redis-operator)                                                                                                |
| Artifact.io top ten | ingress-nginx         | N/A           | N/A          | Retired by owner.                                                                                                                                     | [Retired 24 Mar 2026](https://kubernetes.io/blog/2025/11/11/ingress-nginx-retirement/)                                                                                                                                            |
| Artifact.io top ten | loki                  | 0.2.0         | 0.3.0?       | Package re-verified with chart 7.8.0 and chartfiles/loki/values.yaml. Uses null instead of "" for global.imageRegistry; null is handled safely. Upstream quay.io MinIO images were unavailable at package time (MinIO disabled in example values).         | [Helm](https://grafana.github.io/helm-charts) - [GitHub](https://github.com/grafana/helm-charts/tree/main/charts/loki)                                                                                                               |
| Artifact.io top ten | keycloak              | 0.3.0         | ?            | Non-Bitnami, non-OLM chart codecentric/keycloakx 7.4.1 package verified (numeric dbchecker image tag handled safely).                                                                                                             | [Helm](https://codecentric.github.io/helm-charts) - [GitHub](https://github.com/codecentric/helm-charts)                                                                                                                          |
| Artifact.io top ten | prometheus            | 0.2.0         | 0.2.0       | 719MiB download, 224MiB kodpkg. Requires package -f chartfiles/prometheus/values.yaml | [OCI](oci://ghcr.io/prometheus-community/charts/prometheus) - [Helm](https://prometheus-community.github.io/helm-charts/prometheus) - [GitHub]                                                                                          |
| Personal Needs      | istio                 | ?             | ?            | Support aimed at 0.4.0. base, istiod, gateway                                                                                                         | [Helm-base](https://istio-release.storage.googleapis.com/charts/base) - [Helm-istiod](https://istio-release.storage.googleapis.com/charts/istiod) - [Helm-gateway](https://istio-release.storage.googleapis.com/charts/gateway) - [GitHub] |
| Personal Needs      | kiali                 | ?             | ?            | Support aimed at 0.4.0.                                                                                                                               | [Helm](https://kiali.org/helm-charts/kiali-server) - [GitHub]                                                                                                                                                                        |
| Personal Needs      | kafka operator        | ?             | ?            | Strimzi                                                                                                                                               | [OCI](oci://quay.io/strimzi-helm/strimzi-kafka-operator) - [GitHub]                                                                                                                                                                  |
| Personal Needs      | NiFiKop operator      | 0.2.0         | 0.2.0        | Chart 1.18.0 package re-verified in 0.3.0 (28MiB kodpkg); nested imagePullSecrets hint retained.                                                       | [OCI](oci://ghcr.io/konpyutaika/helm-charts/nifikop) - [GitHub](https://github.com/konpyutaika/nifikop)                                                                                                                              |
| Personal Needs      | elastic cloud Operator | 0.2.0         | 0.2.0        | ECK operator 3.6.0 package re-verified; chartfiles/eck-operator/values.yaml declares the installed Elasticsearch image for packaging.                  | [Helm](https://helm.elastic.co/eck-operator) - [GitHub](https://github.com/elastic/cloud-on-k8s)                                                                                                                                       |
| Personal Needs      | RabbitMQ Operator     | ?             | ?            | ?                                                                                                                                                     | No non-Bitnami public chart                                                                                                                                                                                                       |
| Personal Needs      | OPA Gatekeeper        | 0.3.0         | ?            | gatekeeper chart 3.22.2 package verified; primary image.image.release tag path handled.                                                               | [Helm](https://open-policy-agent.github.io/gatekeeper/charts) - [GitHub](https://github.com/open-policy-agent/gatekeeper)                                                                                                             |
| Personal Needs      | Kyverno Operator     | 0.3.0?         | 0.3.0?        | 1.2GiB download, 286MiB kodpkg. Note that this references legacy Bitnami charts as subchart dependencies. Doesn't detect primary image tag name path | [GitHub](https://github.com/kyverno/kyverno) - [Docs](https://kyverno.io/docs/installation/installation/) |
| Personal Needs      | Postgres Operator    | 0.1.0         | 0.1.0        | cloudnative-pg operator                                                                                                                               | [TGZ](https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz) - [GitHub](https://github.com/cloudnative-pg/charts)                                                              |
| Personal Needs      | MongoDB Operator      | ?             | ?            | Non-Bitnami                                                                                                                                           | [Helm](https://mongodb.github.io/helm-charts/community-operator) - [GitHub]                                                                                                                                                          |

## Container detection regression baseline

Every chart listed as validated for packaging (see the main table and [examples](examples.md))
has an offline regression fixture under `internal/testdata/baseline/<chart>/` and is covered
by `internal/imagesearch_baseline_test.go`. The fixtures contain only the pinned upstream
`Chart.yaml`, `values.yaml` and bundled subchart values; no templates are needed and the tests
make no network calls. See
[`internal/testdata/baseline/README.md`](https://github.com/bilberrysoftware/kod/blob/main/internal/testdata/baseline/README.md)
for fixture provenance and regeneration notes.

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
| kube-prometheus-stack | 84.4.0 | Option 2 at root (`*.image` blocks); bundled grafana, kube-state-metrics, prometheus-node-exporter and prometheus-windows-exporter subcharts use Option 1 and Option 2 | `TestContainerDetectionBaselineFullPipeline/kube-prometheus-stack` and `TestContainerDetectionBaselineMethodMapping/kube-prometheus-stack` | 19 images / 20 hints | `chartfiles/kube-prometheus-stack/values.yaml` | `kod package -r oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack -f chartfiles/kube-prometheus-stack/values.yaml` ([details](examples.md#kube-prometheus-stack)) |
| argo-cd | 9.5.2 | Option 2 at root (global, dex, redis, server and extensions `image` blocks); bundled redis-ha subchart uses Option 1 and Option 2 | `TestContainerDetectionBaselineFullPipeline/argo-cd` and `TestContainerDetectionBaselineMethodMapping/argo-cd` | 10 images / 11 hints | None | `kod package -r oci://ghcr.io/argoproj/argo-helm/argo-cd` ([details](examples.md#argo-cd)) |
| cert-manager | v1.22.0 | Option 3 at root (`imageRegistry: quay.io`, `imageNamespace: jetstack`, component `image.name`/`tag`); bundled vault-issuer subchart uses Option 1 and Option 2 | `TestContainerDetectionBaselineFullPipeline/cert-manager` and `TestContainerDetectionBaselineMethodMapping/cert-manager` | 6 images / 6 hints | `chartfiles/cert-manager/values.yaml` | `kod package -r https://charts.jetstack.io -c cert-manager -f chartfiles/cert-manager/values.yaml` ([details](examples.md#cert-manager)) |
| postgres (Postgresql standalone) | 0.1.1 | Option 1 and Option 2 at root (`image.repository` without a tag; tag defaults to `Chart.appVersion`) | `TestContainerDetectionBaselineFullPipeline/postgres` and `TestContainerDetectionBaselineMethodMapping/postgres` | 1 image / 1 hint | None | `kod package -r https://raw.githubusercontent.com/hansehe/postgres-helm/master/helm/charts/postgres -c postgres` ([details](examples.md#postgres-standalone)) |
| prometheus | 29.4.0 | Option 2 at root (`server.image` and `configmapReload.prometheus.image`); bundled alertmanager, kube-state-metrics, prometheus-node-exporter and prometheus-pushgateway subcharts use Option 1 and Option 2 (including blank `registry: ""` with registry in `repository`) | `TestContainerDetectionBaselineFullPipeline/prometheus` and `TestContainerDetectionBaselineMethodMapping/prometheus` | 8 images / 10 hints | `chartfiles/prometheus/values.yaml` | `kod package -r oci://ghcr.io/prometheus-community/charts/prometheus -f chartfiles/prometheus/values.yaml` ([details](examples.md#prometheus)) |
| cloudnative-pg (Postgres Operator) | 0.28.0 | Option 1 and Option 2 at root (`image.repository`; tag defaults to `Chart.appVersion`); bundled cluster subchart has no detected images | `TestContainerDetectionBaselineFullPipeline/cloudnative-pg` and `TestContainerDetectionBaselineMethodMapping/cloudnative-pg` | 1 image / 1 hint | None | `kod package -c https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz` ([details](examples.md#postgres-operator)) |
| eck-operator (Elastic Cloud Operator) | 3.6.0 | Option 1 and Option 2 at root (`image.repository`; `tag: null` defaults to `Chart.appVersion`); bundled eck-operator-crds subchart has no detected images | `TestContainerDetectionBaselineFullPipeline/eck-operator` and `TestContainerDetectionBaselineMethodMapping/eck-operator` | 1 image / 1 hint (fixture without extra values) | `chartfiles/eck-operator/values.yaml` (optional; declares installed Elasticsearch image) | `kod package -r https://helm.elastic.co -c eck-operator --chart-version 3.6.0 -f chartfiles/eck-operator/values.yaml` |
| loki | 7.8.0 | Option 2 at root (component `image` blocks; `global.imageRegistry: null` leaves Option 3 negative); bundled grafana-agent-operator, minio and rollout-operator subcharts use Option 1 and Option 2 | `TestContainerDetectionBaselineFullPipeline/loki` and `TestContainerDetectionBaselineMethodMapping/loki` | 16 images / 16 hints | `chartfiles/loki/values.yaml` (chart default values are not a working configuration) | `kod package -r https://grafana.github.io/helm-charts -c loki --chart-version 7.8.0 -f chartfiles/loki/values.yaml` ([details](examples.md#loki)) |
| NiFiKop operator | 1.18.0 | Option 1 and Option 2 at root (`image.repository` and `image.tag`); Option 2 also discovers the nested `image.imagePullSecrets` map (`name` and `enabled` flag) | `TestContainerDetectionBaselineFullPipeline/nifikop` and `TestContainerDetectionBaselineMethodMapping/nifikop` | 1 image / 1 hint | None | `kod package -r oci://ghcr.io/konpyutaika/helm-charts -c nifikop` ([details](examples.md#nifikop-operator)) |

The expected aggregate image sets include images discovered in bundled subcharts. Any change
to container detection must keep these baseline tests green; new charts or new detection
paths should add a row here and a matching fixture/test before changing shared logic.

The current definition of 'deployed with kod' is that all containers were from the local registry and all jobs 
completed successfully and all other pods/containers remain in the running state. There has been no functionality
validation of the installed container instances as of v0.2.0 as this is application specific.

Once a chart works with kod, we shall use it and its latest version to revalidate kod on a regular basis. We'd only drop
support for a chart if the author did something drastic that prevented us from continuing support, such as close sourcing
version tags or other information necessary for validation.

## Future validated charts planned

We plan on trying to include testing, and hints files where needed, for 
[the top ten monthly most viewed charts on Artifact Hub](https://artifacthub.io/stats). This includes at the
time of writing:-

- kube-prometheus-stack
- argo-cd
- cert-manager
- postgresql
- traefik
- redis
- ingress-nginx
- loki
- keycloak
- prometheus

See [the Examples page](examples.md) for the commands to deploy the above charts once they have been validated 
against kod.

This list is obviously subject to change. See our [Features planning](../devguide/planning.md) page for 
details on release scheduling of new features, tests, and examples.

We also plan on supporting the most common Kubernetes Operators we use, for our own nefarious needs. 
These include in no particular order:-

- Istio helm charts (istio-base, istiod, istio gateway (ingress and egress))
- Kiali Operator
- Kafka Operator (Strimzi)
- Elastic Cloud for Kubernetes Operator (ECK Operator)
- RabbitMQ Operator (Because RabbitMQ is awesome and I will die on this hill!)
- Open Policy Agent (OPA)

We aim to provide built-in hints file support where needed, and [Working Examples](examples.md) for all
of the above eventually.

## A note on Bitnami Charts

A recent change to Broadcom / VMware / Bitnami's chart and container publishing has basically
broken all publicly published Bitnami charts. You can see 
[a discussion on the issue here](https://github.com/bitnami/charts/issues/36459).

The TL;DR is that the helm charts are still accessible via the Bitnami GitHub and website, but the image
repository and tag they point to is incorrect. For example, instead of docker.io/bitnami/redis is now
docker.io/bitnamilegacy/redis and hasn't been updated in 8 months. The only tags available on docker.io/bitnami
are latest and a tag which is a sha256 hash of something. You therefore cannot identify the version from
the tag, and all the references in the Bitnami helm charts are now wrong - so they won't install without help.

As a workaround we fallback in kod to the 'latest' tag which works fine, but only links to the most recent version.
For specific named versions you'll have to use the (COMING SOON)
feature of `kod deploy -f <myvalues.yaml>` to override, manually, the broken Bitnami references to the tags
Broadcom give you when you purchase a subscription. We've not tested this so don't even know if it's possible.
It might be the case that they've hidden the versions underneath tooling like kapp/imgpkg in Carvel Tools.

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

The following Bitnami charts work with kod, but only against the 'latest' container version tag:-

- bitnami/mongodb
- bitnami/postgresql
- bitnami/redis

## Using specific container versions

The package command supports the `-f my/custom/values.yaml` option. This means you can manually replace
the values that specify the container registry, repository (name), and version (tag) references yourself
by adding them to a custom values file and passing this to the package command.

If you don't know the location of the container references, run `kod package` against the chart once, and all
of the relevant references will be listed in the `/tmp/kod-package-MYCHART-CHARTVERSION/charts/MYCHART-CHARTVERSION-hints.yaml` file. You can then create the values file and run package again with the `-f` option pointing to your new values file.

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

## Working with a hints file, embedded within the kod binary

HINTS FILE FEATURE COMING SOON!

A hints file is normally generated by the packaging command after discovery of container image relevant values
in a Helm chart's values.yaml file. It's also possible to create your own hints file manually to supplement
the images found by the automatic search in kod. This means that any helm chart can be supported by kod for
automatic container image discovery.

The kod project will maintain a library of the most common hints file for the top most popular helm charts,
where required. The below helm charts also work with a hints file that we are supplying OOTB:-

Support for hints files to be added in the upcoming v0.2.0 release.

For examples of hint files that are built into the `kod` command itself, see the 
[hint files folder on GitHub](https://github.com/bilberrysoftware/kod/tree/main/hintfiles).

Note that the hints file used during `kod package` is always deployed within the package for
completeness, and so you don't have to have the exact, latest version of `kod` to perform a deployment.

## Known to work through an external hints file

HINTS FILE FEATURE COMING SOON!

The below helm charts have been reported to be used successfully. Where available publicly, we provide a 
link to the hints file that has been used:-

TODO support for hints files to be added in the upcoming v0.2.0 release

## Known to not work

The below are known to be fundamentally incompatible with kod:-

- None known yet

If the chart is not yet tested as working it's because we've identified, for example, a container reference
mechanism in a chart that we haven't added support for yet. This effectively means we plan on supporting those
chart in a future version of kod.

## Helm features not supported

We currently only use the below commands:-
- `helm upgrade --install` to install a helm chart via the `kod deploy` command

We plan on using the below helm features:-

- `helm repo add`, `helm repo update`, and `helm pull` - to save a helm chart to a .tgz file via the `kod package` command

## Helmfile features not supported

TODO support for helmfiles to be added in the upcoming v0.4.0 release

