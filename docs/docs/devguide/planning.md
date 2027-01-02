# Feature planning

Below are our future plans... Please
[Log an Issue on GitHub](https://github.com/bilberrysoftware/kod/issues)
if you have any strong opinions on our product direction.

Please read the [Contributions Guide](https://github.com/bilberrysoftware/kod/blob/main/contributing.md)
and the
[Code of Conduct](https://github.com/bilberrysoftware/kod/blob/main/code_of_conduct.md)
first.

## Upcoming releases

### v0.6.0 release - Ease of use enhancements, and OCI source and target repository support

- [ ] Some basic usability fixes
    - [X] Done 1 Jan 2027 — Add colour terminal and emoji support to the output in the terminal (interactive TTY only; `NO_COLOR`, `KOD_NO_EMOJI`, `KOD_PLAIN` disable paths)
    - [X] Done 1 Jan 2027 — Add --cleanup flag to package and deploy to clean up temporary folder after all operations (except unpack)
    - [X] Done 1 Jan 2027 — Add --sanitise flag to remove the internal container registry names from the helm charts and hints files, and generate our own
    - [X] Done 1 Jan 2027 — Add support for local .tgz helm chart archives for `package -c` (already delivered in 0.5.0)
    - [X] Done 1 Jan 2027 — Make `--resolve-latest-tag` enabled by default, but warn when we apply this rule to a container image; add `--no-resolve-latest-tag` opt-out
- [ ] kodinfo file support
    - [X] Done 1 Jan 2027 — Support `package -c` pointing to an external (https, github repo) or local (file) .kodinfo file - provided by chart vendors or helmfile creators to provide hints and pointers to helm charts and additional values files so we don't have to do this in our project ourselves; includes `helmfile.chartKodinfos` composition
        - Note: Maintain the old file-system based functionality so that we continue to support non-OCI registries or target environments
    - [X] Done 1 Jan 2027 — Add MYPACKAGE.kodinfo file creation advice webpage to docs site under Reference (and `kod generate kodinfo`)
- [ ] OCI artefact support
    - [X] Done on Mon 06 Apr 2026 - Add support for `oci://` URLs for helm chart archives via `package -c`
    - Note: Skopeo doesn't support remote OCI registries, so use ORAS instead. See https://oras.land/
    - See https://zotregistry.dev/v2.0.0/articles/workflow/ for an example OCI artefact workflow
    - [X] Done 1 Jan 2027 — Ensure the populate command (which is basically deploy with --no-install) targets OCI repositories not just dockerv1 (populated images continue to use OCI Distribution v2, and populated Helm charts are stored as OCI chart artefacts)
    - [X] Done 1 Jan 2027 — Store deployed/populated helm charts in a target OCI repository, if the registry supports OCI artefacts and/or helm chart storage. Note that helmfile chart refs do support oci:// style URLs, so we can rewrite these in a helmfiles state values override in our kodapp package on populate/deploy.
        - Note that this will reduce the size of a kodapp file, as we can refer to the helm charts in the deployed OCI repository as well as the container images as is currently supported
    - [X] Done on 29 Dec 2026 - Store a kodpkg in the target OCI registry directly (I.e. `populate --no-unpack`)
    - [X] Done 1 Jan 2027 — Ensure `package -c` supports a https or OCI URL to a kodinfo OCI artefact archive
        - Implies that we first add support for storing a kodinfo file as an OCI artefact
    - [X] Done 1 Jan 2027 — Switch `kod package --oci` to the default instead of legacy docker container use - use docker as fallback only, and warn when doing so. Introduce a --no-docker-fallback flag too to prevent this legacy support. (Helms users enforce OCI compliance in their workflows)
- [ ] Helm enhancements
    - [X] Done 1 Jan 2027 — Check to see if helm needs to be logged in when fetching packages, or errors due to this on `kod package` (preconfigured Helm repo/registry auth required; Kod fails fast with guidance, never prompts or logs credentials)
    - [X] Done 1 Jan 2027 — Consider adding -o option on populate/deploy to specify where in the container/artefact registry to save helm artefacts to (implemented as long-only `--helm-project PATH`, default `kod/charts`, using the OCI chart storage; `-o` remains `populate --output`)
    - [ ] Allow the specification of a version when packaging charts from a remote URL, rather than using the latest available
    - [X] Done 1 Jan 2027 — Test a --helm4 mode that uses helm v4, and see which helm charts (if any) support this (opt-in `--helm4` uses a separate Helm 4 binary; Helm 3 remains the default)
    - [ ] Test all the additional untested "popular on artifact hub" helm charts mentioned on the validated.md page summary table
    - [X] Done 1 Jan 2027 — Check that --wait is supported and works as expected, with appropriate output log messages on progress (chart `helm upgrade --install --wait` and Helmfile `helmfile sync --wait`, with progress message and default non-wait preserved)
- [ ] Helmfile enhancements
    - [X] Done 1 Jan 2027 — Move to helmfile v1.1 directly, drop older version support - actually use the new v1.10.0: https://github.com/helmfile/helmfile/releases/tag/v1.10.0 (minimum 1.10.0; package-tools pin confirmed)
    - [X] Done 1 Jan 2027 — Support for v1 features - See statements on this functionality: https://github.com/helmfile/helmfile/raw/refs/heads/main/docs/proposals/towards-1.0.md (bases, environments, templates/inherit/base defaults, gotmpl via Helmfile CLI; hooks/unsafe template functions and remote sources rejected and documented)
    - [X] Done 1 Jan 2027 — Support both inline (actual values) and external values files (filename list) for use with helm charts in a helmfile (delivered in v0.4.0)
    - [X] Done 1 Jan 2027 — Support sub helmfiles (the .helmfiles[] element in the root helmfile) (local relative helmfiles tree, offline state rewriting)
    - [X] Done 1 Jan 2027 — Support --selector to restrict what a `kod package` processes when creating a kodpkg for a helmfile. Ensure the selector is reflected in the suffix of the resultant filename (so that running the same command with different selectors doesn't overwrite the original file) (`--selector`, `-sel-<8hex>` suffix)
    - [X] Done 1 Jan 2027 — Support for dynamic helmfile templates - helmfile.yaml.gotmpl files (restricted template functions; offline resolved state)
    - [X] Done 1 Jan 2027 — Support release template metadata: https://helmfile.readthedocs.io/en/latest/writing-helmfile/#release-template-conventional-directory-structure (resolved via Helmfile CLI, local files bundled; remote sources rejected)
    - [X] Done 1 Jan 2027 — Support the --helm4 flag too, as helmfile also supports helm4 so we need to test this (Helm 4 opt-in `--helm4`, Helmfile `--helm-binary`; Helm 3 remains default)
    - [X] Done 1 Jan 2027 — Feature sweep for additional common helmfile features we should support in the package and populate and deploy commands (supported/rejected matrix documented in helmfile.md, including explicit unsupported features/template functions)
    - [ ] Search online for publishers of maintained helmfile examples that we could use for testing, and document the ones we find and test on an additional table on the validated.md page. Link to this from the main helmfile page
### v0.7.0 release - Release automation and testing

- [ ] GitHub Actions improvements
    - [ ] Ensure build badges are included in the top of the GitHub README.md file - as per Linux Foundation style norms
    - [ ] Calculate code coverage (and add appropriate badge to the README.md file) - note that this will likely be low as we're a CLI that requires external components to fully test
    - [X] Done 29 Dec 2026 - Create GitHub Actions build and CI linting check support
    - [ ] Build kod for alternative platforms and update GitHub Actions workflows and kod release artifacts accordingly
        - [ ] kod linux amd64 binary
        - [ ] kod linux arm64 (Raspberry pi and Apple Silicon) binary
        - [ ] Remove goreleaser YAML if we're no longer using it
    - [X] Done on Mon 06 Apr 2026 - via GoReleaser and GitHub Actions - Add support for GoLang builds onto multiple environments
    - [X] Done on Mon 06 Apr 2026 - via GitHub Actions instead - Push out a v1.0-rc1 release package using Concourse as a pipe cleaning exercise
        - Note: It's a manual step to tag a release, so just run Concourse tests after a commit to main but before a tagging to ensure all platforms pass before release
- [ ] linux arm64 container helm chart checks
    - [ ] Attempt to build linux arm64 kodpkg packages for existing tested helm charts, and see which ones support arm64 container variants already - document this on a docs/docs/reference/platforms.md page
    - [ ] Test building of an arm64 package-tools package (on a Pi5 or similar), including installation of the tools
    - [ ] Test building of an arm64 package-zot package (on a Pi5 or similar), including installation of the zot service and running it
    - [ ] Test deploying to microk8s (or similar) on arm64 (on a Pi5 or similar)
    - [ ] Recheck to ensure all the above still works on amd64 after any code changes are made

### v0.8.0 release - Day-two operations, supply-chain trust and interoperability

- [ ] Add first-class instance inventory and day-two commands
    - Record release name, namespace, package digest and values in use for each deployed instance
    - Add `kod list` to list deployed instances and `kod remove <instance>` to remove a specific instance
    - Build on the `.kodapp` populate/deploy record (v0.3.0)
- [ ] Add configuration replay support (e.g. `--reuse-values`) using the recorded `.kodapp`/instance values
- [ ] Add in-tool signing and verification
    - Add `kod sign` and `kod verify` with Sigstore bundle support and cosign/notation interoperability
    - Verify package and OCI manifest signatures, with a verify-before-deploy policy
- [ ] Add a machine-readable output contract
    - Add `--output json`
    - Define stable exit codes and documented failure semantics for CI/CD automation
- [ ] Add differential package support (`package --base <pkg>`) for media-only airgaps
- [ ] Validate Helm values against the chart's `values.schema.json` and warn on unknown keys
- [ ] Add multi-layer `.kodoci` support (design Option C) so chart, images and hints/values can be separate layers
    - [ ] Check to see if this will reduce storage space used when `kod populate` is ran, because the same layers are already present for the container images
- [ ] Consider optional host-side pre/post-deploy hooks in `kod-package.yaml`, with no in-cluster runtime, subject to evidence of demand
    - [ ] This could be a malware vector - we may not want to do this
- [ ] Add a consumer-facing reusable GitHub Action and CI examples (`setup-kod`, `kod deploy`)
- [ ] Publish positioning and comparison documentation ("why not uber-packages" and "Kod vs existing airgap packagers") with fair Zarf counterpoints
- [ ] Create a 'kod-tooling' container image that includes kod and deployed package-tools tools, and publish publically to GHCR, to enable CI/CD automation using kod
    - [ ] Consider if we need to use spf13/Viper for plugging in env vars or env files to kod invocations for CI/CD tool integration

### v0.9.0 release - Ensure V1 materials are ready for prime time

- [ ] Documentation work
    - [ ] Add in community required files, security procedure, etc
    - [ ] Ensure new Bilberry website is live, with a page about kod, and links to/from kod repo
    - [ ] Simplify README.md to mostly point to website, show build status, and include copyright/contributing statements and file pointers
    - [ ] Add an AGENTS.md file to the root of the GitHub repo for kod
- [ ] kod binary distribution
    - [ ] deb file creation support
    - [ ] RPM file creation support
    - [ ] arch linux package creation support
    - [ ] GitHub Actions changes to sign and sha256 the above and include in the release pipeline
- [ ] Fully review the codebase and website to discover anything glaring I've missed...

### v1.0.0 full release

- Should hopefully just be a more solid build of v0.9.0, with automated publishing
- Fix any reported bugs or missed features

### v1.1.0 release - Help chart developers to harden their helm charts

- [ ] Add support for `kod package --harden` for helm charts (and helmfiles using helm charts)
    - [ ] Inspect all deployment,job,statefulset templates' ContainerSpec and PodSpec elements and harden them with best practice after downloading the chart files
        - This does require modifying the source template, so any sources being from OCI repositories will no longer match their source SHA256 sum, so note this in the SBOM as a modification
    - [ ] In particular apply SE Linux and user/group and capabilities restrictions that often trip up deployers of helm charts
    - [ ] Detect any deliberate use of the root user and fail fast as modern k8s clusters will simply reject this
- [ ] Add `kod chart --harden` standalone command to help chart developers so this before kod gets near their chart files
    - [ ] Add a --in-place flag to modify the templates in place rather than create a mirrored directory structure (useful if they're on a Git Repo so modifying files doesn't matter for them)
- [ ] Refactoring and re-use for --harden
    - Alter this functionality so it abstracts norms into a template helper for ContainerSpec and PodSpec for best practice default values, and refer to these from the individual templates

### v1.2.0 release - Further external tools support

- [ ] Add support for artifactory URLs for helm chart archives via `--rt` flag and the `jf rt dl` command, if jf is installed
    - Also need to update the package-tools command to include --rt and the jfrog cli (Don't include it by default though)

### Descoped

- [ ] Refresh command with new version of helm charts
- [ ] Helper to install skopeo if it doesn't already exist when executing the package command (sudo apt-get update; sudo apt-get -y install skopeo)
- [ ] Consider adding support for curl/wget instead of `jf rt dl` where that CLI is not available for `kod package --rt`

## Previous releases

### v0.1.0 (Aka MVP v1.0-alpha1) - 06 Apr 2026 - Provides limited value to deploy some basic helm charts without dependencies

- [X] Invoke kod command pointing at a Helm chart (local folder for now)
- [X] Write a summary description document in a temp folder (lock file)
- [X] Package temp folder as a tar.xz archive (.kodpkg extension) (And re-use a previous temp folder)
- [X] Read a helm chart and determine the direct images required by examining the deployment variables
    - Note: Using the Bitnami chart repo as a guide to common approaches. See https://github.com/bitnami/charts/tree/main/bitnami
    - [X] Single image is easy - convention on helm create is image {repository, tag}
    - [X] Next is image {registry, repository, tag, digest}
    - [X] Support Chart.appVersion when tag isn't specified
- [X] Invoke Skopeo to fetch and package the container images, keeping their original SHA hash
    - See https://github.com/containers/skopeo/blob/main/README.md
    - [X] Add support to default back to 'latest' if it fails
- [X] Test against a variety of known helm charts - 5 working so far out of 13 tested
    - [X] Kafka strimzi operator (OCI only - cannot test yet)
        - helm install my-strimzi-cluster-operator oci://quay.io/strimzi-helm/strimzi-kafka-operator
    - [X] Bitnami Redis - WORKS
    - [X] Redis operator
        - helm repo add ot-helm https://ot-container-kit.github.io/helm-charts/
        - helm install redis-operator ot-helm/redis-operator --namespace ot-operators --set featureGates.GenerateConfigInInitContainer=true
        - redisOperator.imageName (includes registry), imageTag (blank, defaults to Chart.AppVersion)
    - [X] Nifi Kop operator - WORKS
        - https://konpyutaika.github.io/nifikop/docs/2_deploy_nifikop/2_customizable_install_with_helm
        - standard image repository and tag
    - [X] cloudnative-pg operator - WORKS
    - [X] elastic kubernetes operator
        - Strange one: image: "{{ .Values.image.repository }}{{- if .Values.config.ubiOnly -}}-ubi{{- end -}}{{- if .Values.image.fips -}}-fips{{- end -}}:{{ default .Chart.AppVersion .Values.image.tag }}"
        - Defaults tag to Chart.appVersion - was not defaulted because tag was 'null' string - FIXED
        - Also has image.fips=false by default
    - [X] Bitnami MongoDB - WORKS
    - [X] Most popular on artefact hub. See https://artifacthub.io/stats on right hand side
        - [X] kube-prometheus-stack
            - oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack
            - https://prometheus-community.github.io/helm-charts with chart kube-prometheus-stack
            - https://artifacthub.io/packages/helm/prometheus-community/kube-prometheus-stack
            - uses global.imageRegistry
            - ?.alertManagerSpec.image {registry, repository, tag, sha}
            - ?.(prometheusOperator).image {registry, repository, tag, sha}
            - ?.patch.image {registry, repository, tag, sha}
        - [X] argo-cd
            - https://github.com/argoproj/argo-helm/tree/main/charts/argo-cd
            - Uses global.image {repository (includes registry), tag}
            - Also controller.image, dex.image, dex.initImage, redis.image, redis.exporter.image, redis-ha as left too
            - redisSecretInit.image (both empty by default)
            - server.image, server.extensions.image
        - [X] cert-manager
            - https://charts.jetstack.io/cert-manager
            - Uses imageRegistry and imageNamespace
            - Also deprecated image.name image.repository and image.tag (which is commented out and non discoverable)
            - tag defaults to Chart.appVersion
        - [X] postgresql (This is Bitnami Postgresql) - WORKS
        - [X] redis (This is Bitnami Redis)
        - [X] loki
            - https://github.com/grafana-community/helm-charts/tree/main/charts/loki
            - uses global.imageRegistry
            - {loki,lokiTest,lokiCanary,gateway,write,read,backend,ingestor,distributor,querier}.image {registry, repository, tag, digest}
            - gateway.metrics.image {repository (includes registry), tag}
            - [ ] tag and digest are 'null' and not an empty string - need to validate this
                - sometimes registry and repository are null too ((write,read,backend,ingestor,distributor,querier).image)
            - PROBABLY MORE, I GAVE UP!
        - [X] keycloak (This is Bitnami Keycloak)
            - NO TAGS - Looks abandoned or moved from docker.io
        - [X] prometheus
            - OCI artefact: oci://ghcr.io/prometheus-community/charts/prometheus
            - Helm Repository: https://prometheus-community.github.io/helm-charts with chart prometheus
            - https://artifacthub.io/packages/helm/prometheus-community/prometheus
            - server.image {repository (includes registry), tag (blank, defaults to Chart.appVersion), digest (blank)
                - Note: Also checks for server.image.distroless and appends '-distroless' if it's true
- [X] Deploy a package (unpack to temp, invoke helm upgrade --install)
    - Note: Do an installation via helm template so we can verify we can replace all the image: values used in container spec
    - [X] Add unpack command to create temp folder first
    - [X] Process archive and list containers
    - [X] Execute skopeo command to upload container image
        - Turns out Skopeo requires zot to use https only for authentication and integration
    - [X] zot testing: Set up TLS cert and add to Microk8s trusted cert list so installation works, and skopeo verifies TLS
- [X] Support -r flag for the local registry base to use during deployment
    - [X] Test against an Ubuntu Service installation of zot
        - [X] Install and verify that zot is running and accessible
        - [SKIP] Add --insecure-no-verify command option for bypassing TLS server checks
            - Note that skopeo does this the other way around, so we should add --verify by default to skopeo
            - Skopeo must run against a valid https server with a valid cert - no way around it
- [X] Validate helm and kod installations are identical with the same values file (except image URL obvs)
    - [X] Bitnami Redis
        - Fails on requiring dependency in Chart.yaml
        - Bitnami Common: registry=oci://registry-1.docker.io/bitnamicharts, tag=bitnami-common
    - [X] Bitnami Postgresql
        - Same issue as above
    - [X] Bitnami MongoDB
        - Same issue as above
    - [X] Nifi Kop operator
        - Requires cert-manager
            - Error: unable to build kubernetes objects from release manifest: [resource mapping not found for name: "nifikop-webhook-cert" namespace: "default" from "": no matches for kind "Certificate" in version "cert-manager.io/v1"
            - ensure CRDs are installed first, resource mapping not found for name: "selfsigned-issuer" namespace: "default" from "": no matches for kind "Issuer" in version "cert-manager.io/v1"
    - [X] cloudnative-pg operator
        - Worked first time! Sun 06 Apr 2026 07:07
        - Still using remote container image reference - need to rewrite that in the helm chart to the local value
    - [X] Istio charts (Because I know these are standalone without dependencies)
        - [X] Download source of helm chart first - we cannot use remote chart references yet
        - [X] istio-base
            - Worked first time! Sun 06 Apr 2026 07:20
            - Still using remote container image reference - need to rewrite that in the helm chart to the local value
        - [X] istiod
            - Worked first time! Sun 06 Apr 2026 07:20
            - Still using remote container image reference - need to rewrite that in the helm chart to the local value
        - [X] istio ingress gateway
            - Worked first time! Sun 06 Apr 2026 07:23
            - Still using remote container image reference - need to rewrite that in the helm chart to the local value
        - Note: Istio won't actually find the correct container reference, as istiod dynamically injects it at runtime - We'll need to figure this out
        - Note: Egress gateway needs --set or -f support
    - [X] Turn these tests into scripts to be executed by a CD env (but that can be ran manually)
    - Might be required to get some charts working at all
- [X] Support local container images by pointing references in YAML to new internal registry
    - [X] Package: Output hints file within charts folder next to its chart CHARTNAME-CHARTVER-hints.yaml
    - [X] Deploy: Generate values file with new deployment image names and location using hints file, to CHARTNAME-CHARTVER-values.yaml in chart folder
- [X] Basics for v1.0-alpha1 release
    - [X] Add basic documentation
    - [X] Ensure docs are built and pushed to the oss.bilberrysoftware.com/kod subsite
        - Created as 'kod-website' artefact in GitHub Actions workflow
    - [X] Perform manual build and test of kod CLI ready to create Release bundle
- [X] Complete and push this version


### v0.2.0 release

- [X] Add in version CLI command support, and building of version into binary
    - Use GoReleaser - https://goreleaser.com/getting-started/intro/
    - [X] Change to use Semantic Versioning to be compatible with GoReleaser and other GoLang CLI norms
- [X] Bug container copy on package ignores other containers in same folder - E.g. docker.io - due to 'exists' check on folder instead of file
    - Was actually an incorrect error message that only showed the top level folder name - fixed to show full path to container tar file
- [X] Support helm -f / --values file flag (one or more values files) at deployment time
- [X] Invoke command on remote helm reference
    - [X] -r registry flag (this indicates a remote helm chart will be used)
    - [X] -c chart name flag
    - Note: uses helm repo add/update/save to accomplish this
    - [X] We may need to support the helm fetch flags for OCI repositories on the package command
        - Used cert-manager to test, but this package doesn't deploy due to CRDs not explicitly being added via values file
- [X] Change all exec commands to show their final output on the screen if it fails
- [X] Add a check for the helm command as this will be a prerequisite in this instance
- [X] Add deploy support for helm --wait
- [X] Ensure that the *nix TMPDIR=/some/other/folder options are being followed by os.TempDir() in GoLang - YES Obeyed
- [X] Skopeo invocation enhancements
    - [X] Stream output of skopeo copy so the user can monitor progress of the downloads
    - [X] Check for Skopeo on path before executing package command (Note that skopeo is not available on windows)
    - [X] Add --retry-times 5 flag to skopeo copy commands for resilience
    - [X] Check to see if skopeo needs to be logged in to access any of the containers mentioned (and error if so)
        - Only doing this for deploy, as we may well have anonymous access to fetch container images on package
    - [X] Fetch container info to determine digest, and save this to the container info in the package file
        - via `skopeo inspect docker://someregistry/myimagename` or oci:// URL
        - Add in SkopeoInspectResult YAML as a result type
        - [X] Works, but cannot load images without imagePullSecrets being supported, so need to do that now
            - Prefer global.imagePullSecrets over imagePullSecrets
            - Added anyway: No-one is dumb enough to default this in a chart, surely?: Ensure we add to this, rather than replace it
            - Mostly working, but still some references we're not picking up on:-
                - quay.io/prometheus/node-exporter:v1.10.2
                - registry.k8s.io/kube-state-metrics/kube-state-metrics:v2.18.0
                - quay.io/kiwigrid/k8s-sidecar:2.5.0
                - docker.io/grafana/grafana:12.4.2
                - Find out what elements these live in, and if we can reasonably detect them without a hints file
                    - They're all sub chart dependencies!
    - [X] Further image detection improvements
        - [X] Add support for cert-manager imageRegistry and imageNamespace and COMPONENT/image.name
            - Has old and new way. New way is imageRegistry/imageNamespace/{component}:image.name:{image.digest (NOT DEFINED IN VALUES.YAML) OR image.tag (NOT DEFINED IN VALUES.YAML) OR Chart.AppVersion}
            - [X] Package working
            - [X] Deploy working (Looks for ^ in hint to separate parts of Repository out among two global fields)
                - [X] Ensure sub-element search does process multiple element values (i.e. firstlevel.secondlevel.valuefield)
        - [X] Search entire tree for '.*\[iI\]mage' and sub elements (4 of top ten)
            - ArgoCD, kube-prometheus-stack
    - [X] Add subchart support
        - [X] Separate chart packaging into its own function
        - [X] Read dependency chart information
            - Required for all Bitnami charts that use the bitnami-common dependency (Redis, MongoDB are known)
            - Also needed for kube-prometheus-stack (Grafana et al)
            - Read the Chart.lock file, if present, for precise version info
            - [X] Sim link MYKOD/charts/MYCHART/charts to MYKOD/charts so we don't double-download any helm chart
                - It looks like helm pull is already creating these sub folders when pulled from an OCI repo
        - [X] Call chart packaging function recursively
        - [X] Verify all charts and containers are downloaded, if it's possible to detect them
            - [X] BUG package command is not fully populating any found containers from sub charts
        - [X] Ensure we check to see if the same chart has already been downloaded
            - [X] BUG: If oci helm chart unpack temporary folder exists, instead of not downloading and just processing the folder, it tries to redownload and fails
                - Still errors:-
                    - go run main.go package -r oci://ghcr.io/konpyutaika/helm-charts -c nifikop
                    Using chart registry: oci://ghcr.io/konpyutaika/helm-charts
                    WARNING: You are using an OCI Registry (-r) URL with a chart path (-c). Normally, you just use the full OCI URL with the -r option. We've rewritten your OCI URL to: oci://ghcr.io/konpyutaika/helm-charts/nifikop
                    Executing /usr/sbin/helm pull oci://ghcr.io/konpyutaika/helm-charts/nifikop --untar --untardir /tmp/kod-package-c182428c8065d47728e8a5736dc5d5b5ddd207d660d2bc194bd6a81a5154ef58
                    Error executing OCI helm pull: exit status 1 details: []
                    exit status 1
            - [X] BUG: Package of cert-manager fails - double download folder cert-manager/cert-manager
                - go run main.go package -r https://charts.jetstack.io -c cert-manager -f chartfiles/cert-manager/values.yaml
                - Was prefixing cert-manager twice. Moved to same logic as OCI repos
            - [X] Need to verify nifikop deploy once cert-manager is installed (requires Issuer CRD)
                - go run main.go package -r oci://ghcr.io/konpyutaika/helm-charts -c nifikop (Works first time)
                - go run main.go deploy -p /tmp/kod-nifikop-1.17.0.kodpkg -s zot -d nifi -r $REGISTRY
                - [X] Needs image.imagePullSecrets set, and this wasn't detected on package creation
                - [X] BUG: Figure out why it's not running - may needs its own default values file - Just missing its own runtime config
            - [X] Ensure subsequent runs of package without removing temporary files always runs, and doesn't break hints files or other metadata files
                - Still errors:
                    - go run main.go package -r oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack
                    Using chart registry: oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack
                    Executing /usr/sbin/helm pull oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack --untar --untardir /tmp/kod-package-303c70341f8b052810911aa419b3459dc4b447043816ead6e27470374fffb9ae
                    Error executing OCI helm pull: exit status 1 details: []
                    exit status 1
                - Due to file already existing:-
                    - /usr/sbin/helm pull oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack --untar --untardir /tmp/kod-package-303c70341f8b052810911aa419b3459dc4b447043816ead6e27470374fffb9ae
                    Pulled: ghcr.io/prometheus-community/charts/kube-prometheus-stack:83.4.0
                    Digest: sha256:073a9207738d71cd36911847711b2a2b9aecc9e1e979b8e9bb164ca937ae6cf9
                    Error: failed to untar: a file or directory with the name /tmp/kod-package-303c70341f8b052810911aa419b3459dc4b447043816ead6e27470374fffb9ae/kube-prometheus-stack already exists
        - [X] BUG: Container list creation for unique containers still produces duplicates
            - [X] Write Cucumber test harness for this
        - [X] BUG: When the skopeo inspect corrects the image tag, this isn't reflected in the saved image tar name, causing the container to not be found on installation
        - [X] BUG: Only generating hints file for main chart and windows exporter during package
        - [X] Image location override values file for main chart does not yet override subchart values during deploy
            - [X] Check that duplicate values in root hints file (grafana.image) isn't an issue on deploy
                - [X] Seems to be fine, but log a bug to fix this at some point
            - [X] Yes: Ensure deploy handles hints files with parents with long multi-element paths (should do...)
            - [X] BUG: packagedImage tag value appears to be being used in values instead of actual downloaded tag - likely due to container fetch fallback rules not being reflected in HintsFile (correctly)
            - [X] BUG: Something in kube-prometheus-stack is causing hint to not be found for:-
                - image: registry.k8s.io/kube-state-metrics/kube-state-metrics:v2.18.0
                - image: quay.io/prometheus/node-exporter:v1.11.1
                - Note: This now works, but the default values file results in a broken installation! See https://oneuptime.com/blog/post/2026-02-09-kube-prometheus-stack-grafana/view
                - [X] BUG: container map always has source data, but hints now has target data, and so versions are not found
            - [X] BUG: When version and digest are both present (all the time now that package populates it), the URL is invalid for fetching
                - I think you need either the digest or the tag, not both
                - We need to ideally default to digest, assuming they are the correct digest values
                - Change made, but didn't affect kube-prometheus-stack prometheus-node-exporter pod as that chart does not handle both tag and digest being present
                    - We'll have to create a hints file for kube-prometheus-stack that removes the prometheus-node-exporter.image.tag value (set to "")
        - [X] BUG: Missing container image on disc causes deploy to always fail - should WARN and refer to compliance warnings file
        - [X] Change temp folder to kod-deploy for deploy and kod-package for package so they don't overlap when testing on the same machine
            - [X] Double check that kod package doesn't put '-package-' in the final package filename
        - [X] Check through deploy and helm invocation to see how it finds the helm chart reference locally if cached
            - Uses a lockfile - we need to write that
            - Update lockfile (rename to Chart.lock.orig), and generate our own with the new OCI chart URLs
            - No need as we're using symlinks to link to the correct version
    - [X] Add archiving and unarchiving progress reports using `archives` module (Otherwise it feels like the CLI has hung)
        - [X] Added mechanism to Unarchive, need to test (based on fi.Size() - which may be raw or archived size... TBD)
            - [X] Verify that Unarchive always printing out its progress isn't confusing. (Also used for unpacking chart tgzs during package)
            - Unpacking takes a while to start before progress of 0% is shown
            - Progress jumps from 0% to 100% with no intermediate progress points
            - ABANDONED - absolutely eats CPU cycles. This is referenced in tar file handling in the repo. May be better to use tar xf when simply unpacking
                - [X] DONE Consider using raw `tar xf FILENAME` to unpack... See if we can get a progress output too.
        - [X] Add equivalent to Archiving of the final kodpkg file
- [X] BUG: Output of long commands with \n in them such as helm upgrade --install doesn't prepend emoji on every line
- [X] Allow packaging with -f option to override default values, especially image paths to a local container registry
    - Note that this is useful where you're already copying container images from public repos to private repos, as you'll want to package those versions up, and will likely already have the values override file to specify the right container images
    - [X] NOT NEEDED YET - Consider using this with helm template to parse final output to find all container image references
        - How to reverse engineer this back into properties that can be overridden?
    - [X] Include these as CHARTNAME-CHARTVERSION-001-values.yaml and 002, 003 etc within the package
        - This is particularly useful for providing default, well known, configuration to data layer helm charts (Kafka, Nifi, elasticsearch, MongoDB et al)
        - Kept as separate files to aid in debugging and security verification of kod
    - [X] Update deploy to use these values files
    - [X] Test with cert-manager as it needs crds.enabled=true for the startupapicheck to work on helm install - make this our first built-in
- [X] Add deploy --create-secret to populate the imagePullSecret in the relevant namespace (if skopeo logged in, create from the ~/.docker/config.json)
    - [X] create this in parallel with the helm deploy, so that the user doesn't have to create the namespace manually before helm install, and so you don't have to wait for helm install --wait (as containers will fail until the NS exists)
- [X] Helm enhancements
    - [X] Add package -c support for Helm TGZ URLs without a repo. E.g. https://github.com/cloudnative-pg/charts/releases/download/cloudnative-pg-v0.28.0/cloudnative-pg-0.28.0.tgz
- [X] Add more top ten chart support
    - [X] Standalone postgres instance
        - [X] Default docker host to docker.io when its blank (required by postgres chart)
            - [X] docker.io missing from container uploaded to container registry, and in deployment URL
                - values file tagpath is blank - image.""
                - note: versionOverride instead of tag/version (Is ok because it defaults to Chart.AppVersion)
            - [X] imagePullSecrets at top level not detected - if empty, is an []interface{} not a []string
    - [X] Retest kube-prometheus-stack - Fails as node-exporter uses both tag and digest if provided, and our digests don't match the original source yet
    - go run main.go package -r oci://ghcr.io/prometheus-community/charts/kube-prometheus-stack -f chartfiles/kube-prometheus-stack/values.yaml
    - go run main.go deploy -p $TMPDIR/kod-kube-prometheus-stack-83.6.0.kodpkg -n monitoring -d kps -s zot --create-secret --no-digests -r $REGISTRY
    - [X] BUG: Package doesn't pick up global.imagePullSecrets: [] anymore and doesn't inject it into the hints file
    - BUG: Doesn't like version number and SHA in ref - but only because the sha doesn't match the one in the repo
        - Back-off pulling image "$REGISTRY/kod/containers/quay.io/prometheus/node-exporter:v1.11.1@sha256:0f422f62c15f154af8d8572b23d623aebfb10cec73a5c654d18f911f3f9df241"
        - Likely due to this:-
        - Processing container with repository prometheus/node-exporter and tag v1.11.1
            WARNING Hint has an invalid container tag. Setting to this available container tag. Reg: quay.io Repo: prometheus/node-exporter Tag: 1.11.1 -> v1.11.1
            WARNING Hint has an invalid container tag. Setting to this available container tag. Reg: quay.io Repo: prometheus/node-exporter Tag: 1.11.1 -> v1.11.1
            Executing /usr/bin/skopeo copy docker-archive:/tmp/kod-kube-prometheus-stack-83.6.0/containers/quay.io/prometheus/node-exporter/v1.11.1.tar docker://$REGISTRY/kod/containers/quay.io/prometheus/node-exporter:v1.11.1 --retry-times 5
        - [X] Packaging: kube-prometheus-stack: Requires the sha256 consistency fix before we can fix this
            - Now with --preserve-digests we get this:-
            - Executing /usr/bin/skopeo inspect docker://docker.io/library/busybox:1.37.0
                Executing /usr/bin/skopeo copy docker://docker.io/library/busybox@sha256:1487d0af5f52b4ba31c7e465126ee2123fe3f2305d638e7827681e7cf6c83d5e docker-archive:/tmp/kod-package-kube-prometheus-stack-83.6.0/containers/docker.io/library/busybox/1.37.0.tar --retry-times 5 --preserve-digests
                🚢 Getting image source signatures
                🚢 Copying blob sha256:481282afbc4304ffee4792258ea114f09e423a4a082335b30695b50310394f47
                🚢 Copying config sha256:925ff61909aebae4bcc9bc04bb96a8bd15cd2271f13159fe95ce4338824531dd
                🚢 Writing manifest to image destination
                FATA[0003] copying system image from manifest list: writing manifest: Unsupported manifest type, need a Docker schema 2 manifest
                Error running skopeo copy: exit status 1 details: Getting image source signatures
                Copying blob sha256:481282afbc4304ffee4792258ea114f09e423a4a082335b30695b50310394f47
                Copying config sha256:925ff61909aebae4bcc9bc04bb96a8bd15cd2271f13159fe95ce4338824531dd
                Writing manifest to image destination
                Trying backup approach of using tag 'latest' (Needed for many Bitnami container images)
                Executing /usr/bin/skopeo copy docker://docker.io/library/busybox:latest docker-archive:/tmp/kod-package-kube-prometheus-stack-83.6.0/containers/docker.io/library/busybox/1.37.0.tar --retry-times 5 --preserve-digests
                🚢 Getting image source signatures
                🚢 Copying blob sha256:481282afbc4304ffee4792258ea114f09e423a4a082335b30695b50310394f47
                🚢 Copying config sha256:925ff61909aebae4bcc9bc04bb96a8bd15cd2271f13159fe95ce4338824531dd
                🚢 Writing manifest to image destination
                FATA[0003] copying system image from manifest list: writing manifest: Unsupported manifest type, need a Docker schema 2 manifest
                Error running skopeo copy using latest tag: exit status 1 details: Getting image source signatures
            - [X] Workaround: Add a --nodigests flag to deploy for now, and don't do --preserve-digests?
            - Works but node-exporter is complaining (likely due to prometheus missing?):-
            - Error: failed to generate container "1a0fe2a06fccbcd901655a4c0f1e8c4bb047a7ed819181a59319604b34dede66" spec: failed to generate spec: path "/" is mounted on "/" but it is not a shared or slave mount
            - [X] This issue is documented as a node-exporter defaults problem. Have created a values files in chartfiles/kube-prometheus-stack/values.yaml and applied this on packaging to work around the issue
    - [X] Retest argo-cd
    - go run main.go package -r oci://ghcr.io/argoproj/argo-helm/argo-cd
    - go run main.go deploy -p $TMPDIR/kod-argo-cd-9.5.2.kodpkg -n cd -d myargo -s zot --create-secret -r $REGISTRY
    - [X] NIGGLE: If v1.2.3 not found, remove v rather than add another in tag for version guessing: docker://ecr-public.aws.com/docker/library/haproxy:vv3.3.7
    - [X] BUG: Package doesn't pick up global.imagePullSecrets: [] anymore and doesn't inject it into the hints file
    - [X] Retest traefik - Fails on imagePullSecrets detection
    - go run main.go package -r oci://ghcr.io/traefik/helm/traefik
    - go run main.go deploy -p $TMPDIR/kod-traefik-39.0.8.kodpkg -n traefik -d myt -s zot --create-secret -r $REGISTRY
    - LATER: Packaging: Traefik: Requires deployment.imagePullSecrets support
    - [X] Retest redis OT Operator - Fails on both image and imagePullSecrets detection
    - go run main.go package -r https://ot-container-kit.github.io/helm-charts/ -c redis-operator
    - go run main.go deploy -p $TMPDIR/kod-redis-operator-0.24.0.kodpkg -n redis-operator -d myro -s zot --create-secret -r $REGISTRY
    - LATER: Packaging: OT Redis Operator: Requires redisOperator.{imageName,imageTag (default: Chart.AppVersion),initContainerImageTag,imagePullSecrets:[]}
    - [X] Retest loki - Fails as the Chart's values.yaml doesn't produce a complete default configuration
    - go run main.go package -r oci://ghcr.io/grafana-community/helm-charts/loki
    - go run main.go deploy -p $TMPDIR/kod-loki-13.1.2.kodpkg -n loki -d myl -s zot --create-secret -r $REGISTRY
    - LATER: Packaging: loki: NIGGLE: Uses null instead of "" for global.imageRegistry (but each container has their own anyway)
    - [X] BUG: imagePullSecrets at top level was not detected
        - Because it has a global but this is NOT where imagePullSecrets sits!
    - LATER: Packaging: loki: Create values file for default basic installation
        - Error: execution error at (loki/templates/monolithic/statefulset.yaml:48:8): Please define loki.storage.bucketNames.chunks
    - LATER: Retest keycloak (if non-Bitnami and non-OLM can be found)
    - [X] Retest prometheus standalone - Deploys but node-exporter fails - needs a -f setting?
    - go run main.go package -r oci://ghcr.io/prometheus-community/charts/prometheus -f chartfiles/prometheus/values.yaml
    - go run main.go deploy -p $TMPDIR/kod-prometheus-29.2.1.kodpkg -n prometheus -d myprom -s zot --create-secret --no-digests -r $REGISTRY
        - [X] Deploy doesn't work due to below issue, but also that 3 containers have tags and digests, and digests don't match yet
        - [X] Packaging: prometheus: node-exporter error on run - needs extra -f settings on deploy:-
        - Error: failed to generate container "8266f716bd9cbc5f48d393eae5a7c675b4b5ff0aeb1f52b5f044868e320b18d7" spec: failed to generate spec: path "/" is mounted on "/" but it is not a shared or slave mount
    - [X] BUG: Packaging has two registry URLs for one container:-
        - Executing /usr/bin/skopeo inspect docker://docker.io/quay.io/prometheus/pushgateway:v1.11.2
        FATA[0001] Error parsing image name "docker://docker.io/quay.io/prometheus/pushgateway:v1.11.2": reading manifest v1.11.2 in docker.io/quay.io/prometheus/pushgateway: requested access to the resource is denied
        Error inspecting skopeo image: /tmp/kod-package-prometheus-29.2.1/containers/docker.io/quay.io/prometheus/pushgateway/v1.11.2.tar at url: docker://docker.io/quay.io/prometheus/pushgateway:v1.11.2 error: exit status 1 details:
        - Likely because it's registry is blank and we didn't check if registry path was blank instead!
        - WARNING: no version tag found for container. Defaulting to 'Chart.appVersion' for quay.io/prometheus/pushgateway
            Found container image: '/quay.io/prometheus/pushgateway:v1.11.2@' at path 'image'
            Searching for any element named '.*[iI]mage'...
            WARNING: no version tag found for container. Defaulting to 'Chart.appVersion' for quay.io/prometheus/pushgateway
        - [X] Added a more sophisticated domain name check at start of ctr.Repository if ctr.Registry == "" to prevent double domaining when there is no separate registry element
        - [X] BUG: LEADING SLASH IF NO REGISTRY THERE: - Found container image: '`/`quay.io/prometheus/pushgateway:v1.11.2@' at path 'image'
            - Caused by the possibility that registry=="" and repository STILL has a registry domain at the start of it - workaround added to imagesearch.go
            - values file for prometheus still has this in for prometheus-pushgateway:-
            - image:
                registry: ""
                repository: quay.io/prometheus/pushgateway
                tag: v1.11.2
            - hint packagedimage.registry is blank, and repository still has quay.io in it - we've not reworked it in the hint!!!
            - Found container image: '/quay.io/prometheus/pushgateway:v1.11.2@' at path 'image'
- [X] Retest personal list charts
    - [X] Retest kafka-operator
    - go run main.go package -r oci://quay.io/strimzi-helm/strimzi-kafka-operator
    - go run main.go deploy -p $TMPDIR/kod-strimzi-kafka-operator-???.kodpkg -n kafka-operator -d myko -s zot --create-secret -r $REGISTRY
    - Failed: Doesn't detect any containers
    - [X] Retest ECK operator
    - go run main.go package -r https://helm.elastic.co -c eck-operator
    - go run main.go deploy -p /tmp/kod-eck-operator-3.3.2.kodpkg -n elastic-operator -d myeo -s zot --create-secret -r $REGISTRY
    - Works and deploys operator successfully, but does not package child container images (E.g. elastic search itself)
    - LATER: Packaging: Detect container image references for eck-operator installed images (E.g. elastic search itself)
    - [X] LATER: Retest RabbitMQ Operator (if non-Bitnami can be found)
    - [X] Retest OPA Gatekeeper
    - go run main.go package -r https://open-policy-agent.github.io/gatekeeper/charts -c gatekeeper
    - go run main.go deploy -p /tmp/kod-gatekeeper-3.22.2.kodpkg -n gatekeeper-system -d mygk -s zot --create-secret -r $REGISTRY
    - LATER: Packaging: Doesn't package OPA gatekeeper correctly - doesn't detect primary image tag version
        - image: \n "": v3.22.2
    - [X] Retest Kyverno
    - go run main.go package -r https://kyverno.github.io/kyverno/ -c kyverno
    - go run main.go deploy -p /tmp/kod-kyverno-3.8.0.kodpkg -n kyverno-system -d myk -s zot --create-secret -r $REGISTRY
    - LATER: Error deploying: Error: template: kyverno/templates/config/_helpers.tpl:83:52: executing "kyverno.config.imagePullSecret" at <.registry>: can't evaluate field registry in type string
        - Looks like tagPath missing from some images
        - Looks like some imagePullSecrets are detected wrong - trailing dots instead of element paths
    - [X] LATER: Retest MongoDB (if non-Bitnami can be found)
- [X] LATER: Improve error handling and logging
    - Add in debug logging support alongside STDOUT info for humans
    - Add better error handling to invocation of helm upgrade --install as it currently hangs even without --wait, E.g. if one pod doesn't come up right
    - We can now use a cancellable golang function to do this
- [X] LATER: Consider replacing call to Unarchive for chart tgz in package so we can remove the archives module dependency entirely
    - Will mean we drop Windows support, unless they have GNU tar installed (and xz libs)
    - Alternatively, default to tar where it is available, and use the archives version as a backup alternative (extra file size overhead is minimal)
- [X] Add examples to the help output of all kod commands. E.g. chart locally, chart on OCI url etc.
- [X] Apply Linux Foundation standards to repo - code of conduct, contributing, security reporting, etc.
- [X] Later when we use ORAS: BUG: Local deployed image sha256 digest doesn't match one downloaded from source repo - do we need to use the --preserve-digests tag in skopeo copy?
- [X] Ensure deploying a chart from a folder with a subchart still works
    - i.e. ensure helm dependency update is called to populate ./charts in the helm chart
    - Tested with downloaded cert-manager as that's relatively small
    - Still packages and deploys fine (with extra cert-manager values file)
- [X] How do we know we have succeeded?
    - [X] Postgres chart
    - [X] Cloudnative Postgres operator chart (NOT Bitnami version) - https://github.com/cloudnative-pg/charts
    - [X] Cert-manager chart works (Remote chart, non-standard image location)
    - imageRegistry, imageNamespace and image.name, weirdly, OR image.repository to override ALL THREE
    - go run main.go package -r https://charts.jetstack.io -c cert-manager -f chartfiles/cert-manager/values.yaml
    - go run main.go deploy -p $TMPDIR/kod-cert-manager-???.kodpkg -n cert-manager -d mycm -s zot --create-secret -r $REGISTRY
    - [X] SKIPPED: Nifikop operator works (Remote chart + OCI) `go run main.go deploy -n nifi-operator -p /tmp/kod-nifikop-1.16.0.kodpkg -r  https://REGISTRY:8080/ -d nifikop -f examples/charts/nifikop/basic-values.yaml`
    - [X] kube-prometheus-stack chart works (*mage image refs, and chart dependencies, and sidecar containers in those dependencies)
- [X] Update docs with helm charts that work
    - [X] Don't forget to include notable subcharts in that list, and perhaps invoke those that make sense on their own (E.g. Grafana)
- Note: BREAKING CHANGES
    - Changed Hints file 'hints' element to 'images', as they're only container image hints. Added imagePullSecrets as another type of hint


### v0.3.0 release - customisable container detection, kod usage checks, multiple container environment support, CI BDD tests

- [X] Done 29 Dec 2026 — BUG: Remove duplicate values in root hints file on package
    - Deduplicated root hints while preserving distinct registry/repository/tag/digest entries
    - E.g. grafana.image in kube-promethus-stack chart
    - E.g. image in postgres chart
- [X] Done 29 Dec 2026 — `feat: support repeatable regex registry hiding` — Provide a repeatable `--hide-registries REGEX` option on package so that internal replicas of public container images don't end up named 'myinternalregistry.local/docker.io/MYNAME:TAG' and are instead named for their original location 'docker.io/MYNAME:TAG'
    - Accept regex patterns (e.g. `.*` hides all matched registries); repeat the flag to provide multiple regex entries
    - Note that the image itself may still include this reference as a separate tag value
- [X] Done 29 Dec 2026 — Improve container detection support
    - Baseline: the validated chart-to-method matrix and regression fixtures/tests are recorded in [methods.md](methods.md#container-detection-regression-baseline) and `internal/imagesearch_baseline_test.go`
    - [X] Done 29 Dec 2026 — Another convention is global.imageRegistry (2 of top ten) (Will override other registry refs)
    - [X] Done 29 Dec 2026 — top level defaultImageRegistry/Repository/Tag: Strimzi Kafka Operator
        - defaultImageRegistry: quay.io
            defaultImageRepository: strimzi
            defaultImageTag: 0.51.0
        - image.name, (blank image.registry,repository,tag) x13
        - Just a variation on image.repository / global.imageRepository
    - [X] Done 29 Dec 2026 — Allow specification of container images, and links to config elements, for things we cannot guess - kod-hints.yaml
        - Note: include this as CHART-CHARTVER-hints-00x.yaml in the output archive too
    - [X] Done 29 Dec 2026 — Consider reading images required from the deployment YAML templates (helm template), and reverse parse their parameters (Complex)
        - Evaluated in the helm-template spike and rejected for 0.3.0: rendered output under-detects conditional/disabled images, differs from values-derived defaults and needs intact templates/Helm functions. Values-based detection remains the production path; no template parsing implementation was delivered for 0.3.0.
    - [X] Done 29 Dec 2026 — Improve container version detection by checking `inspect` output RepoTags list for the version, or latest, or first listed (most recent) version before executing `skopeo copy`
    - [X] Done 29 Dec 2026 — Consider reading images required from a commented values file (so it can be used in package -f with no additional hints file specific to kod)
    - [X] Done 29 Dec 2026 — Add ability to specifically ignore container images via hints files (E.g. operators like kyverno and ECK where you don't need full image support)
- [X] Done 29 Dec 2026 — Top ten chart support improvements
    - [X] Done 29 Dec 2026 — Packaging: loki: NIGGLE: Uses null instead of "" for global.imageRegistry (but each container has their own anyway) — null handled safely; chart 7.8.0 packaged with `chartfiles/loki/values.yaml` (MinIO disabled in example values because upstream quay.io MinIO images were unavailable)
    - [X] Done 29 Dec 2026 — Packaging: Traefik: Requires deployment.imagePullSecrets support — chart 43.4.0 packaged with explicit image pin and pull-secret detection
    - [X] Done 29 Dec 2026 — Packaging: OT Redis Operator: Requires redisOperator.{imageName,imageTag (default: Chart.AppVersion),initContainerImageTag,imagePullSecrets:[]} — chart 0.28.1 packaged
    - [X] Done 29 Dec 2026 — Packaging: keycloak: Retest (if non-Bitnami and non-OLM can be found) — non-Bitnami codecentric/keycloakx 7.4.1 packaged
- [X] Done 29 Dec 2026 — Personal needs chart improvements
    - [X] Done 29 Dec 2026 — Packaging: eck-operator: Detect container image references installed images (E.g. elastic search itself) — ECK 3.6.0 package verified using commented `chartfiles/eck-operator/values.yaml` to declare the installed Elasticsearch image; automatic template detection was not implemented
    - [X] Done 29 Dec 2026 — Packaging: OPA gatekeeper: Doesn't package correctly - doesn't detect primary image tag version - image: \n "": v3.22.2 — `image.release` fallback implemented; chart 3.22.2 packaged
    - [X] Done 29 Dec 2026 — Packaging: NIFIKop operator: Ensure this works — chart 1.18.0 packaged and re-verified with nested imagePullSecrets hint
- [X] Done 29 Dec 2026 — General chart packaging improvements
    - [X] Done 29 Dec 2026 — Allow specification of chart version in package (especially useful for oci repos, and for our documentation to be version matched) — `--chart-version`/`-v`
    - [X] Done 29 Dec 2026 — Check if we should be using alias or name for subchart folder name processing (and sub values mapping) - See cloudnative-pg chart dependencies — alias used for values/hints mapping; name and exact version retained for relocated folders
    - [X] Done 29 Dec 2026 — Check to see if we have global.imagePullSecrets then can we remove DEPENDENCY.global.imagePullSecrets? — dependency global hints normalised when root declares global pull secrets
        - [X] Done 29 Dec 2026 — Same check for global.imageRegistry — non-empty root global.imageRegistry propagated as an override
    - [X] Done 29 Dec 2026 — Handle wildcarded subchart versions. E.g. see Prometheus subchart as all are wildcarded - mv wildcarded folder (with content) to exact version (no content, with hints)
- [X] Done 29 Dec 2026 — Consider splitting deploy into populate and deploy commands so we have a separation of concerns between those who can write to the repo and deploy the package
    - Still make just executing deploy check if it needs to populate, if executed from a .kodpkg — `.kodpkg`/`.kodoci` deploy auto-populates; `.kodapp` is deploy-only
    - Document the different personae of users / actors in invoking kod — see [kodapp.md](kodapp.md)
    - Have populate command create a mypackage-myversion.kodapp file that describes where locally content resides, and that can be passed to a deployer and used in the deploy command — delivered in the populate/deploy work with platform-suffixed `.kodapp`
        - By definition, this should include a helm values file with the necessary image elements overridden — `kod-values.yaml` included
        - Should be another archive format, with an updated kod-package.yaml and a new kod-app.yaml and kod-values.yaml included — delivered as preserved `kod-package.yaml`, minimal `kod-app.yaml`, `kod-package-local.yaml` provenance overlay and `kod-values.yaml`
- [X] Done 29 Dec 2026 — Improve provenance on deploy/populate
    - Currently, we lose the link in our yaml files from original container refs to local copy of container refs, with values file being the only place they are stored
    - We now emit kod-package-local.yaml with a containers overlay with local{registry,repository,tag,digest} fields, integrated into `.kodapp` by `kod populate` and validated by `kod deploy`
    - Separate file so that the sha256sum of this file is not modified
    - Top-level `arch` added to kod-package.yaml, kod-package-local.yaml and kod-app.yaml, with `.kodoci` wrapper consistency
- [X] Done 29 Dec 2026 — Add in checks for all required/optional values for each command, and sensible values checks
    - Shared preflight validation across package, oci pack/unpack/push/pull/inspect, populate, deploy, unpack and version; input inventory documented in devguide/validation.md
- [X] Done 29 Dec 2026 — Enforce best practice. E.g. no 'latest' tag versions, and add --allow-latest-tag flag
    - Default rejection of explicit/implicit latest across package, populate and deploy, digest-pinned exemption, tag-selection/suggestion reuse and `--allow-latest-tag` override; `.kodoci` wrapper commands remain outside the rule
- [X] Done 29 Dec 2026 — Error if container image being copied matches an existing one but has a different Digest value
    - Pre-copy destination digest check in populate/deploy (and cached package archive check) names both references/digests, refuses overwrite and allows identical digests; `.kodoci` wrapper digest validation remains with the OCI/ORAS path
- [X] Done 29 Dec 2026 — Check for different versions of the same container image being used, and output a warning to CLI
    - Warns on package image resolution when one registry/repository has multiple distinct tags/digests; lists repository and versions, exits 0; ignores identical duplicates and different repositories; oci wrapper commands remain outside
- [X] Done 29 Dec 2026 — Allow specification of target architecture and platform (one target per invocation; no --arch=all)
    - Generated `.kodpkg`/`.kodoci`/`.kodapp` filenames append `-<os>-<arch>` before the extension; default OS/arch is the local CLI platform
    - `package` supports `--os` and `--arch` overrides, propagates `arch` into package/local/app metadata and `package --oci` wrapper creation, and selects the target image platform
    - `package` fails by default when an image lacks the target platform; `--wrong-arch-warn-only` downgrades that to a warning
    - `deploy` validates recorded `arch` and filename platform against the local or supplied target platform and rejects mismatches
- [X] Done 29 Dec 2026 — Ensure kod still fails fast
    - [X] Done 29 Dec 2026 — If not logged in on populate or deploy — skopeo login check before unpack/copy
    - [X] Done 29 Dec 2026 — If container images missing on deploy — package container archive preflight before copy/Helm
    - [X] Done 29 Dec 2026 — If no registry provided to populate or deploy — preflight validation before unpack/copy
    - [X] Done 29 Dec 2026 — If the namespace doesn't exist and we don't have permissions to create it — kubectl namespace/permission check before Helm; no Helm attempt on failure
- [X] Done 29 Dec 2026 — Write tests
    - [X] Done 29 Dec 2026 — Modularise other functionality as required — small shared validation/precondition helpers; no broad refactor
    - [X] Done 29 Dec 2026 — Create scenarios for all current functionality — Godog workflows for packaging, `.kodoci` inspect/unpack, provenance, platform and failure inputs
    - [X] Done 29 Dec 2026 — Ensure expected tests pass — hermetic PR CI workflow and coverage matrix in devguide/testing.md
    - [X] Done 29 Dec 2026 — Write tests for failure options (E.g. bad URL, bad folder, strange characters etc) and ensure they are handled — table-driven validation, tampered wrapper and Godog failure scenarios

### v0.4.0 release - more complex chart installation use cases

- [X] Done 30 Dec 2026 — Add single helmfile support
    - [X] Done 30 Dec 2026 — Check for the external Helmfile CLI on PATH (tested minimum 1.0.0; checked before packaging/deploy and never downloaded)
    - [X] Done 30 Dec 2026 — Package a single local static Helmfile with charts, images, release values and the preserved original Helmfile
    - [X] Done 30 Dec 2026 — Multiple Helm charts and multiple namespaces support through `helmfile sync` and strict-ordered `deploy.list`
    - [X] Done 30 Dec 2026 — Same Helm chart installed multiple times in different namespaces/releases (Istio egress, administrative ingress and application ingress gateways in the example)
    - [X] Done 30 Dec 2026 — Helmfile state-values overrides file support: `-f/--values` for `package` and `deploy` (not an individual chart values override)
- [X] Done 30 Dec 2026 — Add chart dependency chart support for Helmfile
    - Nested `deploy.list` in `kod-package.yaml` lists only installable releases (name, namespace, chart, version); dependency subcharts remain packaged for Helm but are not in `helmfile.charts`, `helmfile.releases` or `deploy.list` unless explicitly referenced as releases
    - Strict validation rejects missing/duplicate/unknown/out-of-order entries and path mismatches; the preserved original Helmfile remains authoritative for release order, `needs` and conditions; deploy invokes the `helmfile` CLI on an offline state with chart/value paths rewritten
- [X] Done 30 Dec 2026 — Create Istio and Kiali Helmfile example
    - [X] Done 30 Dec 2026 — Create Helmfile and per-release values under `examples/istio-kiali/`, `chartfiles/istio/` and `chartfiles/kiali/` (Istio 1.32.2 and Kiali 2.36.1; four unique charts, six releases)
    - [X] Done 30 Dec 2026 — Test `istio-base` (15 CRDs retained by Helm resource policy after teardown)
    - [X] Done 30 Dec 2026 — Test `istiod`
    - [X] Done 30 Dec 2026 — Test gateways: egress (`ClusterIP`), administrative ingress (`LoadBalancer`) and application ingress (`LoadBalancer`) in their own namespaces with distinct selector labels
        - [X] Done 30 Dec 2026 — Fixed target container detection and packaging: hub/tag scalar images, internal defaults wrapper flattening, release values merged into detection, Kiali snake_case images and pull-secret formats; synthetic fixtures plus pinned real-chart integration tests (no vendored upstream charts)
    - [X] Done 30 Dec 2026 — Test Kiali readiness in `istio-system` without Gateway/VirtualService exposure
    - [X] Done 30 Dec 2026 — Test end to end offline on MicroK8s/Zot: all six releases deployed in order, pods Ready, local registry images, selectors and service types verified
- [X] Done 30 Dec 2026 — Add namespace configuration, generation, labelling and teardown
    - [X] Done 30 Dec 2026 — `kod generate namespaces` writes `kod-namespaces.yaml` with a commented sample or pre-filled `-n` entries and `--istio` (`istio-injection: enabled` label); refuses overwrite
    - [X] Done 30 Dec 2026 — Strict namespace schema validation rejects invalid names, duplicates, unknown fields, non-string values and reserved Kod ownership keys without rewriting input bytes
    - [X] Done 30 Dec 2026 — `kod package --namespaces FILE` embeds original bytes in chart/Helmfile `.kodpkg`; `.kodoci` preserves the inner package and `kod populate` copies the file into `.kodapp`
    - [X] Done 30 Dec 2026 — `kod deploy` creates and labels declared namespaces with user labels/annotations plus Kod ownership metadata before Helm/Helmfile; existing namespaces unchanged; `--no-install` and populate skip
    - [X] Done 30 Dec 2026 — `kod destroy` removes releases then only Kod-owned namespaces matching full ownership labels; pre-existing namespaces survive; chart and Helmfile paths including `.kodoci` and `.kodapp` verified
- [X] Done 30 Dec 2026 — Update Helmfile documentation how-to pages (Helmfile guide, Istio/Kiali walkthrough, namespace guidance, architecture, methods and examples)

### v0.5.0 release - Usability and compliance improvements

- [X] Verify container source digests through package, populate and deploy
    - [X] Research `skopeo inspect` and `skopeo copy` manifest, index, config and layer digest behaviour for single- and multi-architecture sources (`--raw`, `--override-os`/`--override-arch`, `--multi-arch`, `--preserve-digests`, `--digestfile`); record which source digest is authoritative
    - [X] Record and verify source manifest/index, config and layer digests when packaging a single-architecture `.kodpkg`/`.kodoci` from single- or multi-architecture images
    - [X] Verify the populated local registry target digest after upload, record the actual local digest, and verify it again before Helm or Helmfile deployment; fail on mismatch
    - [X] Verify the current package/populate output for the three smallest test charts (NiFiKop, cert-manager and standalone PostgreSQL) and re-verify after the digest fix
    - [X] Add Prometheus and kube-prometheus-stack as digest test charts (they show the wrong SHA digest issue); after the fix, validate whether they still need `--no-digests`, and update documentation and examples if not
- [X] Add `package-tools` support - To enable all offline external components to be packaged
    - Note: Linux amd64, Linux arm64 (Raspberry Pi) and macOS arm64 supported
    - [X] Include skopeo, helm3, helmfile, kubectl, ORAS and of course kod itself
    - [X] Include a helper install.sh in the package
    - [X] Add `deploy-tools` support that unpacks and executes install.sh
        - Note: Would work with any tgz with an install.sh file in it
            - Add auto archive format detection support to deploy command to support this use case
    - [X] Add `unpack-tools` support to unpack but not install the archive
    - [X] Add --local flag to copy ones on the local system instead of downloading the latest from the interwebs
        - Or do the opposite by adding a --latest flag to download the latest only
    - [X] Add --extras flag to include local-only extra tools
    - [X] Add macOS (arm64) and Linux arm64 support
- [X] Add package-zot to package up zot binaries and cli and an install.sh script - Linux Ubuntu amd64 only
    - [X] Pinned Zot v2.1.24 server and zli CLI with SHA-256 and ELF linux-amd64 verification
    - [X] Generated Zot server config template, systemd unit and install.sh
    - [X] ECDSA P-521 certificate generation/reuse with SANs, custom cert paths and key permissions
    - [X] deploy-zot/unpack-zot with safe Unix tar handling, explicit --upgrade and install.sh --uninstall/--purge
- [X] Add bash completion support - See https://cobra.dev/docs/how-to-guides/shell-completion/
- [X] Add --ci flag to not prompt with questions (E.g. skopeo login)
- [X] Add --output-commands-only to deploy to only output the manual bash commands to carry out the necessary actions, and no other logged information, without carrying the commands out.
- [X] Generate SBOM files during package generation — SPDX 2.3 JSON embedded in `.kodpkg`, `.kodapp`, `package-tools` and `package-zot`; SBOM signature sidecar and recorded signature algorithm
- [X] Output sha256 digest file alongside archive — `<archive>.sha256` for `.kodpkg`, `.kodoci`, `.kodapp` and Kod-generated tools/Zot archives
- [X] Log sha256 hashes of components within a sumfile in the archive itself too, and check this on all command invocations — `kod-sumfile.json` fail-closed verification, partial missing-file repair, `.kodoci` outer sumfile and tools/Zot sumfiles
    - Can also be used to see if unpacking commands need re-running on partial unpack/deploy failures
    - Fail on deploy if the sha doesn't match
- [X] Add sha256sum support to package-tools, deploy-tools, package-zot, deploy-zot too — sumfile, outer `.sha256`, archive/SBOM signatures and verify-before-use for tools/Zot; generic external tools archives warn-and-continue
- [X] Use external Unix archive tools and remove Go archive modules — external `tar` staging/validation for `.kodapp`, charts, archive and tools/Zot verification and `--output-commands-only` read-only tar emit; removed `mholt/archives`, `ulikunitz/xz`, `mikelolasagasti/xz`; contributing rule added
- [X] Add `--resolve-latest-tag` package option — separate, combinable with `--allow-latest-tag`; verified alias-tag lookup (longest tag, lexicographic tie-break), selected platform digest preserved, provenance recorded in hints/local overlay and covered by archive integrity

## Other dev notes

Some useful links:-

- [Terminal compliant Emojis](https://apps.timwhitlock.info/emoji/tables/unicode)
