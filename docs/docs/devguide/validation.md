# Command input validation

Kod validates command inputs in a shared preflight layer before running external
tools (`skopeo`, `helm` and, where noted, ORAS) or starting side effects such as
copying images or writing archives.
Validation failures print an actionable error and exit non-zero without leaving
partial `.kodpkg`, `.kodoci` or `.kodapp` files.

The shared helpers live in `cmd/validation.go`; command-specific checks run at the
start of each command's `Run` function, before dependency checks, registry login,
unpacking or archive creation. Existing valid commands and documented defaults are
unchanged.

## Command input inventory

| Command | Input | Required | Default | Validation and sensible rules |
|---------|-------|----------|---------|-------------------------------|
| `package` | `-c/--chart` | yes (value) | `.` | Local path must exist and be a directory, `.tgz` or `.tar.gz`; for remote `-r`, must be a chart name/path (not `.`) for `https://`/`http://` and must not contain traversal or unsupported characters |
| `package` | `-r/--registry` | no | (local chart) | If present must start with `https://`, `http://` or `oci://`, have a host, include the chart path for `oci://`, and contain no credentials, query or fragment |
| `package` | `-v/--chart-version` | no | none | If provided must be non-empty, without leading/trailing whitespace, whitespace, control characters, `/`, `\\`, leading `-` or `..`; local charts are also checked against `Chart.yaml` |
| `package` | `-f/--values` | no, repeatable | none | Every entry must be an existing regular file |
| `package` | `--namespaces` | no | none | Existing regular file; parsed and validated strictly as `kod-namespaces` before packaging; original bytes are embedded unchanged |
| `package` | `-H/--hide-registries` | no, repeatable | none | Every pattern must be non-empty, must not start with `https://`, `http://` or `oci://`, and must compile as a Go regular expression |
| `package` | `--oci` | no | `true` | Bool; creates `.kodoci` beside the canonical `.kodpkg` when `oras` >= 1.5.0 is available; if ORAS is unavailable the default warns and falls back to `.kodpkg`-only unless `--no-docker-fallback` is set; `--oci=false` explicitly requests legacy `.kodpkg`-only output and cannot be combined with `--no-docker-fallback` |
| `package` | `--image-format` | no | `docker-archive` | `docker-archive` stores Docker-archive container image tars via Skopeo; `oci-archive` stores ORAS OCI image layout tar archives and requires ORAS v1.5.0+; recorded per container as `imageFormat`; mixed packages are supported on populate/deploy/verify |
| `package` | `--no-docker-fallback` | no | `false` | Bool; refuses the ORAS-unavailable legacy `.kodpkg`-only fallback and fails before output; other validation/digest/signing errors never fall back |
| `package` | `--registry-config` | no | none | Existing regular ORAS/Docker-style auth config for `oci://` `.kodinfo` inputs and ORAS OCI container image archive copies; no insecure/plain-HTTP flags are added to `package` |
| `package` | `--helm4` | no | `false` | Bool; use a separate Helm v4 executable (`KOD_HELM4_BIN` or `helm4` on PATH) instead of default Helm 3; fails clearly if unavailable or not v4; never silently replaces Helm 3 |
| `package` | `--selector` | no, repeatable | none | Helmfile inputs only; Helmfile selector syntax (`key=value`, `key!=value`, comma AND, repeated OR, built-in `name`/`namespace`/`chart`/`dir` labels); non-empty without whitespace/control; selected releases only; filename suffix `-sel-<8 hex>` |
| `package` | `--environment` | no | `default` | Helmfile inputs only; valid environment name (`[A-Za-z0-9][A-Za-z0-9._-]*`); resolved via Helmfile 1.10 and recorded in package metadata; rejected for non-Helmfile inputs |
| `package` | `--allow-latest-tag` | no | `false` | Bool; allows explicit `latest` or absent-tag-resolving-to-latest images, keeping the tag as latest while resolving/using the selected platform manifest digest where the chart supports it; combinable with `--resolve-latest-tag`; not renamed or removed |
| `package` | `--resolve-latest-tag` | no | `true` | Bool; enabled by default; resolves each latest/absent/fallback latest image to a verified non-latest alias tag with the same selected platform manifest digest (longest tag, then lexicographic ascending) and warns when resolved; combinable with `--allow-latest-tag`; fails if no alias exists unless `--allow-latest-tag` is also set |
| `package` | `--no-resolve-latest-tag` | no | `false` | Bool; disables the default resolution and restores rejection of latest-tag images unless `--allow-latest-tag` is also set; conflicts with an explicit `--resolve-latest-tag` |
| `package` | `--cleanup` | no | `false` | Bool; removes the temporary package working folder(s) created by this run after successful package creation; final package outputs, source charts and values files are preserved |
| `package` | `--sanitise` | no | `false` | Bool; neutralises every non-empty container registry hostname with a deterministic `kod-registry-<n>.invalid` name across packaged chart text files, hints, container archive paths, package metadata and SBOM before signing; cannot be combined with `-H/--hide-registries`; the mapping is not printed or stored |
| `package` | `--os` | no | local CLI OS | One target OS per invocation (`linux`, `windows`, `darwin`, etc.); `all` and invalid values are rejected; included in the `.kodpkg`/`.kodoci` filename suffix |
| `package` | `--arch` | no | local CLI arch | One target architecture per invocation using the shared OCI accepted values/aliases; `all` and `multi` are rejected; included in the metadata `arch` and filename suffix |
| `package` | `--wrong-arch-warn-only` | no | `false` | Bool; downgrades an unavailable/mismatched image target architecture from a failure to a warning and continues |
| `package` | `--signature-algorithm` | no | `p521+ml-dsa87` | One of `p521+ml-dsa87`, `p521`, `p384`, `p384+ml-dsa87`; P-256, P-256+ML-DSA, RSA and unknown values are rejected with the allowed list; recorded in package metadata, SBOM and signed statement |
| `generate namespaces` | `-n/--namespace` | no, repeatable | none | Valid Kubernetes namespace names; empty, invalid and duplicate names rejected; entries preserve argument order |
| `generate namespaces` | `--istio` | no | `false` | Adds `istio-injection: enabled` to every pre-filled entry; requires at least one `-n/--namespace` |
| `generate namespaces` | output file | n/a | `kod-namespaces.yaml` in current directory | Refuses to overwrite an existing file |
| `oci pack` | `-p/--package` | yes | none | Existing regular `.kodpkg` file |
| `oci pack` | `-o/--output` | no | beside input as `.kodoci` | If provided must end in `.kodoci` and must not be a directory; `-<os>-<arch>` is appended before the extension using the input filename OS (or local CLI OS) and selected arch |
| `oci pack` | `--arch` | no | inferred | If provided must be non-empty and a supported architecture/alias; must agree with package top-level `arch` when present; `-<os>-<arch>` is applied to the generated `.kodoci` filename |
| `oci unpack` | `-p/--package` | yes | none | Existing regular `.kodoci` file |
| `oci unpack` | `-o/--output` | no | `.` | If it exists it must be a directory, not a file |
| `oci push` | `-p/--package` | yes | none | Existing regular `.kodoci` file |
| `oci push` | destination argument | yes, exactly one | none | `registry/repo:tag` reference; tag required, digest not accepted, no scheme or credentials; validated by the shared OCI reference validator |
| `oci push` | `--registry-config` | no | none | If provided must be an existing regular file |
| `oci push` | `--insecure`, `--plain-http` | no | `false` | Booleans passed to ORAS after local wrapper validation |
| `oci pull` | source argument | yes, exactly one | none | `registry/repo[:tag|@sha256:digest]` reference; tag or digest required, no scheme or credentials |
| `oci pull` | `-o/--output` | no | `kod-<name>-<version>-<os>-<arch>.kodoci` | If provided must end in `.kodoci`, must not exist, and must not be a directory; `-<os>-<arch>` is appended before the extension |
| `oci pull` | `--registry-config` | no | none | Existing regular file if provided |
| `oci pull` | `--insecure`, `--plain-http` | no | `false` | Booleans passed to ORAS |
| `oci inspect` | `-p/--package` | yes | none | Existing regular `.kodoci` file; offline |
| `oci inspect` | `--json` | no | `false` | Boolean output selector |
| `oci pack-kodinfo` | `-f/--file` | yes | none | Existing regular `.kodinfo` file; local bundle pack only, no network |
| `oci pack-kodinfo` | `-o/--output` | no | `kod-kodinfo-<root>.kodinfooci` | If provided must end in `.kodinfooci` and not be a directory |
| `oci inspect-kodinfo` | `-p/--package`, `--json` | yes / no | none / `false` | Existing regular `.kodinfooci`; validates layout, artifact type, annotations, digests/sizes, safe bundle entries and root `.kodinfo` offline |
| `oci push-kodinfo` | `-p/--package`, destination argument | yes, exactly one | none | Existing regular `.kodinfo` or `.kodinfooci`; destination `registry/repo:tag` validated by shared push validator; ORAS flags and registry config as for `oci push` |
| `oci pull-kodinfo` | source argument, `-o/--output` | yes, exactly one | none / `kod-kodinfo-<root>.kodinfooci` | Source tag or digest via shared pull validator; output must end `.kodinfooci` and not already exist; explicit ORAS flags as for `oci pull` |
| `oci push-kodinfo` / `pull-kodinfo` | `--registry-config`, `--insecure`, `--plain-http` | no | none / `false` | Explicit ORAS options matching the existing `kod oci` commands; credentials never in refs |
| `populate` | `-p/--package` | yes | none | Existing regular `.kodpkg` or `.kodoci`; `.kodapp` is rejected as already populated |
| `populate` | `-r/--registry` | yes | none | Host or `http://`/`https://` URL with optional port; no credentials, query, fragment or path |
| `populate` | `-j/--project` | no | `kod/containers` | If provided must have valid non-empty path segments (no `.`/`..`), no whitespace/control characters or `\\?#@:` |
| `populate` | `-o/--output` | no | beside input as `kod-<name>-<version>-<os>-<arch>.kodapp` | If provided must end in `.kodapp` and must not be a directory; `-<os>-<arch>` is appended before the extension using the input filename platform (or local CLI OS) and package `arch` |
| `populate` | `--no-digests` | no | `false` | Boolean recorded as `values.noDigests`; also disables digest-pinned exemption for latest tags |
| `populate` | `--allow-latest-tag` | no | `false` | Bool; allows container tags that are `latest` or absent; default rejects them |
| `populate` | `--no-docker-fallback` | no | `false` | Bool; refuses legacy bundled-chart fallback when OCI Helm chart storage is unavailable and fails before copying images; rejected with `--output-commands-only`; auth/network/digest/validation errors never fall back |
| `populate` | `--helm-project` | no | `kod/charts` | Long-only project/folder path for stored OCI Helm chart artefacts; valid non-empty path segments; recorded in `.kodapp` `kod-oci-charts.yaml` |
| `populate` | `--helm4` | no | `false` | Bool; opt-in Helm v4 executable for chart upload/fetch operations; Helm 3 default preserved |
| `populate` | `--signature-algorithm` | no | `p521+ml-dsa87` | Allowed set as for `package`; recorded in `kod-app.yaml`, SBOM and signed statement |
| `deploy` | `-p/--package` | yes | none | Existing regular `.kodpkg`, `.kodoci` or `.kodapp` file |
| `deploy` | `-d/--deployment` | yes | none | Valid Helm release name (lowercase DNS-1123 subdomain, maximum 53 characters) |
| `deploy` | `-n/--namespace` | no | `default` | Valid DNS-1123 label, maximum 63 characters |
| `deploy` | `-r/--registry` | yes for `.kodpkg`/`.kodoci`; optional for `.kodapp` | none | If present, host or `http://`/`https://` URL with optional port, no credentials/query/fragment/path; for `.kodapp` must match recorded registry when supplied |
| `deploy` | `-j/--project` | no | `kod/containers` | Valid project path; for `.kodapp` must match recorded project when supplied |
| `deploy` | `--helm-project` | no | `kod/charts` | Long-only project/folder path; for `.kodapp` with OCI chart metadata must match recorded `registry.helmProject` when explicitly supplied; rejected without chart metadata or for direct `.kodpkg`/`.kodoci` |
| `deploy` | `--helm4` | no | `false` | Bool; opt-in Helm v4 executable for chart operations; Helm 3 default preserved |
| `deploy` | `-f/--values` | no, repeatable | none | Every entry must be an existing regular file |
| `deploy` | `-s/--imagePullSecrets` | no, repeatable | none | Every entry must be a valid Kubernetes secret name (DNS-1123 subdomain) |
| `deploy` | `--no-install`, `--cleanup`, `--insecure-no-verify`, `--wait`, `--create-secret`, `--no-digests` | no | `false` | Booleans; `--wait` passes `--wait` to `helm upgrade --install` (chart packages) or `helmfile sync --wait` (Helmfile packages) and prints progress; `--create-secret` uses the first `-s` name and warns if none is given; `--no-digests` conflicts with `.kodapp` values generated with digests |
| `deploy` | `--allow-latest-tag` | no | `false` | Bool; allows latest-tag images in `.kodpkg`/`.kodoci` copies and `.kodapp` local overlays; default rejects them |
| `deploy` | `--os` | no | local CLI OS | Deployment target OS to validate against the recorded package platform; mismatches fail clearly |
| `deploy` | `--arch` | no | local CLI arch | Deployment target architecture to validate against package `arch` and any filename platform suffix; mismatches fail clearly |
| `destroy` | `-p/--package` | yes | none | Existing regular `.kodpkg`, `.kodoci` or `.kodapp` file |
| `destroy` | `-d/--deployment` | chart packages yes; Helmfile rejected | none | Valid Helm release name; rejected for Helmfile packages |
| `destroy` | `-n/--namespace` | no | `default` | Valid Kubernetes namespace name; rejected when explicitly set for Helmfile packages |
| `destroy` | `-f/--values` | no, repeatable | none | Existing regular Helmfile state-values override files |
| `unpack` | `-p/--package` | yes | none | Existing regular `.kodpkg` or `.kodoci`; `.kodapp` is rejected with a deploy hint; input is verified before extraction |
| `verify` | `-p/--package` | yes | none | Existing regular `.kodpkg`, `.kodoci`, `.kodapp` or Kod-generated tools/Zot archive; read-only fail-closed verification; generic external tools archives report not Kod-signed and exit non-zero |
| `version` | positional arguments | none allowed | n/a | No flags; unexpected positional arguments are rejected by Cobra |

The root persistent `--trust-anchor FILE` (or `KOD_TRUST_ANCHOR_FILE`) is required
for Kod package/archive verification. Signing commands (`package`, `package-tools`,
`package-zot`, `populate`) require `KOD_SIGNING_IDENTITY` and the key path
environment variables for the selected algorithm; key values/passphrases are
never accepted in arguments or environment values. Package-consuming commands
verify before mutation and `--output-commands-only` performs pure-Go read-only
verification with zero subprocesses. `unpack-tools`/`deploy-tools` warn and
continue only for completely unmarked generic external `install.sh` archives;
`unpack-zot`/`deploy-zot` always require Kod metadata. There is no
`--allow-legacy`, `KOD_ALLOW_LEGACY` or `--require-signatures` flag; see
[Supply-chain integrity and signing](../reference/supply-chain.md).

`deploy` and `populate` do not have `--json`; the only current `--json` option is
`oci inspect --json`. The `oci` parent command has subcommands only.

## Target platform, architecture and archive naming

Kod builds and deploys one target platform per invocation. `kod package` defaults
to the local CLI `GOOS`/`GOARCH`; `--os` and `--arch` override the target for that
invocation. `--arch=all` and `--arch=multi` are not supported: run Kod once for each
target platform. `kod package --oci` propagates the selected `arch` into the
`.kodoci` wrapper annotation and writes top-level `arch` consistently into
`kod-package.yaml`, `kod-package-local.yaml` and `kod-app.yaml`.

Every generated `.kodpkg`, `.kodoci` and `.kodapp` filename appends `-<os>-<arch>`
before the extension, retaining existing prefixes such as `kod-`:

```text
kod-demo-1.0.0-linux-amd64.kodpkg
kod-demo-1.0.0-linux-amd64.kodoci
kod-demo-1.0.0-linux-amd64.kodapp
```

Explicit `-o` paths in `populate`, `oci pack` and `oci pull` retain their base name
and receive the same platform suffix rather than duplicating an existing suffix.
`kod populate` derives the platform from the input package filename suffix (or the
local CLI OS when absent) and the package's top-level `arch`; the `.kodapp` metadata
and local overlay keep that same `arch`. Packages and app archives carry the
platform suffix in their filename.

`kod deploy` defaults its target platform to the local CLI platform; `--os`/`--arch`
select another deployment target. Before copying containers or running Helm, Kod
validates the `.kodpkg`/`.kodoci`/`.kodapp` top-level `arch` and any platform
recorded in the archive/package filename against that target and rejects
mismatches with a clear error. No emulation is attempted and a single-target
package must not be assumed to contain other platform variants.

During `kod package`, `skopeo inspect`/`copy` use the selected target platform
overrides. If an image reports a different OS/architecture or its manifest has no
matching platform, packaging fails by default and names the image and target
platform. `--wrong-arch-warn-only` downgrades that specific failure to a warning and
continues, for charts that conditionally reference images for other architectures.

```sh
# Package once per target platform (example explicit target)
kod package -c ./charts/demo --os linux --arch arm64
kod package -c ./charts/demo --oci

# Cross-arch populate/deploy (filenames carry -linux-arm64)
kod populate -p ./kod-demo-1.0.0-linux-arm64.kodpkg -r https://registry.example:5000
kod deploy -p ./kod-demo-1.0.0-linux-arm64.kodapp -n demo -d demo --os linux --arch arm64

# Package despite an image unavailable for the requested architecture
kod package -c ./charts/demo --arch arm64 --wrong-arch-warn-only
```

The `.kodoci` wrapper is a single-target OCI wrapper around the exact `.kodpkg`;
`kod oci pack --arch` keeps its shared architecture validation and does not add
`--arch=all` or multi-variant packaging.

## Helmfile validation

For a local Helmfile input (`kod package -c ./helmfile.yaml`), Kod first runs the reusable Helmfile CLI
preflight (present on `PATH`, version 1.0.0 or later; no automatic download), then rejects
`-r/--registry` and `--chart-version` before any chart download or copy. Helmfile input parsing validates
repositories, unique release names, required chart references and supported values entries; unsupported
dynamic constructs (`bases`, `environments`, `templates`, `hooks`) fail clearly. For a Helmfile package,
explicit `-n/--namespace` and `-d/--deployment` are rejected during deploy before image copying or Helmfile
sync. `package -f` and `deploy -f` are Helmfile state-values override files for Helmfile inputs, while
`-f` remains per-chart Helm values for chart packages.

`kod-package.yaml` for `type: helmfile` requires a nested `deploy.list` with ordered entries containing
`name`, `namespace`, `chart` and `version`. Validation before copying or `helmfile sync` (and on `.kodapp`
extraction) rejects a missing/empty list, missing/duplicate/unknown release entries, namespace/chart/version
mismatches, order mismatches against `helmfile.releases` (and the preserved Helmfile), dependency-only chart
keys, and missing packaged chart or values files. Single-chart `type: helm` packages may omit `deploy.list`;
if supplied it must contain exactly one matching entry. The preserved original Helmfile remains authoritative
for `needs`/conditions and release order; deploy always uses the `helmfile` CLI with chart/value paths
rewritten for offline use and never scans `charts/` for installable releases.

## No-latest-tag policy

`--resolve-latest-tag` is enabled by default on `kod package`.
`--no-resolve-latest-tag` disables it; combining both explicit positives is an
error. `--allow-latest-tag` remains separate and combinable:

- Default (`--resolve-latest-tag` enabled, no `--allow-latest-tag`): resolve each
    latest/absent/fallback latest image to a verified non-latest alias tag with the
    same selected platform manifest digest, warn when resolved, and fail with
    advice if no alias exists.
- `--allow-latest-tag` alone: keep `latest`, always resolve the selected platform
    manifest digest and use it where a digest path exists; do not search aliases.
- `--allow-latest-tag` with resolution enabled: use aliases where present and
    leave images without aliases as `latest` under allow.
- `--no-resolve-latest-tag` without `--allow-latest-tag`: previous strict
    behaviour; latest/absent/fallback latest images are rejected.
- `--no-resolve-latest-tag` with `--allow-latest-tag`: keep `latest` with its
    resolved digest; no alias search.

All modes resolve the digest; only populate/deploy `--no-digests` suppresses
digest rendering, and alias tags still render.

Alias lookup uses `skopeo list-tags` plus per-candidate platform manifest digest
resolution; only verified platform-mismatch/missing-manifest candidates are
skipped as non-matches, while listing/transport/inspect errors fail clearly.
Preferred alias is the longest verified tag, with lexicographically ascending
tie-break. Provenance (`requestedTag`, `aliasTag`, `aliasCandidates`,
`latestResolution`) is recorded in package metadata, hints and local overlay and
covered by the archive sumfile/SBOM/signatures. Populate/deploy `--allow-latest-tag`
validation remains unchanged.

`package` resolves latest-tag images to verified alias tags by default, and
rejects them when `--no-resolve-latest-tag` is set without `--allow-latest-tag`.
`populate` and `deploy` reject container images whose tag is `latest` (explicit
or differing only by case) or whose tag is absent and resolves to `latest`
during resolution. The error names the image and, where `skopeo inspect`
RepoTags are available, suggests a pinned tag using the same
`SelectContainerTagFromRepoTags`/`SelectContainerTagFromInspect` selection order
from the image-detection work. Pass `--allow-latest-tag` on the command to keep
latest, or `--no-resolve-latest-tag` on `package` to reject latest instead of
resolving it.

References pinned by digest (a non-empty digest, with digests enabled in values)
are not subject to the tag ban. When `--no-digests` removes the digest from
deployment values, latest tags are rejected unless `--allow-latest-tag` is set.
`populate` validates the package container list before any `skopeo copy`;
`deploy` validates package containers for `.kodpkg`/`.kodoci` and the local
overlay container references for `.kodapp` before Helm runs; `package` validates
the resolved tag and suggested pinned tag before copying the image.

```sh
# Resolved by default to a verified alias tag when the chart uses latest
kod package -c ./charts/demo
# Same behaviour, explicit
kod package -c ./charts/demo --resolve-latest-tag
# Reject latest instead of resolving (restores strict behaviour)
kod package -c ./charts/demo --no-resolve-latest-tag

# Explicit overrides for packaging, populating or deploying a latest-tag image
kod package -c ./charts/demo --allow-latest-tag
kod package -c ./charts/demo --resolve-latest-tag --allow-latest-tag
kod populate -p ./kod-demo-1.0.0-linux-amd64.kodpkg -r https://registry.example:5000 --allow-latest-tag
kod deploy -p ./kod-demo-1.0.0-linux-amd64.kodapp -n demo -d demo --allow-latest-tag
```

The `.kodoci` wrapper commands (`oci pack`, `oci unpack`, `oci push`, `oci pull`,
`oci inspect`) operate on an already-built package/wrapper and do not resolve or
copy container images, so they remain outside this rule and do not register
`--allow-latest-tag`. `kod unpack` and `kod version` are also outside it.

## Container digest conflicts on copy

Before copying a packaged container image into the target registry (`populate`
and the `.kodpkg`/`.kodoci` `deploy` copy path), Kod inspects the destination
reference (`skopeo inspect docker://<registry>/<project>/<original-registry>/<repo>:<tag>`).
If the destination already exists with a different digest from the packaged
source digest, Kod fails before invoking the copy command, naming both references and
both digests; the existing destination image is not overwritten. Identical
digests proceed normally, and a missing destination or missing digest data leaves
the copy path unchanged. When both sides expose raw configs, Kod also compares
the image config semantically (ignoring JSON key order and null-valued optional
fields) so a destination that rewrote a manifest digest without changing image
content is allowed.

`kod package` also checks an existing cached container archive (Docker-archive or
OCI-archive) when a digest is recorded for the image; conflicting archive content
is rejected before it is reused. This rule is separate from `.kodoci` wrapper manifest/layer digest
validation, which remains owned by the OCI wrapper/ORAS path. Kod does not prune
registries or delete existing images.

```text
Error: container image conflict: source "docker.io/example/app:1.0.0" has digest sha256:... but existing destination "registry.example/kod/containers/docker.io/example/app:1.0.0" has digest sha256:...; refusing to overwrite the existing image
```

## Multiple container versions warning

During `kod package` image resolution, Kod groups the package's container images
by registry/repository identity. If one repository appears with more than one
distinct tag or digest, Kod prints a warning listing the shared repository and the
differing versions/references, then continues with exit code 0. Repeated identical
images (same tag and digest) and different repositories or registries do not
produce a warning. Kod does not merge, rewrite or block packages because of the
warning.

```text
WARNING: multiple versions of container image repository "docker.io/library/busybox" were found: 1.37.0@sha256:..., 1.38.0@sha256:...; review whether a single version is intended
```

This warning applies to chart/package image resolution only. `kod populate` and
`kod deploy` consume already-resolved package metadata, and the `kod oci` wrapper
commands do not resolve container image versions, so they are outside this check.

## Container image digest verification

New packages record the selected target-platform manifest digest in the
top-level container `digest` field, which is the digest used after `@` in image
references. For a multi-architecture source, the source index/list digest is
stored only in `digests.sourceIndexDigest`; nested fields are explicitly named
`sourceManifestDigest`, `sourceConfigDigest`, `sourceLayerDigests`,
`sourceDiffIDs`, `packagedManifestDigest`, `targetManifestDigest`,
`targetConfigDigest` and `targetDiffIDs`. Layer or config digests are never
placed in the top-level `digest` field.

Kod fails before writing a package when source manifest/config metadata is
missing or mismatched, or when the packaged Docker-archive or OCI-archive
manifest, config or layer bytes do not match the selected source image. During
populate it verifies the archive before upload (with Skopeo for Docker archives or
ORAS for OCI layout archives) and verifies the destination manifest/config/diff IDs
after upload; a target config may be reordered or omit null optional fields but
its ordered rootfs diff IDs and remaining semantics must match. Before Helm or
Helmfile installation, Kod verifies the target digest still matches the recorded
target identity and fails before installation on mismatch. This applies to
`.kodpkg`/`.kodoci` deploys and `.kodapp` records; `.kodapp` deployment requires
`skopeo` and read-only registry inspection (no write credentials). Packages and
`.kodapp` records without `digests` metadata (including v0.3.0 and v0.4.0
records) are rejected under the v0.5.0 fail-closed policy; re-create them with
Kod 0.5.0.

## Unsupported platform images

Container images with no manifest for the target OS/architecture fail packaging
unless Kod can prove they are intentionally not applicable to this target.
Kod renders packaged chart workloads and inspects pod scheduling constraints
(`nodeSelector` and required `nodeAffinity`, including `kubernetes.io/os` and
`beta.kubernetes.io/os`). If at least one rendered workload references the image
and every such reference is constrained to another OS, Kod records the image in
the package's `skippedContainers` list with a warning, marks matching hints as
`skipped`, excludes it from required-archive checks and populate copies, and
does not render local-registry overrides for it. If any workload reference is
unconstrained or allows the target OS, packaging fails unless
`--wrong-arch-warn-only` is supplied, which records the image as skipped.
Detection matches rendered image references and scheduling constraints, never
image names or keywords. Normal packaged containers must always have a resolved
digest; other inspection or copy failures fail packaging. All Helm chart
dependencies remain packaged because deploy-time values can enable them.

## Runtime preconditions for populate and deploy

Beyond input validation, Kod checks runtime preconditions before copying images or
installing a chart:

- **Registry login:** `populate` and `.kodpkg`/`.kodoci` `deploy` run
    `skopeo login --get-login <registry>` before unpacking or copying. A missing or
    expired login fails with the registry and a `skopeo login` hint; no image copy
    is attempted.
- **Missing package images:** before any copy, every container listed in
    `kod-package.yaml` must have its packaged archive under `containers/`. A missing
    archive fails with the image reference and expected path; `populate` and
    `.kodpkg`/`.kodoci` `deploy` do not partially copy or invoke Helm. `.kodapp`
    local overlay and metadata references are validated during extraction.
- **Target registry:** `-r/--registry` is required for `populate` and for
    `.kodpkg`/`.kodoci` `deploy`; preflight validation rejects a missing registry before
    unpacking or copying. `.kodapp` deploy remains registry-optional because images
    are already populated.
- **Namespace permission:** when a deploy will install with Helm (not
    `--no-install`), Kod runs `kubectl get namespace <namespace>` and, if it does not
    exist, `kubectl auth can-i create namespaces`. If the namespace is missing and
    the account cannot create it, deploy fails before unpack/copy/Helm with an
    actionable message. If creation is allowed, Helm's existing `--create-namespace`
    behaviour creates it. `--no-install` skips this cluster check.

These checks fail non-zero without side effects (no partial registry copy or Helm
attempt). `kod oci push`/`pull` retain their existing ORAS availability and
registry error propagation; ORAS authentication failures are outside this
precondition layer.

## Ordering and side effects

The preflight order is:

1. Required value, extension, path, URL/reference, name and option validation.
2. External tool availability (`skopeo`, `helm`, and `oras` for `--oci` / registry
    `oci` operations).
3. Local archive/wrapper validation and metadata reading (`kod-package.yaml`,
    `.kodapp` metadata and local overlay).
4. Side effects (registry login/copy, archive creation or Helm installation).

A failure in step 1 returns before any `skopeo`, `helm`, ORAS push/pull command or
archive write. In particular, an invalid `package --oci` invocation fails before
any image copy or `.kodpkg`/`.kodoci` output, and OCI pack/push/pull validate the
package path, output path, architecture, registry references and registry config
before invoking ORAS. Shared OCI reference, architecture and registry-config
validation is reused from the `internal` OCI code rather than reimplemented in the
command layer.

Table-driven tests for each command live in `cmd/validation_test.go`; the OCI input
ordering test is in `internal/oci_test.go`.
