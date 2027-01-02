# Supply-chain integrity and signing

Kod 0.5.0 adds fail-closed supply-chain integrity to package creation and use:

- SPDX 2.3 JSON SBOMs inside packages;
- an internal `kod-sumfile.json` covering every archive file except itself;
- an outer `<archive>.sha256` sidecar for `.kodpkg`, `.kodoci` and `.kodapp`;
- signed archive and SBOM statements using detached `<archive>.sig.json` and
    `<archive>.sbom.sig.json` sidecars.

There is no legacy or unsigned acceptance mode. Packages missing the sumfile,
sidecars, signatures, SBOM or recorded signature algorithm fail verification.
The old `--allow-legacy`/`KOD_ALLOW_LEGACY` and `--require-signatures` escape
hatches are deliberately not provided.

**Important compatibility notice:** v0.3.0 and v0.4.0 packages created without
the new integrity metadata cannot be read, deployed or destroyed by Kod 0.5.0.
Users must re-package those archives with Kod 0.5.0 (or remain on the older Kod
release for them); there is no compatibility exception or opt-in bypass.

## Signing host prerequisites

Signing uses the OpenSSL CLI and verifies its actual sign/verify capability
before producing output. OpenSSL 3.5.5 or later is required for the default
`p521+ml-dsa87` scheme (ML-DSA-87 uses `openssl pkeyutl -sign -rawin`; ECDSA
uses `openssl dgst -sha512 -sign` or `-sha384 -sign`). Missing or unsupported
OpenSSL fails before any package is written and lists the supported schemes.
PR CI stays hermetic and does not download OpenSSL; on runners without OpenSSL
3.5.5+ the OpenSSL-dependent signing tests are skipped, while local/release
signing verification requires OpenSSL 3.5.5+ on PATH.

Building Kod requires Go 1.27 or later because verification uses the standard
library `crypto/mldsa` package. Verification is pure Go, offline and
zero-subprocess, including `--output-commands-only` mode. Supported platforms
follow Kod's release matrix (Linux amd64/arm64 and macOS arm64).

**FIPS caveat:** `crypto/mldsa` is unavailable when building with the FIPS
140-3 Go Cryptographic Module v1.0.0. This is not a FIPS validation claim;
sites requiring a validated module must assess the toolchain separately.

## Signature algorithms

The default signature algorithm is `p521+ml-dsa87` (ECDSA P-521/SHA-512 plus
ML-DSA-87). Signing commands accept `--signature-algorithm` with one of:

| Value | Signed algorithms |
| --- | --- |
| `p521+ml-dsa87` (default) | `ecdsa-p521-sha512`, `ml-dsa-87` |
| `p521` | `ecdsa-p521-sha512` |
| `p384` | `ecdsa-p384-sha384` |
| `p384+ml-dsa87` | `ecdsa-p384-sha384`, `ml-dsa-87` |

`p384` and `p384+ml-dsa87` are explicit non-default alternates for
constrained-verifier scenarios and carry a lower classical security margin
than the `p521+ml-dsa87` default. Only an explicit `--signature-algorithm`
selection uses them, and trust anchors must declare the corresponding
`acceptedAlgorithms` set.

P-256, P-256+ML-DSA, RSA and all other values are rejected with the allowed
list. The chosen identifier is recorded in `kod-package.yaml`,
`kod-app.yaml`, `kod-tools.yaml`, `kod-zot.yaml`, the SBOM generation context,
the signed statement and the signature envelope. Verifiers read the recorded
algorithm and fail if it is unsupported or does not match the signed statement;
they never downgrade to a weaker scheme.

Signing commands are `kod package` (chart and Helmfile), `kod package-tools`,
`kod package-zot` and `kod populate`. `kod oci pack` signs the outer `.kodoci`
using the signature algorithm recorded in the input package.

## Signing keys and trust anchors

Private keys stay on the signing host outside archives and repositories. Kod
accepts only unencrypted PKCS#8 PEM key files with mode `0600`, referenced by
path environment variables (never key contents or passphrases in arguments or
environment values):

- `KOD_SIGNING_IDENTITY` — signer identity recorded in statements;
- `KOD_SIGNING_KEY_P521_FILE` — P-521 private key for `p521+ml-dsa87` and `p521`;
- `KOD_SIGNING_KEY_P384_FILE` — P-384 private key for `p384` and `p384+ml-dsa87`;
- `KOD_SIGNING_KEY_MLDSA87_FILE` — ML-DSA-87 private key for hybrid schemes.

Verification requires an external trust-anchor file supplied with the root
persistent `--trust-anchor FILE` flag or `KOD_TRUST_ANCHOR_FILE`. There is no
built-in anchor and no network/keyless fallback. A trust anchor is strict YAML:

```yaml
format: kod-trust-anchor
formatVersion: "1"
signers:
  - identity: "Bilberry Software Ltd"
    validFrom: "2026-01-01T00:00:00Z"
    validUntil: "2028-01-01T00:00:00Z"
    roles:
      - name: archive
        acceptedAlgorithms: ["ecdsa-p521-sha512", "ml-dsa-87"]
      - name: sbom
        acceptedAlgorithms: ["ecdsa-p521-sha512", "ml-dsa-87"]
    keyIdP521: "sha256:<spki>"
    publicKeyP521: "-----BEGIN PUBLIC KEY-----\n..."
    keyIdP384: "sha256:<spki>"
    publicKeyP384: "-----BEGIN PUBLIC KEY-----\n..."
    keyIdMLDSA87: "sha256:<spki>"
    publicKeyMLDSA87: "-----BEGIN PUBLIC KEY-----\n..."
```

Key IDs are recomputed from SPKI DER and must match. Role `acceptedAlgorithms`
must match the signed statement's `requiredAlgorithms` exactly; supported sets
are `["ecdsa-p521-sha512","ml-dsa-87"]`, `["ecdsa-p521-sha512"]`,
`["ecdsa-p384-sha384"]` and `["ecdsa-p384-sha384","ml-dsa-87"]`.

Anchor validity is evaluated at verification time in UTC: expired or
not-yet-valid anchors fail closed, and the statement creation time must lie
inside the anchor validity window. The anchor bundle is operator-distributed
trust-on-install; deployment tooling should pin its SHA-256 out of band. For
key compromise, remove or replace the compromised anchor, re-sign/re-release
affected packages under a new signer/key set, and distribute the new anchor to
every verifier including air-gapped sites.

## Artifacts and verification order

For `.kodpkg` and `.kodapp` the archive contains `sbom/kod-<name>-<version>.spdx.json`
and `kod-sumfile.json`. Beside the archive are `<archive>.sha256`,
`<archive>.sig.json` and `<archive>.sbom.sig.json`. The archive signature covers
the final archive bytes; the SBOM signature covers the exact embedded SBOM
bytes; both must use the same signer identity, key set and algorithm.

The sumfile lists every regular archive file except itself, including the SBOM,
with SHA-256, size and type (`file`). Symlinks, directories, devices and other
non-regular entries are rejected fail-closed in sumfile generation, archive
inspection and verification. The SBOM root package checksum is
a payload-tree hash excluding the SBOM, sumfile and signatures, avoiding
circularity. SBOM files record payload hashes and components; unknown fields
are `NOASSERTION` with explicit known-unknown comments.

For `.kodoci`, the inner `.kodpkg` has its own SBOM and sumfile but no embedded
standalone signature sidecars. The outer `.kodoci` archive adds `kod-sumfile.json`
covering the OCI layout (`oci-layout`, `index.json`, blobs) and is signed with
outer `.sha256`, `.sig.json` and `.sbom.sig.json` sidecars. The outer signature
is authoritative. `kod oci unpack` verifies the outer wrapper, extracts the
exact inner `.kodpkg` without sidecars and warns that the extracted inner
package is not standalone verifiable or deployable under the fail-closed
policy; use the `.kodoci` or re-sign the inner package from a trusted source.

`kod package-tools` and `kod package-zot` now also write `kod-sumfile.json`,
outer `<archive>.sha256` and the archive signature using the same signed-archive formats.
`unpack-tools`, `deploy-tools`, `unpack-zot` and `deploy-zot` verify all
artefacts before extraction or `install.sh` execution; `kod verify -p` supports
Kod-generated tools/Zot archives. Zot always requires Kod metadata and fails
closed if missing. Generic external tools archives containing `install.sh` with
no Kod metadata (generic external tools archives) warn and continue with safe
extraction only, are never treated as Kod-signed, and are reported as not
Kod-signed by `kod verify -p` (non-zero). An entirely unmarked `install.sh`
archive could be a stripped Kod archive and is only warned about, not verified.
Any Kod manifest/prefix/sumfile/SBOM/sidecar marker forces the strict Kod path
with no downgrade. Packaging still supports the existing `--format`
values; every Kod-generated tools/Zot archive carries the same metadata and
verifies, with `.tar.xz` as the standard output.

`kod verify -p FILE` performs read-only verification and reports the algorithm,
sidecar, archive signature, signer, sumfile and SBOM checks. It supports
`.kodpkg`, `.kodoci`, `.kodapp` and Kod-generated tools/Zot archives. `kod deploy`,
`kod destroy`, `kod unpack`, `kod populate`, `kod oci inspect`, `kod oci unpack`,
`kod oci pack` and `kod oci push` verify inputs before mutation. With
`--output-commands-only`, verification is pure-Go and read-only before any
command is printed; no subprocess is executed and no staging or output is
written on failure.

If an already-extracted working directory is missing regular files listed by a
verified sumfile, Kod may re-extract only those missing files and re-verify; it
never overwrites a mismatching file and never repairs tampered files, the
sumfile or signatures. Packaging materialises dependency symlinks into regular
files before sealing the archive.
