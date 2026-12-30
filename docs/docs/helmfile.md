# helmfile support

Helmfile support is planned for v0.4.0; it is not yet supported in Kod 0.3.0. With
[helmfile](https://helmfile.readthedocs.io/) you will be able to define the order
and default configuration of multiple Helm charts to install.

The Helm charts within a helmfile can be installed in different Kubernetes namespaces,
and can even be installed with different settings multiple times. This is particularly useful
to configure complex software installation such as Istio Ingress and Egress gateway deployments, 
which deploy the same chart with subtly different configuration.

## Packaging a helmfile as a kod package

Not yet supported; planned for v0.4.0.

## Installing a helmfile kod package

This is the same as installing a helm chart itself, except your values files are now helmfile values file
overrides and not individual chart values overrides.

Not yet supported; planned for v0.4.0.

## Next steps

You can now:-

- Read other [Command Examples](reference/examples.md)