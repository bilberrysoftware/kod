# Command Examples

Below we show some common use cases and command examples you may wish to use.

Also see our 
[Integration Tests folder on GitHub](https://github.com/bilberrysoftware/kod) 
for more suggestions. 

Note that we assume you have this variable defined in your environment for the target (install environment) container registry:-

```sh
export REGISTRY=https://myserver.com:8083
```

We further assume you have skopeo logged into this registry before running kod.

Generated archives use a `-<os>-<arch>` platform suffix (the examples below use `-linux-amd64`);
commands that accept `-o` append the suffix automatically if it is missing. On `package`, container
images using the `latest` tag are resolved to a verified non-latest alias tag for the same selected
manifest digest by default (a warning is printed). Pass `--no-resolve-latest-tag` to reject latest
tags instead, `--allow-latest-tag` to keep `latest` while resolving and using the digest where
supported, or combine `--resolve-latest-tag --allow-latest-tag` when only some images have aliases.

## Package a chart directly from an OCI registry (preferred)

```shell
kod package -r oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack
```

## Package a specific chart version

Use `--chart-version` (or `-v`) to pin the chart version from an OCI or HTTPS repository:

```shell
kod package -r oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack --chart-version 84.4.0
kod package -r https://charts.jetstack.io -c cert-manager -f chartfiles/cert-manager/values.yaml --chart-version v1.22.0
```

For a local chart folder or `.tgz` archive, `--chart-version` validates that the chart's `Chart.yaml` matches the requested version.

## Package a chart directly from a HTTPS URL

```sh
kod package -c https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz
```

## Packaging from a cloned Helm Chart repo

This example shows how to clone a Git repo containing a helm chart folder, and using that to create
a kod package. We use Bitnami's repository and their Redis chart as an example, as it's small.

```shell
git clone https://github.com/bitnami/charts.git
kod package -c charts/bitnami/redis
```

Note: The Bitnami chart container references will be incorrect - see the Broadcom release notes from Sep 2025 for the reason. 
Also read [our note on Bitnami charts](validated.md#a-note-on-bitnami-charts).

## Examples for known working charts

Below are the commands we use in QA and testing for kod for the well known charts.
Each chart below is covered by the offline container-detection regression baseline
in [methods](../devguide/methods.md#container-detection-regression-baseline), which records the
detection method(s) each chart exercises, its fixture version and its expected image set.

### kube-prometheus-stack

Note that we need a custom values file to make this work on more secure K8s environments. This is a known prometheus-node-exporter chart limitation.

```sh
kod package -r oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack -f chartfiles/kube-prometheus-stack/values.yaml
kod deploy  -p /tmp/kod-kube-prometheus-stack-84.4.0-linux-amd64.kodpkg -n monitoring -d kps -s zot --create-secret -r $REGISTRY
```

Note that the above does work, but there's a bug inside grafana-sc-dashboard container in the grafana pod which causes it to restart regularly:-

```txt
{"time": "2026-04-30T11:29:41.826831+00:00", "level": "WARNING", "msg": "Retrying (Retry(total=0, connect=10, read=5, redirect=None, status=None)) after connection broken by 'SSLError(SSLCertVerificationError(1, '[SSL: CERTIFICATE_VERIFY_FAILED] certificate verify failed: CA cert does not include key usage extension (_ssl.c:1081)'))': /api/v1/secrets?labelSelector=grafana_dashboard%3D1&limit=5"}
{"time": "2026-04-30T11:29:41.831788+00:00", "level": "ERROR", "msg": "MaxRetryError: HTTPSConnectionPool(host='10.152.183.1', port=443): Max retries exceeded with url: /api/v1/secrets?labelSelector=grafana_dashboard%3D1&limit=5 (Caused by SSLError(SSLCertVerificationError(1, '[SSL: CERTIFICATE_VERIFY_FAILED] certificate verify failed: CA cert does not include key usage extension (_ssl.c:1081)')))",
```

### Argo CD

```sh
kod package -r oci://ghcr.io/argoproj/argo-helm/argo-cd
kod deploy -p /tmp/kod-argo-cd-9.5.2-linux-amd64.kodpkg -n cd -d myargo -s zot --create-secret -r $REGISTRY
```

### cert-manager

Note that this chart requires a default values file in the packaging step to ensure it successfully installs due to
how that chart works without extra configuration. (The `-f` option, below)

```sh
kod package -r https://charts.jetstack.io -c cert-manager -f chartfiles/cert-manager/values.yaml
kod deploy -p /tmp/kod-cert-manager-v1.20.2-linux-amd64.kodpkg -n cert-manager -d mycm -s zot --create-secret -r $REGISTRY
```

### Postgres Standalone

Note: Not the Bitnami chart repo. Consider using the cloudnative-pg postgres operator rather than a standalone instance.

```sh
kod package -r https://raw.githubusercontent.com/hansehe/postgres-helm/master/helm/charts/postgres -c postgres
kod deploy -p /tmp/kod-postgres-0.1.0-linux-amd64.kodpkg -n pg -s zot --create-secret -d mypg -r $REGISTRY
``` 

### Postgres Operator

aka the cloudnative-pg operator chart.

```sh
kod package -c https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz
kod deploy -p /tmp/kod-cloudnative-pg-0.28.0-linux-amd64.kodpkg -s zot -d mycnpg -r $REGISTRY
```

### Prometheus

Consider using the full kube-prometheus-stack chart instead as that includes Grafana too.

Note that we need a custom values file to make this work on more secure K8s environments. This is a known prometheus-node-exporter chart limitation.

```sh
kod package -r oci://ghcr.io/prometheus-community/charts/prometheus -f chartfiles/prometheus/values.yaml
kod deploy -p /tmp/kod-prometheus-29.4.0-linux-amd64.kodpkg -n prometheus -d myprom -s zot --create-secret -r $REGISTRY
```

### Loki

The chart's default SimpleScalable values require object storage that is not available in a
vanilla offline cluster. Use the minimal single-binary filesystem example values file under
`chartfiles/loki/values.yaml` when packaging.

```sh
kod package -r https://grafana.github.io/helm-charts -c loki --chart-version 7.8.0 -f chartfiles/loki/values.yaml
kod deploy -p /tmp/kod-loki-7.8.0-linux-amd64.kodpkg -n logging -d myloki -s zot --create-secret -r $REGISTRY
```

Deployment was not verified in 0.3.0: the cached test package was missing the
`quay.io/minio/minio` and `quay.io/minio/mc` archives and contained `latest`-tagged test images,
so deployment validation rejected it. The packaging command above remains the tested packaging
example.

### Traefik

Traefik chart 43.4.0 derives its default image in templates when values are null. Pin the image with
`chartfiles/traefik/values.yaml` during packaging; `deployment.imagePullSecrets` is detected and written
to the generated deployment values file.

```sh
kod package -r https://traefik.github.io/charts -c traefik --chart-version 43.4.0 -f chartfiles/traefik/values.yaml
kod deploy -p /tmp/kod-traefik-43.4.0-linux-amd64.kodpkg -n ingress -d traefik -s kod-zot-pull -r $REGISTRY
```

Deploy-verified in 0.3.0 through Zot. Ensure the `kod-zot-pull` pull secret exists in the target
namespace (or use your own secret name). Without MetalLB on MicroK8s the Traefik LoadBalancer
Service keeps a pending external IP; the release still deploys.

### OT Redis Operator

The OT Redis Operator chart uses `redisOperator.imageName`, `imageTag`, `initContainerImageTag` and
`imagePullSecrets`. Kod detects both the operator and init-container image tags.

```sh
kod package -r https://ot-container-kit.github.io/helm-charts -c redis-operator --chart-version 0.28.1
kod deploy -p /tmp/kod-redis-operator-0.28.1-linux-amd64.kodpkg -n redis -d redis-operator -s kod-zot-pull -r $REGISTRY
```

Deploy-verified in 0.3.0 through Zot.

### Keycloakx

`codecentric/keycloakx` is a non-Bitnami, non-OLM chart. Chart 7.4.1 includes a numeric `dbchecker.image.tag`
which is handled safely. The chart requires a start command and database configuration; use the
minimal offline values file `chartfiles/keycloakx/values.yaml` (`kc.sh start --http-port=8080
--hostname-strict=false`, database vendor `dev-file`).

```sh
kod package -r https://codecentric.github.io/helm-charts -c keycloakx --chart-version 7.4.1 -f chartfiles/keycloakx/values.yaml
kod deploy -p /tmp/kod-keycloakx-7.4.1-linux-amd64.kodpkg -n keycloak -d keycloakx -s kod-zot-pull -r $REGISTRY -f chartfiles/keycloakx/values.yaml
```

Deploy-verified in 0.3.0 through Zot with the values file passed at deploy time; the same file is
preserved when supplied during packaging.

### ECK Operator

ECK operator 3.6.0 packages the operator image automatically. Use `chartfiles/eck-operator/values.yaml`
(a commented values file) to declare the installed Elasticsearch image for packaging without changing
the chart defaults.

```sh
kod package -r https://helm.elastic.co -c eck-operator --chart-version 3.6.0 -f chartfiles/eck-operator/values.yaml
kod deploy -p /tmp/kod-eck-operator-3.6.0-linux-amd64.kodpkg -n eck-operator -d eck-operator -s kod-zot-pull -r $REGISTRY
```

Deploy-verified in 0.3.0 through Zot.

### OPA Gatekeeper

Gatekeeper chart 3.22.2 uses `image.repository` with `image.release` for the primary image tag; this
is detected and mapped to the `release` tag path. Packaging is verified. Deployment was not verified
in 0.3.0: the chart's `image.pullSecrets` and hook `pullSecrets` paths are not auto-detected by hints,
so a deploy-time values file must set them; even with them set, the post-install namespace-label
hook's webhook-probe init container did not complete in MicroK8s testing.

```sh
kod package -r https://open-policy-agent.github.io/gatekeeper/charts -c gatekeeper --chart-version 3.22.2
```

### NiFiKop operator

```sh
kod package -r oci://ghcr.io/konpyutaika/helm-charts/nifikop --chart-version 1.18.0
kod deploy -p /tmp/kod-nifikop-1.18.0-linux-amd64.kodpkg -n nifikop -d nifikop -s kod-zot-pull -r $REGISTRY
```

Deploy-verified in 0.3.0 through Zot.

## Helmfile examples

### Helmfile website Getting Started example (Prometheus and Grafana)

The [Helmfile Getting Started](https://helmfile.readthedocs.io/en/latest/#getting-started)
example installs Prometheus and Grafana into separate namespaces with their own
release values. The full Helmfile is shown in
[Helmfile support: Helmfile website Getting Started example](../helmfile.md#helmfile-website-getting-started-example).

```sh
kod package -c ./helmfile.yaml
kod deploy -p /tmp/kod-my-helmfile-<version>-linux-amd64.kodpkg \
  -r $REGISTRY -s kod-zot-pull --create-secret --cleanup
```

See [Helmfile support](../helmfile.md) for packaging prerequisites, release
ordering, overrides and populate/deploy-only workflows.

### Istio and Kiali Helmfile example

`examples/istio-kiali/helmfile.yaml` packages Istio 1.32.2 (`base`, `istiod` and
three `gateway` releases) plus Kiali 2.36.1 as one offline Helmfile package. The
egress gateway uses a `ClusterIP` service; the administrative and application
ingress gateways use `LoadBalancer` services and distinct selector labels, all
configured through per-release values files under `chartfiles/istio/`. Kiali is
deployed in `istio-system` for readiness only, with no Istio `Gateway` or
`VirtualService` exposure.

```sh
helm repo add istio https://blob.istio.io/istio-release/charts
helm repo add kiali https://kiali.org/helm-charts
kod package -c examples/istio-kiali/helmfile.yaml
kod deploy -p /tmp/kod-istio-kiali-<version>-linux-amd64.kodpkg \
  -r $REGISTRY -s kod-zot-pull --create-secret --cleanup
```

Deploy-verified in 0.4.0 on MicroK8s/Zot with `helmfile` 1.10.0: all six
releases deployed in order, all pods were Ready, gateway labels and service
types matched, and the istiod, gateway and Kiali pod images came from the local
Zot registry. The ingress `LoadBalancer` services remain pending an external IP
on MicroK8s without MetalLB. See [`examples/istio-kiali/README.md`](https://github.com/bilberrysoftware/kod/blob/main/examples/istio-kiali/README.md)
for the layout and cleanup notes. See [Namespace configuration](#namespace-configuration) and [kod destroy](#kod-destroy) for namespace labels, ownership metadata and teardown.

## Namespace configuration

`kod-namespaces.yaml` is an opt-in namespace configuration file for chart and
Helmfile packages. Generate one in the current directory (refusing to overwrite
an existing file):

```sh
kod generate namespaces -n myapp --istio
```

With no `-n` options, `kod generate namespaces` writes a commented example entry
below `format: kod-namespaces`, `formatVersion: "1"` and `namespaces:`. Repeat
`-n/--namespace` to pre-fill entries in argument order; `--istio` adds the
Istio injection label `istio-injection: enabled` to each pre-filled entry (the
Istio injection pattern, useful for application namespaces). The checked-in
[`examples/kod-namespaces.yaml`](https://github.com/bilberrysoftware/kod/blob/main/examples/kod-namespaces.yaml)
shows the same `myapp` entry:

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

Each entry requires a valid Kubernetes namespace name and optional string
`labels` and `annotations` maps. Validation rejects duplicate names, unknown
fields, non-string values and reserved ownership keys. Reserved labels are
`app.kubernetes.io/managed-by`, `app.kubernetes.io/name` and
`app.kubernetes.io/instance`; annotation keys under
`kod.bilberrysoftware.com/` are reserved.

Validate the file and embed its original bytes unchanged with `--namespaces`:

```sh
kod package -c examples/istio-kiali/helmfile.yaml --namespaces kod-namespaces.yaml
```

`kod package --namespaces` works for chart packages, Helmfile packages, `.kodoci`
wrappers and populated `.kodapp` archives. At deploy time, Kod processes entries
in file order after unpacking and validating the package, and before container
copying and Helm/Helmfile execution (and before Helmfile hooks). Missing
namespaces are created with `kubectl` and receive the user's labels and
annotations followed by Kod ownership metadata:

- labels `app.kubernetes.io/managed-by: kod`,
    `app.kubernetes.io/name: <package name>` and
    `app.kubernetes.io/instance: <deployment identity>`;
- annotation `kod.bilberrysoftware.com/package-version: <package version>`.

Deployment identity is `-d/--deployment` for chart packages and the package name
for Helmfile packages. Existing namespaces are left completely unchanged: no
labels, annotations or ownership metadata are added. `--no-install` and
`kod populate` never create or change cluster namespaces.

Namespaces created only by Helmfile's `createNamespace: true` are not Kod-owned
and are left behind by `kod destroy`. To have release namespaces created, owned
and removed by Kod, list them in `kod-namespaces.yaml` as well (for example with
empty `labels: {}` and `annotations: {}`). Do not add the `istio-injection` label
to Istio control-plane or gateway namespaces unless your own installation
requires it.

## kod destroy

`kod destroy` accepts `.kodpkg`, `.kodoci` and `.kodapp` deployment inputs. It
removes releases first and then deletes only namespaces carrying the full Kod
ownership labels for that package and deployment identity.

For a chart package, supply the release name and namespace used at deploy:

```sh
kod destroy -p /tmp/kod-demo-1.0.0-linux-amd64.kodpkg -d demo -n mynamespace
```

For a Helmfile package, release names and namespaces come from the preserved
Helmfile; `-d` and explicit `-n` are rejected, and `-f/--values` passes the same
Helmfile state-values override files used at deploy:

```sh
kod destroy -p /tmp/kod-istio-kiali-<version>-linux-amd64.kodpkg
kod destroy -p /tmp/kod-my-helmfile-<version>-linux-amd64.kodpkg -f state-values.yaml
```

Release removal runs first: chart packages use `helm uninstall` (a missing
release is treated as already removed), while Helmfile packages rebuild the
offline state and run `helmfile destroy --file <state> --skip-deps --skip-refresh`
with the preserved reverse release order and hooks. If release removal fails,
Kod aborts before deleting any namespace. It then lists namespaces matching
`app.kubernetes.io/managed-by=kod`, `app.kubernetes.io/name=<package>` and
`app.kubernetes.io/instance=<deployment identity>` and deletes only those
matches. It never falls back to the current `kod-namespaces.yaml` list, so
pre-existing, unlabelled or partially labelled namespaces are preserved. A
namespace deletion failure returns a non-zero status.

## Populate and deploy-only workflow (`.kodapp`)

```sh
# Populate operator: copy images to the target registry and write a portable .kodapp
# The generated filename receives the package platform suffix, e.g. cloudnative-pg-linux-amd64.kodapp
kod populate -p /tmp/kod-cloudnative-pg-0.28.0-linux-amd64.kodpkg -r https://myregistry.local:8080 -o ./cloudnative-pg.kodapp

# Deploy-only operator: no registry write credentials needed (use the generated platform-suffixed name)
kod deploy -p ./cloudnative-pg-linux-amd64.kodapp -n mynamespace -d mycnpg -s myregcred --create-secret
```

See [Populate and deploy roles](../devguide/kodapp.md) for the `.kodapp` schema, input precedence and auth assumptions.

### Helm authentication and OCI chart project

Helm fetching in `kod package` uses the external Helm CLI and never prompts for or records
credentials. For private HTTPS chart repositories or OCI registries, preconfigure Helm credentials
before packaging (`helm repo add <name> <url> --username <user> --password <token>`, a Helm
repository credentials file, or `helm registry login <host>`). Kod fails fast with guidance when
Helm reports an authentication/authorisation failure and never puts credentials in URLs or command
lines. `kod populate --helm-project PATH` (default `kod/charts`) chooses the registry project for
stored OCI chart artefacts; `kod deploy --helm-project PATH` validates an explicit value against
the `.kodapp` metadata.

Use `kod package --helm4` / `kod deploy --helm4` / `kod populate --helm4` to opt in to a separate
Helm v4 executable (`KOD_HELM4_BIN` or `helm4` on `PATH`) for chart operations. Helm 3 remains the
default and is never silently replaced; `--helm4` fails clearly when a Helm v4 executable is not
available. `kod deploy --wait` passes `--wait` to `helm upgrade --install` for chart packages and to
`helmfile sync --wait` for Helmfile packages, with progress messages; the default remains non-wait.

## OCI wrapper examples (.kodoci)


The optional OCI wrapper is local-first: create it, inspect it, move it through an air gap, then push or pull explicitly. Use `kod oci pack --arch <arch>` for existing archives whose architecture cannot be inferred.

```sh
# Package with the default OCI wrapper (.kodoci when ORAS v1.5.0+ is available)
kod package -c ./charts/demo
# Explicit legacy .kodpkg-only output, or fail when OCI wrapper tooling is unavailable
kod package -c ./charts/demo --oci=false
kod package -c ./charts/demo --no-docker-fallback

# Wrap an existing .kodpkg locally (output receives -<os>-<arch> before the extension)
kod oci pack -p /tmp/kod-demo-1.0.0-linux-amd64.kodpkg --arch amd64

# Validate, inspect and unpack locally for security inspection
kod oci inspect -p /tmp/kod-demo-1.0.0-linux-amd64.kodoci
kod oci inspect -p /tmp/kod-demo-1.0.0-linux-amd64.kodoci --json
kod oci unpack -p /tmp/kod-demo-1.0.0-linux-amd64.kodoci -o ./inspected
tar -tJf ./inspected/kod-demo-1.0.0-linux-amd64.kodpkg

# deploy and unpack auto-detect .kodoci wrappers directly
kod unpack -p /tmp/kod-demo-1.0.0-linux-amd64.kodoci
kod deploy -p /tmp/kod-demo-1.0.0-linux-amd64.kodoci -n default -d demo -s zot -r https://registry.example.com:5000

# Push after inspection (ORAS CLI v1.5.0+ required)
kod oci push -p /tmp/kod-demo-1.0.0-linux-amd64.kodoci registry.example.com/kod/demo:1.0.0
kod oci push -p /tmp/kod-demo-1.0.0-linux-amd64.kodoci --plain-http 127.0.0.1:5000/kod/demo:1.0.0

# Pull by tag or digest; default file is kod-<name>-<version>-<os>-<arch>.kodoci
kod oci pull registry.example.com/kod/demo:1.0.0
# -o base paths also receive -<os>-<arch>, producing ./demo-linux-amd64.kodoci
kod oci pull registry.example.com/kod/demo@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef -o ./demo.kodoci
```

Target OCI chart storage, `.kodinfo` OCI artefacts and package fallback details are documented in
[OCI artefact targets](oci-artefacts.md) and [`kodinfo` files](kodinfo.md).

## Hiding internal registry hostnames when packaging

Use the repeatable `-H` / `--hide-registries` regex option to remove an internal
mirror hostname from packaged container references and archive paths, so an image
such as `myinternalregistry.local/docker.io/MYNAME:TAG` is packaged as
`docker.io/MYNAME:TAG`. Patterns are anchored regexes; repeat the flag for
multiple patterns, or use `.*` to hide all matched registries. Repository, tag
and digest values are preserved, including when the registry name appears as a
separate tag value.

```sh
kod package -c ./charts/redis -H 'myinternalregistry.local'
kod package -c ./charts/redis -H 'internal1.local' -H 'internal2.local'
kod package -c ./charts/redis --hide-registries '.*'
```

## Your Example Here!

Writing documentation and examples is a great way to get involved in Open Source Software development! It's how I got
started - writing documentation for the Tomcat Java web server project.

Please visit our
[Issues page](https://github.com/bilberrysoftware/kod/issues)
and log an issue saying what you want to work on, and we'll help you contribute an example!
