# Output only mutating commands

`kod populate`, `kod deploy` and `kod destroy` support `--output-commands-only`. In this mode stdout contains only the mutating shell command lines Kod would execute, one command per line, in execution order. No registry, cluster, Helm release, secret or `.kodapp` mutation is performed, and no read-only inspection/preflight commands are emitted.

**External tar contract note:** to avoid Go xz dependencies, emit mode may invoke
read-only external `tar` subprocesses solely for internal input archive
listing/extraction/verification staging. It executes no `skopeo`, `kubectl`,
`helm`, `helmfile`, install script or other mutating command, performs no
network/registry access, writes no `.kodapp`, keeps stdout command-only and
verifies the input package before printing any command. The earlier absolute
zero-subprocess wording is superseded by this narrow read-only tar allowance.

```shell
kod populate --output-commands-only -p ./demo-linux-amd64.kodpkg -r https://registry.example.test -j kod/containers
kod deploy --output-commands-only -p ./demo-linux-amd64.kodpkg -r https://registry.example.test -d demo -n demo -s demo-pull
kod destroy --output-commands-only -p ./demo-linux-amd64.kodpkg -d demo -n demo
```

Diagnostics, warnings and validation errors go to stderr; stdout is reserved for command lines. Validation failures exit non-zero with empty stdout. The commands are shell-safe quoted but are not a generated script: there is no shebang, `set -e`, variables, loops, conditionals, functions, comments or setup logic. Review the lines and execute them deliberately yourself.

## What is emitted

- **populate:** one container copy command per packaged container: `skopeo copy docker-archive:<staging>/containers/... docker://<registry>/<project>/<repo>:<tag> --retry-times 5` for `docker-archive` images or `oras cp --from-oci-layout <staging>/containers/...:<layout-tag> <registry>/<project>/<repo>:<tag>` for `oci-archive` images. No `skopeo inspect`, login check, target verification or `.kodapp` write.
- **deploy (.kodpkg/.kodoci chart):** per-container `skopeo copy` or `oras cp --from-oci-layout` commands, namespace create/label/annotate/ownership commands, optional pull-secret command, then `helm upgrade --install ... --create-namespace` with package-time values, generated values and deploy-time `-f` values (plus `--wait` when requested).
- **deploy (Helmfile):** per-container `skopeo copy` or `oras cp --from-oci-layout` commands, namespace/secret setup, then `helmfile sync --file <staging>/helmfile/deploy-helmfile.yaml --skip-deps --skip-refresh --concurrency 1` with any `--state-values-file` overrides.
- **deploy (.kodapp):** no container copy commands; namespace/secret and Helm or Helmfile install commands only.
- **destroy:** `helm uninstall <release> --namespace <ns> --ignore-not-found` or `helmfile destroy --file <staging>/helmfile/deploy-helmfile.yaml ...`, followed by one `kubectl delete namespace -l '<full Kod ownership selector>' --wait=true`. The read-only namespace listing is not emitted.
- `--create-secret` emits `kubectl create secret docker-registry <name> --from-file=.dockerconfigjson=<absolute-docker-config-path> -n <namespace>` using the first `-s` name, matching normal behaviour. The command references the existing Docker config file; credential bytes are never printed. A missing/unreadable Docker config fails clearly before any stdout output.
- `--no-install` mirrors normal deploy: `.kodpkg`/`.kodoci` emits only the preceding container copy lines; `.kodapp` emits nothing.
- `--cleanup` emits no cleanup commands and does not remove the staging directory. `--ci` is accepted and has no additional effect; emit mode never prompts.

## Local staging directory

Some commands need files that are inside the package archive: container `.tar` archives for `skopeo copy` or `oras cp`, packaged charts/values, generated image-location values, and Helmfile's generated offline state. After all package and flag validation succeeds, emit mode creates a deterministic local staging directory:

```text
./.kod-commands/<package-name>-<package-version>-<os>-<arch>/
  charts/...
  containers/...
  helmfile/deploy-helmfile.yaml       # Helmfile packages only
  charts/<name>-<version>-values.yaml # generated values
```

Emitted commands reference absolute paths inside this directory. It contains no credentials and no `.kodapp` file. The directory is created with restrictive permissions (`0700`); package name/version/os/arch components are validated so path traversal cannot escape `.kod-commands`. The directory is recreated on a subsequent emit run for the same package/platform.

Operators should remove `.kod-commands/<package>-...` after executing or discarding the commands, and must not commit it. The staging directory is local preparation state, not a `.kodapp` or deployment output artefact.

## Operator preconditions and safety notes

- Registry credentials, `KUBECONFIG`, Helm/Helmfile repository or registry auth and ORAS/Docker config must already be configured. Emit mode performs no login checks and requires no cluster/registry connectivity; normal execution of the emitted lines needs the same context as normal Kod operations.
- Emit mode cannot query the cluster for existing namespaces. It emits deterministic `kubectl create namespace` plus label/annotate/ownership commands for each packaged `kod-namespaces.yaml` entry. If a namespace already exists, skip the create line (or the whole namespace block) to match normal deploy, which leaves existing namespaces unchanged.
- Helmfile `--create-secret` creates each unique release namespace only if it was not already emitted by the packaged namespace block, is not `default`, and was not already created for an earlier release; each unique release namespace gets one secret command.
- The optional pull-secret command is emitted before Helm/Helmfile install for deterministic safe ordering (normal chart deploy runs secret creation concurrently with Helm; Helmfile creates secrets before sync). Ensure the target namespace exists before running the secret command if it is not created by the packaged namespace block.
- `kod destroy` emits one label-selector namespace delete using the full ownership selector (`app.kubernetes.io/managed-by=kod`, `app.kubernetes.io/name=<package>`, `app.kubernetes.io/instance=<identity>`). It never matches unowned namespaces and never falls back to the package namespace list.
- Commands are POSIX single-quoted where needed, including paths, labels, annotations, selectors and `--from-file` arguments. No passwords, tokens, private keys or credential contents are emitted.
- The staging directory may contain chart templates/values from the package; review before sharing.
