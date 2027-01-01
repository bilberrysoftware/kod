# Testing and CI

Kod has a hermetic default test suite for pull-request CI and an opt-in
integration suite for tests that need external binaries, local registries or
clusters. See the coverage matrix below and the [integration-tag audit](#integration-tag-audit).

## Local commands

```sh
# Hermetic PR suite (no external systems, binaries or registry access)
gofmt -l .
go vet ./...
go test -count=1 ./...

# Integration suite (includes //go:build integration Go tests and @integration Godog scenarios)
go test -tags=integration -count=1 ./...

# Only the integration-tagged Godog scenarios (with an ORAS-capable PATH; scenarios skip cleanly if ORAS is absent)
go test -tags=integration -count=1 -run TestFeatures -v .

# Real upstream chart detection baseline (downloads pinned archives to temporary directories, verifies SHA-256 checksums, skips when Helm/network is unavailable)
go test -tags=integration -count=1 ./internal -run TestRealChartContainerDetectionBaselineIntegration -v
```

Tests that need external tools skip cleanly when their required binary or fixture
is unavailable. The Zot/MicroK8s `.kodoci` harness remains opt-in via
`integration-tests/kodoci/README.md` and its scripts; it is not part of ordinary
`go test ./...` runs. The Istio/Kiali MicroK8s/Zot harness is likewise opt-in via
`integration-tests/istio-kiali/README.md` and skips cleanly when its tools, network,
cluster or registry are unavailable. The GitHub Actions PR job runs only the hermetic commands
above; pushes to `main` also run the hermetic suite and upload a short-retention
diagnostic build artefact. Release preparation is the manual `draft-release`
workflow on `main`, which creates a draft release and never publishes it;
publication triggers the website refresh. See the [Release process](release.md).

## Integration-tag audit

| Test/feature | External dependency | Tagging |
|--------------|---------------------|---------|
| `internal/oci_integration_test.go` `TestPackOCIFromKodpkgWithORAS` | ORAS CLI | `//go:build integration` |
| `internal/oci_registry_integration_test.go` `TestOCIPushPullZotRoundTrip` / `startTestZot` | ORAS CLI and Zot binary | `//go:build integration` |
| `internal/imagesearch_realcharts_integration_test.go` `TestRealChartContainerDetectionBaselineIntegration` | Helm CLI and network access to pinned chart archives (skips if unavailable) | `//go:build integration` |
| `internal/realcharts_istio_kiali_integration_test.go` `TestIstioKialiRealChartContainerDetectionIntegration` | Helm CLI and network access to pinned Istio/Kiali chart archives (skips if unavailable) | `//go:build integration` |
| `cmd/namespaces_integration_test.go` `TestKodociWrapperPreservesNamespacesFile` | ORAS CLI (skips if unavailable) | `//go:build integration` |
| `cmd/package_input_integration_test.go` `TestResolveKodpkgInputValidKodoci` | ORAS CLI | `//go:build integration` |
| `cmd/populate_deploy_integration_test.go` `TestPopulateFromKodociInput`, `TestDeployKodociAutoDetectStillWorks` | ORAS CLI (with fake skopeo/helm/kubectl) | `//go:build integration` |
| `features/integration.feature` | ORAS CLI | `@integration` (excluded from default Godog run) |
| `features/workflows.feature`, `features/containers.feature` | None (repository fixtures/fake scripts) | Hermetic, run by default |

All other Go tests use repository fixtures, generated temp files or fake command
scripts in `PATH`; they do not download binaries, contact registries or require a
cluster.

## Coverage matrix

| Command / feature | Primary hermetic coverage | Integration coverage (optional) |
|-------------------|---------------------------|---------------------------------|
| `package` local/remote chart input, validation, flags | `cmd/validation_test.go`, `cmd/package_test.go`, `cmd/package_version_test.go`, `cmd/package_metadata_test.go`, `cmd/platform_test.go`, `cmd/latesttag_test.go` | `kod package --oci` needs ORAS; covered by wrapper integration tests |
| Helmfile CLI preflight | `internal/helmfile_test.go` (`TestCheckHelmfileVersionMissing`, `TestCheckHelmfileVersionSupported`, `TestCheckHelmfileVersionUnsupported`, `TestCheckHelmfileVersionCommandFailure`, `TestCheckHelmfileVersionMalformed`, `TestParseHelmfileVersion`) | — |
| Chart processing, subcharts, hints, image detection | `internal/chartpackaging_test.go`, `internal/subcharts_test.go`, `internal/hints_test.go`, `internal/hintsync_test.go`, `internal/imagesearch_baseline_test.go`, `internal/imagesearch_g2_test.go`, `internal/istio_detection_test.go`, `internal/legacy_values_detection_test.go`, `internal/chart_specific_detection_test.go`, `internal/commentedvalues_test.go`, `internal/customhints_test.go`, `internal/globalhints_test.go`, `cmd/hintvalues_scalar_test.go`, `cmd/helmfile_releasevalues_test.go`, `features/workflows.feature` | `TestRealChartContainerDetectionBaselineIntegration` and `TestIstioKialiRealChartContainerDetectionIntegration` (pinned real chart archives, opt-in and skipped when unavailable) |
| `package` latest/digest/version policies | `internal/imageversion_test.go`, `internal/containerdigest_test.go`, `internal/containerimages_test.go`, `cmd/latesttag_test.go`, `cmd/digestconflict_test.go`, `features/workflows.feature` | — |
| Image digest resolution, archive/target verification, skipped unsupported images and workload scheduling constraints | `internal/digestintegrity_test.go`, `internal/scheduling_test.go`, `cmd/digest_verification_test.go`, `cmd/digestconflict_test.go` | Real skopeo/Zot integration via the VM chart verification run |
| Platform/arch selection and archive naming | `internal/platform_test.go`, `cmd/platform_test.go`, `cmd/populate_deploy_test.go`, `cmd/oci_test.go`, `features/workflows.feature` | — |
| `oci pack` | `cmd/validation_test.go`, `cmd/oci_test.go`, `internal/oci_test.go` (`TestPackOCIFromKodpkgRequiresOras`, `TestPackOCIFromKodpkgValidatesInputBeforeORAS`) | `TestPackOCIFromKodpkgWithORAS`, `features/integration.feature` |
| `oci unpack` / `oci inspect` | `internal/oci_test.go`, `internal/oci_registry_test.go`, `cmd/validation_test.go`, `cmd/oci_test.go`, `features/workflows.feature` | — |
| `oci push` / `oci pull` validation and args | `internal/oci_registry_test.go` (`TestValidateRegistryReference`, `TestOCIRegistryArgumentConstruction`, `TestValidateOCIKodociSummary`, `TestPushRejectsTamperedBeforeOras`, `TestPushRejectsTrailingDataBeforeOras`, `TestRegistryConfigMissingFile`), `cmd/validation_test.go`, `cmd/oci_test.go` | `TestOCIPushPullZotRoundTrip` |
| `populate` and `.kodapp` generation | `cmd/populate_deploy_test.go` (`TestPopulateAndDeployFromKodappIntegration`, `TestPopulateNoDigestsOption`, `TestPopulateLegacyKodpkgRejectedByFailClosedPolicy`), `cmd/preconditions_test.go`, `cmd/validation_test.go`, `internal/kodapp_test.go`, `internal/kodpackagelocal_test.go`, `features/workflows.feature` (provenance scenario) | `TestPopulateFromKodociInput` |
| `deploy` `.kodpkg`/`.kodapp` workflow | `cmd/populate_deploy_test.go` (`TestDeployKodpkgAutoPopulateStillWorks`, `TestPopulateAndDeployFromKodappIntegration`), `cmd/preconditions_test.go`, `cmd/platform_test.go`, `cmd/digestconflict_test.go`, `cmd/latesttag_test.go`, `internal/kubectl_test.go`, `cmd/validation_test.go` | `TestDeployKodociAutoDetectStillWorks` |
| `deploy` preconditions (auth, images, registry, namespace) | `cmd/preconditions_test.go`, `internal/kubectl_test.go`, `cmd/validation_test.go` | — |
| `generate namespaces`, namespace packaging and `destroy` | `cmd/namespaces_generate_test.go`, `cmd/namespaces_package_test.go`, `cmd/namespaces_deploy_destroy_test.go`, `internal/namespaces_test.go` | `TestKodociWrapperPreservesNamespacesFile` (ORAS CLI, skipped when unavailable) |
| `unpack` `.kodpkg`/`.kodoci` input | `cmd/validation_test.go`, `cmd/package_input_test.go`, `internal/oci_test.go`, `features/workflows.feature` | `TestResolveKodpkgInputValidKodoci` |
| `version` | `cmd/version_test.go` | — |
| Generated formats and sample schemas | `internal/kodpackagelocal_test.go`, `internal/kodapp_test.go`, `cmd/package_metadata_test.go`, `cmd/package_test.go` | — |
| Failure inputs/tampered wrappers/strange characters | `cmd/validation_test.go`, `internal/oci_test.go`, `internal/oci_registry_test.go`, `features/workflows.feature` failure scenario | — |

## CI status check

The PR workflow is `.github/workflows/ci.yaml` (workflow name `ci`, job id and
job name `test`). The required status check to enable on protected branches is:

```text
test
```

The workflow runs `gofmt`, `go vet ./...` and `go test -count=1 ./...` on pull
requests and pushes to `main`. On `main` pushes it also builds the linux/amd64
`kod` binary, verifies its version and checksum, and uploads a short-retention
`kod-linux-amd64-<commit>` diagnostic artefact; it does not create releases,
tags, start containers or contact registries. Release preparation is a separate
manual `workflow_dispatch` workflow; see the [Release process](release.md).

## External tar archive tests

Archive handling tests require Unix `tar` with xz/gzip support and use external
tar fixtures/commands rather than Go xz writers. Hermetic tests cover safe
archive creation/extraction, traversal/symlink/hardlink/device/duplicate/mode
rejection, `.kodapp` round-trip and legacy layout extraction, chart archive
extraction, signed-archive/tools verification order and the `--output-commands-only` read-only tar
allowance. Integration-tagged tests exercise real GNU tar/bsdtar archives where
available. `go list -m all` must not contain `mholt/archives`, `ulikunitz/xz` or
`mikelolasagasti/xz`.
