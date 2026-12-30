# Container detection baseline fixtures

All fixtures under `internal/testdata/` are original, hand-written synthetic test data
authored by the Kod project. They contain no vendored upstream Helm chart files, licence
headers or copied upstream values. The same applies to the smaller fixtures under
`internal/testdata/charts/`.

The `baseline/` fixtures represent the conventions of chart families Kod supports using
small synthetic `Chart.yaml` and `values.yaml` trees. They are consumed by
`internal/imagesearch_baseline_test.go`, which asserts the container image sets and hints
detected by the routines in `internal/imagesearch.go` without network access.

| Fixture | Synthetic version | Conventions exercised |
|---------|-------------------|-----------------------|
| `kube-prometheus-stack` | 84.4.0 | Option 2 component `*.image` blocks at root and in subcharts; global and subchart `imagePullSecrets` hints |
| `argo-cd` | 9.5.2 | Option 2 `global.image`, component `image` blocks and `redis-ha` subchart images |
| `cert-manager` | v1.22.0 | Option 3 `imageRegistry` + `imageNamespace` with component `image.name` blocks and a `vault-issuer` subchart |
| `prometheus` | 29.4.0 | Option 2 root images, wildcard subchart dependencies, blank `registry` with registry in `repository`, and flattened pull-secret hints |
| `cloudnative-pg` | 0.28.0 | Option 1/2 root `image.repository` with appVersion default tag and a dependency alias with wildcard version resolution |
| `eck-operator` | 3.6.0 | Option 1/2 `image.repository` with `tag: null` defaulting to appVersion |
| `loki` | 7.8.0 | Option 2 component images with `global.imageRegistry: null`, aliased subcharts and a `latest` test image |
| `postgres` | 0.1.1 | Option 1/2 root image with an explicit tag |
| `nifikop` | 1.18.0 | Option 1/2 root image and nested `image.imagePullSecrets` map hint |

## Real-chart integration coverage

`internal/imagesearch_realcharts_integration_test.go` is an opt-in integration test that
downloads pinned upstream chart archives into temporary directories, verifies their
SHA-256 checksums and runs the same detection baseline against the real `Chart.yaml` and
`values.yaml` data. It is excluded from the hermetic PR suite and skips cleanly when Helm
or network access is unavailable. Downloaded archives are never written into the repository.

```sh
go test -tags=integration -count=1 ./internal -run TestRealChartContainerDetectionBaselineIntegration -v
```

The pinned chart URLs, versions and checksums live in the integration test source. When a
validated chart version changes, update that table and the synthetic fixture/expectations
together with this README and `docs/docs/reference/validated.md`.
