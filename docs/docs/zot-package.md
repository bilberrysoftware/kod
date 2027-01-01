# Offline Zot registry package

`kod package-zot` builds a Linux Ubuntu amd64 offline package for the [Zot](https://zotregistry.dev/) OCI registry. The package carries the Zot server (`zot`) and CLI (`zli`), a generated Zot configuration template, an `install.sh`, manifest and licence metadata. Certificates and private keys are generated or supplied on the target host and are never embedded in the archive.

## Supported platform

The package is **Linux Ubuntu amd64 only**. Other operating systems and architectures fail before any download or copy. The target host needs `openssl` with ECDSA P-521 support and `systemd`.

## Packaging

```shell
kod package-zot
```

By default the pinned Zot `v2.1.24` server and CLI are downloaded from the upstream GitHub release, verified against `checksums.sha256.txt` and inspected as ELF64 x86-64 binaries. The default output is `./kod-zot-<kod-version>-linux-amd64.tar.xz`.

| Flag | Purpose |
| --- | --- |
| `--local` | Resolve `zot` and `zli` from local `PATH`; no network access |
| `--zot PATH`, `--zli PATH` | Use explicit local ELF linux-amd64 binaries |
| `--format` | `tar.xz` (default), `tar.gz` or `tgz` |
| `-o`, `--output` | Output archive path |

The archive layout is:

```text
kod-zot-<kod-version>-linux-amd64/
  kod-zot.yaml
  install.sh
  bin/zot
  bin/zli
  config/zot-config.json.template
  licences/zot/LICENSE
  sbom/kod-kod-zot-<version>.spdx.json
  kod-sumfile.json
```

Beside the archive Kod writes `<archive>.sha256`, `<archive>.sig.json` and
`<archive>.sbom.sig.json`; see [Supply-chain integrity and signing](reference/supply-chain.md).
Kod-generated Zot archives in any existing `--format` carry the same metadata
and verify as Kod-signed; `.tar.xz` remains the standard output.

`unpack-zot` and `deploy-zot` verify the outer `.sha256`, archive signature,
`kod-sumfile.json`, SBOM signature/schema and recorded signature algorithm before
extracting or running `install.sh`. Zot archives always require `kod-zot.yaml`
and `kod-zot-` metadata; there is no generic external Zot fallback, and missing
or invalid metadata fails closed. `kod verify -p` supports Kod-generated Zot
archives.

`kod-zot.yaml` records the pinned Zot version, server/CLI source URLs and checksums, verification flags, binary SHA-256 values, default config paths and licence metadata. No certificates, private keys, htpasswd files or credentials are included.

## Unpacking and deploying

```shell
kod unpack-zot -p ./kod-zot-v0.5.0-linux-amd64.tar.xz -o ./inspect
sudo kod deploy-zot -p ./kod-zot-v0.5.0-linux-amd64.tar.xz
```

`unpack-zot` extracts without executing anything using the same safe tar-family rules as `package-tools` (Unix `tar`, rejecting traversal, absolute paths, links, special files, duplicates and unsafe permissions). `deploy-zot` extracts to a private temporary directory and runs only the validated regular executable `install.sh`. Kod never invokes `sudo` automatically; run as root or with `sudo`.

Defaults: binary prefix `/usr/local`, listen `127.0.0.1:5000`, config `/etc/zot`, data `/var/lib/zot`, TLS directory `/etc/zot/tls`. Wildcard listens (`0.0.0.0`, `::`, `*`) are rejected. Zot runs as the `zot` system user under a hardened `zot.service` systemd unit.

| `deploy-zot` flag | Purpose |
| --- | --- |
| `--prefix DIR` | Binary install prefix (default `/usr/local`) |
| `--listen ADDR`, `--port PORT` | Listen address/port (default `127.0.0.1:5000`) |
| `--config-dir DIR`, `--data-dir DIR`, `--tls-dir DIR` | Config, storage and managed TLS directories |
| `--san DNS\|IP` | Additional certificate SAN (repeatable) |
| `--cert FILE`, `--key FILE` | Operator-supplied certificate/key paths (used directly) |
| `--htpasswd FILE` | htpasswd file; required for non-loopback listens |
| `--validity-days N` | Generated leaf certificate validity (default 825) |
| `--regenerate-cert` | Explicitly replace an invalid/expired/mismatched managed pair |
| `--upgrade` | Explicitly replace managed config/unit and restart Zot, preserving data and valid certificates |

## TLS certificates

- By default `install.sh` generates a local ECDSA P-521 (`secp521r1`) CA valid for 3650 days and a server leaf valid for 825 days, signed with SHA-512.
- Required SANs are `localhost`, the detected hostname (short and FQDN), `127.0.0.1`, the configured listen IP when applicable, and any `--san` values.
- File permissions: TLS directory `0750 root:zot`, `ca.key` `0600 root:root`, `server.key` `0640 root:zot`, certificates `0644 root:zot`. Private keys are never world-readable.
- A valid matching P-521 pair covering the required SANs is reused unchanged on a second deploy. An invalid, expired, mismatched or non-covering pair fails clearly and requires explicit `--regenerate-cert`; a valid pair is never silently overwritten.
- `--cert`/`--key` use operator-supplied paths directly after checking regular files, readability by the `zot` user, key permissions, certificate/key match, expiry and SAN coverage. A custom certificate that is not P-521 is warned about; a SAN mismatch fails.
- The generated CA is **not** added to the OS trust store. `install.sh` reports the CA path (`<tls-dir>/ca.crt`) so clients can be configured explicitly (for example skopeo `--cacert` or OS/containerd trust configuration).

## Authentication

Zot listens on loopback with anonymous access by default. Any non-loopback listen requires `--htpasswd FILE` with a valid non-empty htpasswd file. The installer copies it to `<config-dir>/htpasswd` with mode `0640 root:zot` and configures `http.auth.htpasswd.path`.

There is **no fixed or default Zot administrator username or password** in the package, installer, docs or examples. Credentials must be supplied explicitly by the operator. The installer is non-interactive and fails clearly when authentication is required but no htpasswd file was supplied; it never prints or logs htpasswd contents.

## Upgrade, uninstall and cleanup

- Re-running `install.sh` or `deploy-zot` with a valid certificate pair and matching config/unit reuses them without changing data.
- If the managed config, htpasswd or systemd unit differs, the installer refuses to overwrite unless `--upgrade` is supplied. `--upgrade` backs up the replaced files before installing the new versions and preserves the data directory and valid certificates.
- `install.sh --uninstall` stops/disables `zot.service`, removes the managed unit and reloads systemd while preserving `/etc/zot` and `/var/lib/zot`.
- `install.sh --uninstall --purge` additionally removes managed config, TLS material, data and the `zot` service user. This is destructive and explicit.
- The installer prints the service status command; no generated CA is added to the OS trust store.

## Configuration defaults

The rendered `/etc/zot/config.json` uses:

```json
{
  "storage": { "rootDirectory": "/var/lib/zot" },
  "http": {
    "address": "127.0.0.1",
    "port": 5000,
    "tls": {
      "cert": "/etc/zot/tls/server.crt",
      "key": "/etc/zot/tls/server.key"
    }
  },
  "log": { "level": "info" }
}
```

An `http.auth.htpasswd.path` block is added when `--htpasswd` is supplied. TLS is always enabled; there is no TLS-off mode or verification bypass.
