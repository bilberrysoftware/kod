# Reference

This section describes the available reference material:-

- [Command Examples](examples.md) for kod
- [Validated Charts](validated.md) that are known to work with kod
- [kodinfo files](kodinfo.md) for vendor-published packaging recipes
- [OCI artefact targets](oci-artefacts.md) for target layouts, chart storage, `.kodinfo` OCI artefacts and OCI-first packaging
- [Zot Commands](zot.md) Zot container registry useful commands
- [Auto Completion](completion.md) for shell auto completion support
- [Output Commands](output-commands.md) to print only the mutating commands kod will run
- [Supply Chain](supply-chain.md) security, SBOM, and package signing information
- [CI Mode](ci-mode.md) support for kod CI/CD integration

## Terminal colour and emoji

Interactive human-readable output (status lines and child-command prefixes) uses ANSI colour and
emoji only when stdout is a terminal, `TERM` is set and not `dumb`/`unknown`, and Kod is not in
`--ci`/`KOD_CI` mode or `--output-commands-only` mode. Output redirected to a file or pipe, CI
logs, `--output-commands-only` stdout, JSON, hints, SBOMs and package metadata are plain and
contain no ANSI escape sequences or emoji prefixes.

To disable decoration explicitly:

| Variable | Effect |
|----------|--------|
| `NO_COLOR` (non-empty) | Disable ANSI colour only |
| `KOD_NO_EMOJI` (non-empty) | Disable emoji only |
| `KOD_PLAIN` (non-empty) | Disable both colour and emoji |
