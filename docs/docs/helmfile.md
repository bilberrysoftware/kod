# helmfile support

Helmfile support is planned for v0.4.0; full packaging and deploy support is not
yet implemented. With [helmfile](https://helmfile.readthedocs.io/) you will be able
to define the order and default configuration of multiple Helm charts to install.

## Prerequisites (planned v0.4.0)

The external Helmfile CLI is required on `PATH`. The documented tested minimum is
**Helmfile 1.0.0** (the preflight has been validated against 1.0.0 and 1.10.0).
Kod never downloads Helmfile or Helm plugins automatically. Once Helmfile input
paths are enabled, a missing or older Helmfile CLI will fail fast with an
installation and minimum-version hint before any package or deploy side effects.

The Helm charts within a helmfile can be installed in different Kubernetes namespaces,
and can even be installed with different settings multiple times. This is particularly useful
to configure complex software installation such as Istio Ingress and Egress gateway deployments, 
which deploy the same chart with subtly different configuration.

## Packaging a helmfile as a kod package

Not yet supported; planned for v0.4.0.

## Installing a helmfile kod package

This is the same as installing a helm chart itself, except your values files are the
Helmfile overrides file rather than individual chart values overrides. Release names
and namespaces come from the Helmfile, so `-d` and `-n` are not used to override them.

Not yet supported; planned for v0.4.0.

## Next steps

You can now:-

- Read other [Command Examples](reference/examples.md)