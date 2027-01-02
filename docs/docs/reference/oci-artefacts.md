# OCI artefact targets

Kod can store and consume OCI artefacts in a target registry while keeping `.kodpkg` as the
canonical package archive. `.kodpkg` is an xz-compressed tar archive that can contain container
images in either Docker or OCI format: the package format is independent of the image format
inside it. `.kodoci` is only an OCI artefact wrapper around the exact `.kodpkg` bytes; it is not
required to store OCI container images and places no restriction on the image formats inside the
package. Using `.kodoci` does not imply the images inside are OCI-format, and using `.kodpkg` does
not imply the images inside are Docker-format.

Container images, optional `.kodoci` package wrappers, Helm charts and `.kodinfo` bundles each have
a defined target contract.

## Target layout

| Artefact | Target reference | Notes |
|----------|------------------|-------|
| Container image | `<registry>/<project>/<source-registry>/<repository>:<tag>` | `-j/--project` defaults to `kod/containers`. Copies to `docker://` (OCI Distribution v2) come from packaged Docker-archive tars via Skopeo or OCI layout archives via ORAS. |
| `.kodoci` package wrapper | User-chosen `<registry>/<repo>:<tag>` via `kod oci push` | Existing `.kodoci` contract: artifact type `application/vnd.bilberrysoftware.kod.package.v1`, single `.kodpkg` layer `application/vnd.bilberrysoftware.kod.kodpkg.v1.tar+xz`. Recommended convention: `<registry>/kod/packages/<name>:<version>`. |
| Helm chart | `<registry>/<helm-project>/<chart-name>:<chart-version>` | `helm-project` defaults to `kod/charts`. Uses standard Helm OCI chart media types (`application/vnd.cncf.helm.config.v1+json` config and `application/vnd.cncf.helm.chart.content.v1.tar+gzip` layer). |
| `.kodinfo` bundle | User-chosen `<registry>/<repo>:<tag>` or digest via `kod oci push-kodinfo` | Artifact type `application/vnd.bilberrysoftware.kod.kodinfo.v1`, single `.tar+xz` bundle layer (`.kodinfooci` local archive); see [`.kodinfo` files](kodinfo.md). Recommended convention: `<registry>/kod/kodinfo/<bundle-name>:<version>`. |

All registry references are credential-free. Authenticate through ORAS login/Docker credential
config, Helm registry login/config, or the existing explicit `--registry-config` flags; TLS
verification is on by default and custom CAs should be trusted by the operating system. Existing
`kod oci` commands keep their explicit `--insecure`/`--plain-http` opt-ins; no new insecure defaults
are added to `package`, `populate` or `deploy`.

## Populating Helm charts into OCI

`kod populate` copies images as before and, for chart and Helmfile packages, also stores each unique
packaged chart in the target OCI registry using the existing Helm CLI (`helm package` and
`helm push`):

```sh
kod populate -p ./demo-linux-amd64.kodpkg -r https://registry.example.com:5000 -o ./demo.kodapp
```

- Charts are uploaded to `kod/charts/<chart-name>:<chart-version>` by default (the
    `--helm-project PATH` flag allows a different project path; it is long-only and defaults to
    `kod/charts`. For example `kod populate ... --helm-project team/charts` stores charts at
    `<registry>/team/charts/<chart-name>:<chart-version>` and records that path in
    `kod-oci-charts.yaml`. Empty or invalid project paths are rejected.
- Populate requires the `helm` CLI when OCI chart storage is available. Successful uploads are
    recorded in the optional `kod-oci-charts.yaml` inside the generated `.kodapp` (key, name,
    version, `oci://` reference, manifest digest and chart archive SHA-256). Bundled charts remain in
    the `.kodapp` for compatibility with older Kod versions and as a local fallback.
- If the target registry or tooling cannot store OCI Helm chart artefacts, populate warns and
    falls back to legacy bundled-chart `.kodapp` output without `kod-oci-charts.yaml`.
    `--no-docker-fallback` makes populate fail before copying images instead. Authentication,
    network, digest and validation errors always fail; they never trigger fallback.
- `--output-commands-only` keeps its v0.5 contract: only skopeo container copy commands are emitted,
    no chart push commands are emitted, and it cannot be combined with `--no-docker-fallback`.

## Deploying from target OCI chart references

When a `.kodapp` contains `kod-oci-charts.yaml`, `kod deploy -p <file.kodapp>` uses the recorded
`oci://` chart references and exact chart versions:

`deploy --helm-project PATH` (long-only, default `kod/charts`) is accepted for `.kodapp` inputs with
stored chart references. When explicitly supplied it must match the `registry.helmProject` recorded
in `kod-oci-charts.yaml`; an empty or invalid path is rejected. Without the flag, deploy uses the
recorded helm project, so a custom project chosen by populate works without specifying the flag
again. Supplying the flag for a `.kodapp` without chart OCI metadata, or for a direct
`.kodpkg`/`.kodoci` deploy, is rejected.

- Helmfile packages rewrite each matching release chart to the stored `oci://` reference; releases
    without a stored reference keep their bundled local chart path.
- Single-chart `.kodapp` packages pass the stored `oci://` reference and `--version` to
    `helm upgrade --install` instead of a local chart directory.
- Release values, package-time values, generated image values and deploy-time `-f` precedence are
    unchanged. The preserved Helmfile remains authoritative for order, namespaces, `needs` and
    conditions.
- The deploy host needs read access to the target registry for stored chart pulls; configure Helm
    registry authentication (`helm registry login` or the registry config) as for any OCI chart.
    No source internet access is required. If the registry pull fails, Helm/Helmfile reports the error
    and deploy fails; Kod does not silently claim the chart came from OCI or silently switch to the
    bundled chart.
- Direct `.kodpkg`/`.kodoci` deploy continues to use the packaged local charts. `kod populate`
    stores charts only; it does not rewrite container image behaviour.

## OCI-first `package --oci` and legacy fallback

`kod package` remains canonical `.kodpkg`-first and, by default, also writes a `.kodoci` OCI wrapper
beside it when the external ORAS CLI v1.5.0+ is available:

```sh
kod package -c ./charts/demo                       # .kodpkg + .kodoci (when ORAS is available)
kod package -c ./charts/demo --oci=false           # explicit legacy .kodpkg-only output
kod package -c ./charts/demo --no-docker-fallback  # fail if ORAS is unavailable
```

- If ORAS is missing or older than v1.5.0, the default path warns and falls back to legacy
    `.kodpkg`-only output without `.kodoci`.
- `--no-docker-fallback` refuses that tooling fallback and fails before producing output.
- `--oci=false` explicitly requests `.kodpkg`-only output and cannot be combined with
    `--no-docker-fallback`.
- Validation, digest, signing and other wrapper errors never fall back to legacy output.
- `.kodpkg` remains the canonical package format; the default `.kodoci` output adds only the OCI
    artefact wrapper around the exact `.kodpkg` bytes. `--image-format docker-archive` (default)
    stores each container image as a Docker-archive tar through Skopeo; `--image-format oci-archive`
    stores each container image as an OCI image layout tar archive through ORAS.
- Every container entry in `kod-package.yaml` records `imageFormat` (`docker-archive` or
    `oci-archive`); legacy packages without the field are treated as `docker-archive`. Populate,
    deploy, `--output-commands-only` and archive verification dispatch per container, so packages
    containing a mix of Docker-archive and OCI-archive images are supported.
    `--image-format oci-archive` requires ORAS v1.5.0+.

## `.kodinfo` artefacts

See [`.kodinfo` files](kodinfo.md) for `kod oci pack-kodinfo`, `inspect-kodinfo`, `push-kodinfo`,
`pull-kodinfo`, `package -c oci://...`/HTTPS bundle URLs and failure modes. `.kodinfo` OCI bundles
(local `.kodinfooci` archives, xz-compressed bundle layers) do not add new `.kodinfo` syntax.

## Registry requirements and Zot

The registry must support OCI Distribution v2 for images and OCI artefacts for `.kodoci` wrappers
and `.kodinfo` OCI artefacts. Storing Helm charts requires registry support for standard Helm OCI
chart media types or OCI artefacts; registries that reject those media types produce a clear
capability error (or the populate fallback warning described above when fallback is allowed).

The project's integration fixture uses Zot 2.1.24 as the OCI Helm chart artefact repository; the
implementation report records the trial evidence, accepted media types and any limitations
observed with Zot and other registries. Zot is a local/air-gap test registry, not a public service.
