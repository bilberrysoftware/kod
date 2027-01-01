# Quick start

This tutorial shows you how to package the CloudNativePG (CloudNative Postgres operator) chart for offline use.

## Prerequisites

- A Linux or Mac to run kod on
- For all operations:-
    - You have [Installed kod](install.md)
    - You have [skopeo installed](https://github.com/containers/skopeo/blob/main/install.md)
    - You have [ORAS CLI v1.5.0 or later installed](https://oras.land/docs/installation) and available on `PATH`; this is needed for the default `.kodoci` OCI wrapper output and OCI registry/artefact operations, not for `.kodpkg`-only output (`--oci=false` or warned fallback) or `.kodapp`-only workflows
    - You have [helm installed](https://helm.sh/docs/intro/install/)
    - For Helmfile packages, you have [helmfile](https://helmfile.readthedocs.io/en/latest/#installation) 1.0.0 or later installed on `PATH`
    - For namespace configuration and teardown, you have `kubectl` available with a working kubeconfig
- For building the package via `kod package`:-
    - Public internet connection so you can reach the helm chart and container images; OR
    - The internal private repository helm chart URL or cloned chart folder, and a private copy of the container images, with their location specified via a helm values file.
- For deploying the package via `kod deploy`:-
    - Private container repository setup for HTTPS use, with you logged into skopeo
    - Private Kubernetes cluster setup and logged in with a working kubeconfig file (~/.kube/config or KUBECONFIG set)

If you need to prepare these tools for an offline site, `kod package-tools` builds
a single archive containing the required CLIs and licences; see the
[Offline tools bundle](tools.md) guide.

For an offline Zot registry package on Ubuntu amd64, see the
[Offline Zot registry package](zot-package.md) guide.

For interactive command and flag completion, see the
[Shell completion](reference/completion.md) guide.

For automation with preconfigured credentials and no prompts, see the
[Non-interactive CI mode](reference/ci-mode.md) guide.

For a reviewable list of the mutating commands Kod would run, see the
[Output mutating commands only](reference/output-commands.md) guide.

## Creating a package from a single helm chart

Now let's quickly package the CloudNativePG (CloudNative Postgres operator) chart and move this to a private registry.

```shell
wget https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz
tar xzf cloudnative-pg-0.28.0.tgz
kod package -c ./cloudnative-pg
```

Online fetching of Helm charts from `oci://` URLs, or `https://something/chart.tgz` HTTPS URLs,
has been supported since v0.2.0.

## Copy the package to the target environment

You can copy the resultant `kod-cloudnative-pg-VERSION-linux-amd64.kodpkg` file (a `.tar.xz` file; generated archives include a `-<os>-<arch>` suffix) to your target system. This is where
you can perform any additional security scanning you need to. If you need to unpack the contents to inspect
it, then use the unpack command (optional):-

```shell
kod unpack -p /tmp/kod-cloudnative-pg-VERSION-linux-amd64.kodpkg
```

In our testing we used version 0.28.0.

## Optional: separating registry population from deployment

If the person or system deploying to Kubernetes should not have registry write credentials,
first populate the images into the registry and create a `.kodapp` archive:

```shell
kod populate -p /tmp/kod-cloudnative-pg-0.28.0-linux-amd64.kodpkg -r https://myregistry.local:8080 -o ./cloudnative-pg.kodapp
# Writes cloudnative-pg-linux-amd64.kodapp
```

Then pass the `.kodapp` to the deploy-only environment and run:

```shell
kod deploy -p ./cloudnative-pg-linux-amd64.kodapp -n mynamespace -d mycnpg -s myregcred --create-secret
```

See [Populate and deploy roles](devguide/kodapp.md) for the schema and auth assumptions. The
single-command `.kodpkg` deploy below remains fully supported.

## Deploying the package with helm

Now install the package. This copies the containers to your container registry, and the helm chart to your
OCI Artifact repository (if available), before performing a `helm upgrade --install` on the chart using
any additional deployment specific values files that you have:-

```shell
kod deploy -p /tmp/kod-cloudnative-pg-0.28.0-linux-amd64.kodpkg -n mynamespace -r https://myregistry.local:8080/ -d mycnpg -s myregcred --create-secret
```

Where the -r URL is your local container registry in your target environment, and kubectl (and thus helm)
has a valid kubeconfig file set and your are logged into the target cluster and the target registry.

Note that the above will create the namespace and registry credential for you (based on your skopeo login status). You can modify this command if your regcred already exists.

Your pod will successfully start now against your internal container registry. To prove this:-

```shell
kubectl get pod -oyaml |grep "mage:"
```

You should see this output, or similar for your container registry:-

```console
image: myregistry.local:8080/kod/containers/ghcr.io/cloudnative-pg/cloudnative-pg:1.29.0
```

And to see the contents running:-
```shell
kubectl get all 
```

You will see everything is running successfully:-

```console
NAME                                       READY   STATUS    RESTARTS   AGE
pod/mycnpg-cloudnative-pg-6d5bdf84-g6lbn   1/1     Running   0          11m

NAME                           TYPE        CLUSTER-IP       EXTERNAL-IP   PORT(S)   AGE
service/cnpg-webhook-service   ClusterIP   REDACTED         <none>        443/TCP   20m
service/kubernetes             ClusterIP   REDACTED         <none>        443/TCP   139d

NAME                                    READY   UP-TO-DATE   AVAILABLE   AGE
deployment.apps/mycnpg-cloudnative-pg   1/1     1            1           20m

NAME                                              DESIRED   CURRENT   READY   AGE
replicaset.apps/mycnpg-cloudnative-pg-6d5bdf84    1         1         1       11m
```

For all command line flags, execute `kod deploy --help`

## Optional OCI wrapper for registries and air-gap inspection

Kod also wraps the `.kodpkg` in a portable `.kodoci` file: an uncompressed tar archive of an OCI image layout containing the exact `.kodpkg` bytes, an OCI 1.1 manifest with an explicit `artifactType`, and metadata annotations including architecture. `.kodpkg` remains the canonical format; `.kodoci` is produced by default beside it when the external [ORAS CLI](https://oras.land/) v1.5.0 or later is on your PATH. If ORAS is unavailable, Kod warns and falls back to legacy `.kodpkg`-only output unless `--no-docker-fallback` is set; use `--oci=false` for explicit legacy output. See [OCI artefact targets](reference/oci-artefacts.md).

```shell
# Create both .kodpkg and .kodoci locally by default (no network access)
kod package -c ./cloudnative-pg
# Explicit legacy .kodpkg-only output (no wrapper)
kod package -c ./cloudnative-pg --oci=false

# Validate and inspect locally before pushing or transferring
kod oci inspect -p /tmp/kod-cloudnative-pg-0.28.0-linux-amd64.kodoci
kod oci inspect -p /tmp/kod-cloudnative-pg-0.28.0-linux-amd64.kodoci --json
kod oci unpack -p /tmp/kod-cloudnative-pg-0.28.0-linux-amd64.kodoci -o ./inspected
sha256sum /tmp/kod-cloudnative-pg-0.28.0-linux-amd64.kodpkg ./inspected/kod-cloudnative-pg-0.28.0-linux-amd64.kodpkg
tar -tJf ./inspected/kod-cloudnative-pg-0.28.0-linux-amd64.kodpkg

# Log in with ORAS (or pass --registry-config), then push after inspection
oras login registry.example.com
kod oci push -p /tmp/kod-cloudnative-pg-0.28.0-linux-amd64.kodoci registry.example.com/kod/cloudnative-pg:0.28.0

# Pull elsewhere (tag or digest), with no implicit unpack or deploy
kod oci pull registry.example.com/kod/cloudnative-pg:0.28.0 -o ./pulled-linux-amd64.kodoci
# Writes pulled-<os>-<arch>.kodoci
kod oci unpack -p ./pulled-linux-amd64.kodoci -o ./deploy-src
kod deploy -p ./deploy-src/kod-cloudnative-pg-0.28.0-linux-amd64.kodpkg -n mynamespace -r https://myregistry.local:8080/ -d mycnpg -s myregcred --create-secret

# Deploy and unpack also accept the .kodoci wrapper directly
kod deploy -p /tmp/kod-cloudnative-pg-0.28.0-linux-amd64.kodoci -n mynamespace -r https://myregistry.local:8080/ -d mycnpg -s myregcred --create-secret
kod unpack -p /tmp/kod-cloudnative-pg-0.28.0-linux-amd64.kodoci
```

For an insecure local registry use `--plain-http` (or `--insecure` to skip TLS verification). Credentials must come from ORAS login or `--registry-config`; do not put credentials in registry references. To wrap an existing `.kodpkg` without repackaging, use `kod oci pack -p /tmp/kod-cloudnative-pg-0.28.0-linux-amd64.kodpkg --arch amd64`.

## Next steps

You can now:-

- Package and deploy multiple Helm charts across namespaces with [helmfile support](helmfile.md)
- Configure namespaces, Istio injection labels and teardown with [namespace configuration](reference/examples.md#namespace-configuration)
- Review [kod destroy](reference/examples.md#kod-destroy) for release and namespace teardown
- Read other [Command Examples](reference/examples.md)
