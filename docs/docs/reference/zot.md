# Useful zot commands

The below shows you how to install zot as your container registry.

- Follow the [install zot on bare metal instructions](https://zotregistry.dev/v2.0.0/install-guides/install-guide-linux/)
- You may need to [create your own root and intermediate Certificate Authority](https://openssl-ca.readthedocs.io/en/latest/create-the-root-pair.html) as skopeo requires a HTTPS TLS protected container registry
  - Use ECDSA with P-521 (`secp521r1`) for certificate keys; RSA and Ed25519 are not approved defaults. On each key generation stage use: `openssl ecparam -out my.key.pem -name secp521r1 -genkey -noout`
  - Fall back to P-256 (`secp256r1`) only where P-521 is unsupported by a required verifier, and record the incompatibility evidence.

## Repeatable Zot and MicroK8s test harness

The `integration-tests/kodoci/` folder in the repository contains a test and reference harness
for a local Zot registry and MicroK8s cluster used by the Kod integration tests. It is a
test/reference harness, not production deployment guidance.

- [Zot/MicroK8s setup script](https://github.com/bilberrysoftware/kod/blob/main/integration-tests/kodoci/setup-ubuntu-zot-microk8s.sh)
- [Kod `.kodoci` test runner](https://github.com/bilberrysoftware/kod/blob/main/integration-tests/kodoci/run-kodoci-tests.sh)
- [Harness README and prerequisites](https://github.com/bilberrysoftware/kod/blob/main/integration-tests/kodoci/README.md)
