# Istio and Kiali Helmfile E2E test

`run-istio-kiali-e2e.sh` exercises the pinned Istio 1.32.2 plus Kiali 2.36.1
Helmfile example offline against a MicroK8s/Zot test environment.

Required environment:

- `KOD_BIN`: path to the `kod` binary under test (or `kod` on `PATH`)
- `REGISTRY_URL`: local registry base URL, for example `https://registry.example.com:5000`
- `HELMFILE_PATH`: optional; defaults to `examples/istio-kiali/helmfile.yaml`
- `PULL_SECRET`: optional image pull secret name; defaults to `kod-zot-pull`
- `PROJECT`: optional registry project; defaults to `kod/containers`
- `EVIDENCE_DIR`: optional evidence directory; defaults to `./istio-kiali-evidence`
- `TIMEOUT_SECONDS`: optional pod readiness timeout; defaults to 300 seconds
- `CLEANUP`: defaults to `1`; set to `0` to keep the releases and namespaces for inspection
- `REQUIRE_ENV`: defaults to `0`; set to `1` to fail instead of skipping when tools, network,
  cluster or registry access are unavailable

The script requires `helm`, `helmfile` 1.0.0 or later, `skopeo` and `kubectl` on `PATH`, plus
an authenticated `skopeo login` to the target registry. It packages the example, deploys it with
`kod deploy --create-secret --cleanup`, verifies the six Helm releases, pod readiness, gateway
namespaces/selectors/service types, local registry image provenance, Kiali readiness and absence of Istio
`Gateway`/`VirtualService` resources, then removes the six releases and four test namespaces.
Helm's resource policy retains the 15 documented cluster-scoped Istio CRDs after `istio-base` is
uninstalled.

Example:

```sh
KOD_BIN=/path/to/kod \
REGISTRY_URL=https://registry.example.com:5000 \
PULL_SECRET=kod-zot-pull \
EVIDENCE_DIR=./istio-kiali-evidence \
integration-tests/istio-kiali/run-istio-kiali-e2e.sh
```

Without the required tools, network, cluster or registry login the script prints a `SKIP:` line and
exits zero. Set `REQUIRE_ENV=1` in CI where missing prerequisites must fail the job.
