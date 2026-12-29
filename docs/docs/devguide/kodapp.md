# Populate and deploy roles (`.kodapp`)

Kod can separate registry population from Kubernetes deployment so that a
registry-write role and a deploy-only role can be handled by different people or
systems.

## Artifact relationships

| Artifact | Purpose | Registry access |
|----------|---------|-----------------|
| `.kodpkg` | Canonical chart and container package | None to create or inspect; images are pulled during `kod package` |
| `.kodoci` | Optional OCI wrapper containing the exact `.kodpkg` bytes | `kod oci push/pull` use ORAS credentials |
| `.kodapp` | Derived local deployment record created after population | None to create or consume; images are already in the registry |

`.kodpkg` remains canonical. `.kodoci` remains the only OCI wrapper and the only
input to `kod oci push/pull`, `inspect` and `unpack`. `.kodapp` is a local
xz-compressed tar archive, not an OCI artifact, and contains no container archives
or registry credentials.

## `kod populate`

```text
kod populate -p <input.kodpkg|.kodoci> -r <registry-url> [-j <project>] [-o <output.kodapp>] [--no-digests]
```

`populate` unpacks a read-only temporary copy of the input, copies every packaged
container to the target registry with `skopeo`, generates a Helm values file with
the populated image references, and writes the `.kodapp` atomically. The source
`.kodpkg` or `.kodoci` is never modified or repackaged.

- `-p/--package`: `.kodpkg` or `.kodoci` input (`.kodapp` is rejected because it is
  already populated).
- `-r/--registry`: required target registry URL or host; credentials come from
  `skopeo login`, never from a URL.
- `-j/--project`: project path, default `kod/containers`.
- `-o/--output`: output `.kodapp` path ending in `.kodapp`; `-<os>-<arch>` is
  appended before the extension using the input filename platform (or local CLI OS)
  and package `arch`; default is `kod-<name>-<version>-<os>-<arch>.kodapp` beside the
  input.
- `--no-digests`: generate `kod-values.yaml` without digest overrides and record
  `values.noDigests: true`.

`populate` needs `skopeo` and registry write credentials only. It does not need
Helm, kubectl, a kubeconfig or cluster permissions.

## `kod deploy`

`kod deploy -p <file>` accepts three input types:

1. **`.kodapp`** — deploy-only path. No `-r`, `-j`, `skopeo` login or registry write
   credentials are required. The recorded registry host and project are read from
   the minimal `.kodapp` metadata (`kod-app.yaml`), and the embedded `kod-values.yaml`
   supplies the populated image references. Before deploying, Kod validates the
   minimal `kod-app.yaml` against the preserved `kod-package.yaml` (including `arch`,
   package format version and checksums) and validates `kod-package-local.yaml`
   against the package container list. If `-r` or `-j` is supplied it must match the
   `.kodapp` metadata. `-s` and `--create-secret` remain deploy-time options and
   produce a temporary pull-secret overlay without modifying the `.kodapp`.
   `--no-digests` conflicts with a values file generated with digests unless the app
   was populated with `--no-digests`. Legacy S07 `.kodapp` archives that store
   original-to-populated container mappings in `kod-app.yaml` remain readable; Kod
   derives an in-memory `kod-package-local.yaml` overlay from that mapping.
2. **`.kodoci`** — the validated inner `.kodpkg` is extracted temporarily and the
   existing auto-populate deploy path runs. This needs `skopeo` and registry write
   credentials.
3. **`.kodpkg`** — the existing single-command auto-populate workflow is unchanged.
   It needs `skopeo`, registry write credentials and Helm.

Package-time values files, preserved hints, custom hints and deploy-time `-f`
overrides are applied in the existing order after the generated app values file.
`kod unpack` remains `.kodpkg`/`.kodoci` only.

## `.kodapp` layout

`kod populate` emits the container mapping in a sidecar overlay and keeps
`kod-app.yaml` as a minimal metadata delta:

```text
kod-app-<name>-<version>/
├── kod-app.yaml                     # minimal metadata delta (format, arch, provenance, registry, values options)
├── kod-package.yaml                 # unchanged kernel package manifest copy (canonical identity and containers)
├── kod-package-local.yaml           # mirror overlay adding local{...} per container (sole container mapping)
├── kod-compliance-report.yaml       # unchanged copy when present
├── kod-values.yaml                  # generated Helm values with populated images
└── charts/                          # unchanged chart tree, hints and package-time values
```

`kod-package.yaml` is copied byte-for-byte from the unpacked package and keeps the
original container references. `kod-package-local.yaml` repeats the same kernel
package shape and adds the populated `local{...}` reference per container.
`kod-app.yaml` records only the delta: format/version, `arch`, creation metadata,
source package filename/format version/SHA-256, optional `.kodoci` wrapper metadata
(filename, manifest digest and `.kodpkg` layer digest), registry host/project and
values options. It does not repeat the package name, version, type, sources,
container mappings or `wrapper.architecture`.

The `.kodapp` archive is a local xz-compressed tar archive, not an OCI artifact. It
contains no container blobs and no credentials. Legacy S07 `.kodapp` archives with
embedded `containers` mappings in `kod-app.yaml` remain readable through the
compatibility path described above.

## Local provenance overlay (`kod-package-local.yaml`)

`kod-package-local.yaml` mirrors the kernel shape of `kod-package.yaml`
(`types.Package`): its top level is `format`, `formatVersion`, `arch`, `type`, `name`,
`version`, `sources` and `containers` in the same order. Its format is
`kod-package-local` version `1`; it has no `created`, `package`, `wrapper` or
`registry` wrapper objects and does not repeat the package filename or SHA-256.
Each container repeats the original `registry`, `repository`, `tag` and `digest`
and adds only `local{registry,repository,tag,digest}`.

The sample pair is `examples/kod-package.yaml` (format `kod-package` version `1`)
and `examples/kod-package-local.yaml`:

```yaml
format: kod-package-local
formatVersion: "1"
arch: amd64
type: helm
name: demo
version: 1.0.0
sources:
  - https://example.invalid/demo
containers:
  - registry: docker.io
    repository: example/app
    tag: 1.0.0
    digest: "sha256:3333333333333333333333333333333333333333333333333333333333333333"
    local:
      registry: registry.example.com:5000
      repository: kod/containers/docker.io/example/app
      tag: 1.0.0
      digest: "sha256:3333333333333333333333333333333333333333333333333333333333333333"
```

The overlay is deliberately **not** written into the checksum-protected
`kod-package.yaml`, `.kodpkg` archive or `.kodoci` OCI manifest/annotations. It is
kept as a sidecar file so moving or editing it does not alter either immutable
artefact or their digests. Tests compare the source `.kodpkg` SHA-256 and `.kodoci`
manifest/layer digests and file bytes before and after `kod populate`; the overlay
and minimal metadata are generated separately.

## `.kodapp` metadata (`kod-app.yaml`)

Package filename, source format version and package SHA-256 (plus optional
read-only `.kodoci` wrapper metadata) belong in `kod-app.yaml`, not in
`kod-package-local.yaml`. `kod-app.yaml` is minimised to only the delta missing from
the kernel package and local overlay: no duplicate package name/version/type/sources
and no container mappings. The sample is `examples/kod-app.yaml`:

```yaml
format: kod-app
formatVersion: "1"
arch: amd64
created: "2026-12-29T16:00:00Z"
creator:
  name: kod
  version: 0.3.0
package:
  filename: kod-demo-1.0.0-linux-amd64.kodpkg
  formatVersion: "1"
  sha256: "sha256:1111111111111111111111111111111111111111111111111111111111111111"
wrapper:                                  # optional; present when derived from .kodoci
  filename: kod-demo-1.0.0-linux-amd64.kodoci
  manifestDigest: "sha256:2222222222222222222222222222222222222222222222222222222222222222"
  kodpkgLayerDigest: "sha256:1111111111111111111111111111111111111111111111111111111111111111"
registry:
  host: registry.example.com:5000
  project: kod/containers
values:
  file: kod-values.yaml
  noDigests: false
```

### Relationship to S07 `.kodapp` container mappings

S07's `.kodapp` recorded original-to-populated mappings under `containers` in
`kod-app.yaml` using nested `original` and `populated` objects. The current layout
represents that mapping solely by `kod-package-local.yaml`: `.kodapp` carries the
preserved `kod-package.yaml`, the `kod-package-local.yaml` overlay and the minimal
`kod-app.yaml` metadata delta, avoiding duplicate container mappings or package
identity fields. Extraction validates `kod-package-local.yaml` against the kernel
package exactly (arch, type, name, version, sources, original container order and
references), and legacy S07 archives are still accepted both by extraction and by
`kod deploy`.

### Architecture metadata

`arch` is a top-level field in `kod-package.yaml`, `kod-package-local.yaml` and
`kod-app.yaml`. `kod package` defaults to the local CLI `GOOS`/`GOARCH` and accepts
one target override per invocation via `--os` and `--arch`; `--arch=all` is not
supported. Generated `.kodpkg`, `.kodoci` and `.kodapp` filenames append
`-<os>-<arch>` before the extension (for example
`kod-demo-1.0.0-linux-amd64.kodapp`). `kod populate` derives the platform from the
input filename suffix (or local CLI OS) and top-level package `arch`, writes the
overlay and minimal app metadata with the same `arch`, and validates all three
agree. `kod package --oci` propagates the selected target architecture into the
`.kodoci` wrapper annotations. `kod oci pack` rejects a conflicting explicit `--arch`
when the package declares a top-level `arch` (legacy packages without `arch` keep
the existing `--arch`/inference behaviour). `kod deploy` defaults its target
platform to the local CLI platform and accepts `--os`/`--arch`; it rejects package
metadata or filename platform mismatches clearly. Legacy packages and legacy
`.kodapp` metadata without `arch` or a filename platform suffix remain readable and
default to `runtime.GOARCH` (or to the package `arch` when comparing a legacy
sidecar against a package that has one).

## Format metadata across generated files

Newly generated Kod YAML metadata files always carry `format` and `formatVersion`:

| File | `format` | `formatVersion` |
|------|----------|-----------------|
| `kod-package.yaml` | `kod-package` | `1` |
| `kod-package-local.yaml` | `kod-package-local` | `1` |
| `CHART-CHARTVER-hints.yaml` (generated chart hints) | `kod-hints` | `1` |
| `kod-app.yaml` | `kod-app` | `1` |
| `kod-compliance-report.yaml` | `kod-compliance-report` | `1` |

Readers remain backward-compatible with older files lacking these keys: legacy
`kod-package.yaml` files default to formatVersion `0.2.0` (and legacy `kodpkg`
/`kodapp` aliases normalise on read), while other metadata defaults to the
versions above. Legacy packages missing `arch` default to the current host
architecture (`runtime.GOARCH`); new packages emit `arch` at the top of
`kod-package.yaml`, `kod-package-local.yaml` and `kod-app.yaml` and validate
consistency between them. `.kodoci` wrapper architecture annotations are derived
from the package `arch`. `.kodoci` annotations remain `kodpkg` and carry the package
formatVersion (`1` for new packages; legacy `0.2.0` wrapper metadata remains
readable). Helm values files (`kod-values.yaml` and
`CHART-CHARTVER-values-00N.yaml`) are deliberately pure Helm values and never
carry `format` or `formatVersion`. Samples are in `examples/`:
`kod-package.yaml`, `kod-package-local.yaml`, `chart-1.0.0-hints.yaml`,
`kod-app.yaml`, `kod-compliance-report.yaml` and `kod-values.yaml`.

## Roles and auth assumptions

| Role | Command | Needs | Does not need |
|------|---------|-------|---------------|
| Package author | `kod package` (+ `--oci`) | Source image pull access via `skopeo`; optional ORAS pack | Cluster access |
| OCI distributor | `kod oci push/pull` | ORAS registry credentials for `.kodoci` | Helm or cluster access |
| Populate operator | `kod populate` | `skopeo` write login to the target registry | Helm, kubectl, kubeconfig or cluster writes |
| Deploy-only operator | `kod deploy -p <file.kodapp>` | Helm, kubeconfig and cluster permissions; cluster image pull secret or `--create-secret` with Docker login config | Registry write credentials, `skopeo` login or container archives |

## Example workflow

```sh
# Populate operator (registry write access)
kod populate -p /tmp/kod-demo-1.0.0-linux-amd64.kodpkg -r https://registry.example.com:5000 -o ./demo.kodapp

# Transfer demo-linux-amd64.kodapp to the deployment environment, then deploy-only operator
kod deploy -p ./demo-linux-amd64.kodapp -n mynamespace -d demo -s myregcred --create-secret

# Existing automatic workflow remains available for .kodpkg and .kodoci
kod deploy -p /tmp/kod-demo-1.0.0-linux-amd64.kodpkg -r https://registry.example.com:5000 -n mynamespace -d demo -s myregcred
kod deploy -p /tmp/kod-demo-1.0.0-linux-amd64.kodoci -r https://registry.example.com:5000 -n mynamespace -d demo -s myregcred
```
