# Istio and Kiali Helmfile example

Pinned Istio 1.32.2 plus Kiali 2.36.1 Helmfile for offline packaging and
deployment with Kod 0.4.0. The Helmfile uses the official Istio
(`https://blob.istio.io/istio-release/charts`) and Kiali
(`https://kiali.org/helm-charts`) chart repositories.

## Release layout

The six releases are listed in deployment order:

| Order | Release | Namespace | Chart version | Service / purpose |
|-------|---------|-----------|---------------|-------------------|
| 1 | `istio-base` | `istio-system` | `base` 1.32.2 | Installs the Istio CRDs |
| 2 | `istiod` | `istio-system` | `istiod` 1.32.2 | Control plane and gateway injector |
| 3 | `istio-egress-gateway` | `istio-egress-gateway-system` | `gateway` 1.32.2 | Egress gateway, `ClusterIP` |
| 4 | `istio-admin-ingress-gateway` | `istio-admin-ingress-gateway-system` | `gateway` 1.32.2 | Administrative ingress gateway, `LoadBalancer` |
| 5 | `istio-app-ingress-gateway` | `istio-app-ingress-gateway-system` | `gateway` 1.32.2 | Application ingress gateway, `LoadBalancer` |
| 6 | `kiali` | `istio-system` | `kiali-server` 2.36.1 | Kiali readiness only |

Each gateway release uses its own values file under `chartfiles/istio/` with a
distinct selector/label pair (`istio-egress-gateway`/`egressgateway`,
`istio-admin-ingress-gateway`/`admin-ingressgateway` and
`istio-app-ingress-gateway`/`app-ingressgateway`). The values files also
explicitly pin the Istio `docker.io/istio` hub/tag and `proxyv2` image so image
discovery and offline packaging are reproducible.

## Package and deploy

```sh
helm repo add istio https://blob.istio.io/istio-release/charts
helm repo add kiali https://kiali.org/helm-charts

kod generate namespaces -n myapp --istio
kod package -c examples/istio-kiali/helmfile.yaml --namespaces kod-namespaces.yaml
kod deploy -p /tmp/kod-istio-kiali-<version>-linux-amd64.kodpkg \
  -r "$REGISTRY" -s kod-zot-pull --create-secret --cleanup
kod destroy -p /tmp/kod-istio-kiali-<version>-linux-amd64.kodpkg
```

For the verified example at package version `f3d81914d2db`, the package was
created at `/tmp/kod-istio-kiali-f3d81914d2db-linux-amd64.kodpkg`. The package
contains four packaged charts, six releases, and these three archived images:

- `docker.io/istio/pilot:1.32.2`
- `docker.io/istio/proxyv2:1.32.2`
- `quay.io/kiali/kiali:v2.36.1`

Offline deployment needs `helmfile` 1.0.0 or later on `PATH`, a local registry
such as Zot, and a `skopeo login` to that registry. `kod deploy` requires `-s`
for the image pull secret and `--create-secret` to create it in the Helmfile
namespaces. Release names and namespaces are fixed by the Helmfile; `-n` and
`-d` are rejected for Helmfile packages. The checked-in
[`examples/kod-namespaces.yaml`](../kod-namespaces.yaml) shows the `myapp`
namespace with the `istio-injection: enabled` label; add entries for the Istio
release namespaces if you want Kod to create and own them so `kod destroy`
removes them too. `kod destroy` removes the Helmfile releases and only
namespaces carrying the package ownership labels; pre-existing namespaces are
never modified or deleted.

## Verification and limitations

Verified on the MicroK8s/Zot test VM (MicroK8s 1.35.6, Helm 3.20.0, Helmfile
1.10.0): all six Helm releases reached `deployed`, the istiod, three gateway and
Kiali pods were `1/1 Running`, gateway selector labels and service types matched
the table above, and all pod images came from the local Zot registry. The
istiod injector was configured with the local `proxyv2` image and all three
gateway pods were injected and running. No Istio `Gateway` or `VirtualService`
resources were created; Kiali was deployed for readiness only.

- The administrative and application ingress `LoadBalancer` services remain
  `<pending>` for an external IP on MicroK8s without MetalLB; this does not
  prevent deployment or pod readiness.
- Kiali exposure through an Istio `Gateway`/`VirtualService` is outside this
  example.
- Teardown removes the six releases and any Kod-owned namespaces; Helm's resource
  policy retains the 15 cluster-scoped Istio CRDs installed by `istio-base`.
