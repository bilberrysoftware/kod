# Offline tools bundle

Kod needs several external command-line tools when packaging and deploying. `kod package-tools` builds a self-contained archive of those tools for an offline or air-gapped site, and `kod unpack-tools` / `kod deploy-tools` inspect or install it without network access.

## Supported platforms

| Platform | Status |
| --- | --- |
| `linux-amd64` | Default and first-class |
| `linux-arm64` | Supported (Raspberry Pi OS / Ubuntu arm64) |
| `darwin-arm64` | Supported (macOS Apple silicon) |

Other combinations fail before any download or copy. `bash`, `tar` and xz support are documented operating-system prerequisites, not bundled binaries.

## Packaging tools

By default `package-tools` downloads the latest supported Helm 3, helmfile, kubectl and ORAS binaries for the target platform, verifies their upstream SHA-256 checksums, and records exact versions, source URLs, checksums and licence metadata in the archive.

```shell
kod package-tools
```

The default output is `./kod-tools-<kod-version>-<os>-<arch>.tar.xz`. Use `--format` for `tar.gz` or `tgz`, and `-o`/`--output` to choose the file.

| Flag | Purpose |
| --- | --- |
| `--os`, `--arch` | Target platform (defaults: host OS and architecture; `linux-amd64` is primary) |
| `--local` | Resolve every required tool from local `PATH`; no network access |
| `--extras PATH\|NAME` | Add local-only extra tools; repeatable; remote URLs are rejected |
| `--format` | `tar.xz` (default), `tar.gz` or `tgz` |
| `-o`, `--output` | Output archive path |

`skopeo` does not publish binary release assets, so it is resolved from local `PATH` with a warning and recorded as `source: local`. `kod` uses the running executable when the target platform matches; otherwise it uses a target-platform `kod` from `PATH`. Kod releases are not downloaded.

With `--local`, all required tools are copied from local `PATH` without network access. `--extras` is always local-only and accepts a local file path or a locally resolvable tool name. Licence sidecars (`<tool>.LICENSE`, `<tool>.LICENSE.txt`, `<tool>.NOTICE`) are copied when present. Tools with differing or unknown licences are still packaged, with warnings and licence metadata recorded for later SBOM work.

## Archive layout and manifest

```text
kod-tools-<kod-version>-<os>-<arch>/
  kod-tools.yaml
  install.sh
  bin/
    helm
    helmfile
    kubectl
    oras
    skopeo
    kod
    <extras>
  licences/
    <tool>/
      LICENSE
      NOTICE*
  sbom/kod-kod-tools-<version>.spdx.json
  kod-sumfile.json
```

Beside the archive Kod writes `<archive>.sha256`, `<archive>.sig.json` and
`<archive>.sbom.sig.json`; see [Supply-chain integrity and signing](supply-chain.md).
Kod-generated archives in any existing `--format` (`tar.xz` default, `tar.gz`,
`tgz`) carry the same metadata and verify as Kod-signed; `.tar.xz` remains the
standard output.

`unpack-tools` and `deploy-tools` verify the outer `.sha256`, archive signature,
`kod-sumfile.json`, SBOM signature/schema and recorded signature algorithm before
extracting or running `install.sh`. A Kod-generated archive with missing,
malformed or invalid metadata fails closed. A generic external tar-family
archive containing `install.sh` with no Kod metadata (S02 compatibility) prints
a warning and continues with safe extraction only; it is not treated as
Kod-signed. An entirely unmarked `install.sh` archive could be a stripped Kod
archive and is only warned about, not verified. Any Kod manifest/prefix/sumfile/
SBOM/sidecar marker forces the strict Kod path with no downgrade. `kod verify -p`
supports Kod-generated tools archives and reports generic external archives as
not Kod-signed (non-zero exit).

`kod-tools.yaml` has `format: kod-tools`, `formatVersion: "1"`, a `platform` block, `signatureAlgorithm`, and a `tools` list. Each tool records its name, required flag, exact version, source (`download`, `local`, `self` or `extras`), source URL/checksum where applicable, verification flag, archive path, SHA-256, licence, licence files, warnings and optional signature metadata URLs. Top-level `licences.detected` and `licences.warnings` summarise the bundle.

Downloads must match the upstream SHA-256 checksum or packaging fails. No credentials or secrets are embedded.

## Unpacking and deploying

```shell
kod unpack-tools -p ./kod-tools-v0.5.0-linux-amd64.tar.xz -o ./inspect
kod deploy-tools -p ./kod-tools-v0.5.0-linux-amd64.tar.xz --prefix /opt/kod-tools
```

`unpack-tools` detects the archive format from its contents (`tar.xz`, `tar.gz`, `tgz` or plain tar) and extracts it without executing anything. `deploy-tools` extracts to a private temporary directory and runs only the archive's regular executable `install.sh` with the extracted root as its working directory. Both commands reject path traversal, absolute paths, symlinks, hard links, special files, duplicate entries, setuid/setgid bits and world-writable files.

Archives containing `install.sh` at the root, or inside a single top-level directory, are accepted. Kod's own archives also require the validated `kod-tools.yaml` manifest.

`install.sh` is POSIX `sh`, performs no downloads, requires no `sudo` and never prompts. It accepts `--prefix DIR` or the `PREFIX` environment variable (default `/usr/local`), checks that the host platform matches the manifest, installs binaries into `DIR/bin` atomically with mode `0755`, installs licences into `DIR/share/doc/kod-tools/<tool>/`, and reports the installed tools and versions.

```shell
./kod-tools-v0.5.0-linux-amd64/install.sh --prefix /opt/kod-tools
```
