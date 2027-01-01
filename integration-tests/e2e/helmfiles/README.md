# Vendored Helmfile examples

These trees are copied unmodified from maintained public examples used by the
Kod S07 end-of-sprint E2E sequence.

- `helmfile-official/` — selected examples and integration fixtures from
  [helmfile/helmfile](https://github.com/helmfile/helmfile), MIT licence,
  commit `1d6ac9c481f457d89ee73e4bff94b8343dad1978`. Only local-chart fixtures
  accepted by Kod are included; remote and rejected cases are not vendored.
- `community-ops/` — home-lab Kubernetes Argo CD Helmfile from
  [zufardhiyaulhaq/community-ops](https://github.com/zufardhiyaulhaq/community-ops),
  Apache-2.0 licence, maintained example at 2027-01-01.
- `getting-started/` — the minimal Prometheus and Grafana example from the
  Helmfile Getting Started documentation, kept as the same Helmfile shown in
  `docs/docs/helmfile.md`.

These files are test fixtures only. Chart and image downloads still require
network access during `kod package`; deployment uses the offline `.kodapp`.
