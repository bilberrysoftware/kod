# Non-interactive CI mode

Kod provides a global `--ci` flag for automation. It never prompts, never attaches a terminal to subprocesses and fails fast with an actionable error when required credentials or configuration are missing. Default behaviour without `--ci` is unchanged.

```shell
kod deploy --ci -p /tmp/kod-demo-1.0.0-linux-amd64.kodpkg -d demo -n demo -r https://registry.example.test -s demo-pull
```

`--ci` is a persistent root flag inherited by every command. It is accepted as a no-op by commands with no interactive steps (`version`, `completion`, `generate`, local unpack/inspect commands, `package-tools`, `package-zot`).

## What CI mode guarantees

- Every external subprocess receives closed/nil stdin (`/dev/null`), including `skopeo`, `helm`, `kubectl`, `helmfile`, `oras`, `tar` and `bash -c` wrappers.
- No fake or default credentials are used, no passwords or credentials are added to command lines, and TLS verification or registry permission checks are not weakened.
- Missing prerequisites fail fast with a message naming what to preconfigure. Credential contents are never printed or logged.
- Generated tools/Zot `install.sh` hooks receive `KOD_CI=1` and closed stdin; they accept `--ci` as a no-op. Arbitrary third-party `deploy-tools` scripts receive the same environment/stdin contract but no new argv flags, so older scripts are not broken.

## Preconfigure credentials and configuration

Configure authentication before running with `--ci`; Kod will not prompt for it:

- **Skopeo:** run `skopeo login <registry>` beforehand or provide the auth file (`REGISTRY_AUTH_FILE`/existing auth config). `kod deploy`/`kod populate` preflight target-registry login with `skopeo login --get-login`; package-time source registry access relies on preconfigured credentials or public sources.
- **Helm:** preconfigure Helm repository/OCI registry credentials (`helm registry login` or Helm repository config) and, for cluster installs, `KUBECONFIG` with non-interactive credentials.
- **kubectl:** provide `KUBECONFIG` and non-interactive credentials. Exec credential plugins must not prompt.
- **Helmfile:** preconfigure Helm/Helmfile repository credentials and `KUBECONFIG`; Kod already uses `--skip-deps --skip-refresh --concurrency 1`.
- **ORAS:** preconfigure `oras login` or pass `--registry-config` where supported.
- **`--create-secret`:** provide the Docker config file (`~/.docker/config.json`) containing registry credentials; Kod will not create credentials.
- **`deploy-tools`/`deploy-zot`:** generated install scripts are non-interactive and receive `KOD_CI=1`; third-party scripts must be non-interactive or inspect `KOD_CI`.

## Limitations

Kod cannot suppress prompts from an external tool that reads `/dev/tty` directly or from an interactive credential plugin/helper. In CI mode those must be configured to run non-interactively; Kod provides closed stdin and fails rather than prompting. Kod does not bypass authentication or TLS checks to avoid prompts.

## Completion and help

The global `--ci` flag appears in `kod --help` and command help; shell completion includes it automatically.
