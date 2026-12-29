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
- `-o/--output`: output `.kodapp` path ending in `.kodapp`; default is
  `kod-<name>-<version>.kodapp` beside the input.
- `--no-digests`: generate `kod-values.yaml` without digest overrides and record
  `values.noDigests: true`.

`populate` needs `skopeo` and registry write credentials only. It does not need
Helm, kubectl, a kubeconfig or cluster permissions.

## `kod deploy`

`kod deploy -p <file>` accepts three input types:

1. **`.kodapp`** — deploy-only path. No `-r`, `-j`, `skopeo` login or registry write
   credentials are required. The recorded registry host and project are used from
   `kod-app.yaml`. If `-r` or `-j` is supplied it must match the `.kodapp`
   metadata. `-s` and `--create-secret` remain deploy-time options and produce a
   temporary pull-secret overlay without modifying the `.kodapp`. `--no-digests`
   conflicts with a values file generated with digests unless the app was
   populated with `--no-digests`.
2. **`.kodoci`** — the validated inner `.kodpkg` is extracted temporarily and the
   existing auto-populate deploy path runs. This needs `skopeo` and registry write
   credentials.
3. **`.kodpkg`** — the existing single-command auto-populate workflow is unchanged.
   It needs `skopeo`, registry write credentials and Helm.

Package-time values files, preserved hints, custom hints and deploy-time `-f`
overrides are applied in the existing order after the generated app values file.
`kod unpack` remains `.kodpkg`/`.kodoci` only.

## `.kodapp` layout

```text
kod-app-<name>-<version>/
├── kod-app.yaml                      # authoritative versioned manifest
├── kod-package.yaml                  # unchanged source package manifest copy
├── kod-compliance-report.yaml        # unchanged copy when present
├── kod-values.yaml                   # generated Helm values with populated images
└── charts/                           # unchanged chart tree, hints and package values
```

`kod-app.yaml` uses `format: kodapp` and `formatVersion: "1"` and records package
identity/version/source `.kodpkg` digest, registry host/project, container
original-to-populated mappings and the `values.noDigests` option. Unknown formats
or unsupported format versions fail before Helm runs.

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
kod populate -p /tmp/kod-demo-1.0.0.kodpkg -r https://registry.example.com:5000 -o ./demo.kodapp

# Transfer demo.kodapp to the deployment environment, then deploy-only operator
kod deploy -p ./demo.kodapp -n mynamespace -d demo -s myregcred --create-secret

# Existing automatic workflow remains available for .kodpkg and .kodoci
kod deploy -p /tmp/kod-demo-1.0.0.kodpkg -r https://registry.example.com:5000 -n mynamespace -d demo -s myregcred
kod deploy -p /tmp/kod-demo-1.0.0.kodoci -r https://registry.example.com:5000 -n mynamespace -d demo -s myregcred
```
