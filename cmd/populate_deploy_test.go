package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kod/types"

	"kod/internal"
)

func writeCmdTestFile(t *testing.T, name, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func makeCmdTestKodpkg(t *testing.T, dir string) string {
	t.Helper()
	top := "kod-demo-1.0.0"
	root := filepath.Join(dir, top)
	writeCmdTestFile(t, filepath.Join(root, "charts", "demo-1.0.0", "Chart.yaml"), "apiVersion: v2\nname: demo\nversion: 1.0.0\nappVersion: \"1.0.0\"\n")
	writeCmdTestFile(t, filepath.Join(root, "charts", "demo-1.0.0", "values.yaml"), "image:\n  registry: docker.io\n  repository: example/app\n  tag: 1.0.0\n")
	writeCmdTestFile(t, filepath.Join(root, "charts", "demo-1.0.0-hints.yaml"), `chartRef:
  name: demo
  version: 1.0.0
imagePullSecrets:
  - secretArrayPath: imagePullSecrets
    packagedSecrets: []
images:
  - parentPath: image
    registryPath: registry
    repositoryPath: repository
    tagPath: tag
    digestPath: digest
    packagedImage:
      registry: docker.io
      repository: example/app
      tag: 1.0.0
      digest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
`)
	writeCmdTestFile(t, filepath.Join(root, "charts", "demo-1.0.0-values-001.yaml"), "replicaCount: 1\n")
	writeCmdTestFile(t, filepath.Join(root, "kod-package.yaml"), `format: kod-package
formatVersion: "1"
arch: amd64
type: helm
name: demo
version: 1.0.0
sources:
  - https://example.invalid/demo
containers:
  - registry: docker.io
    repository: example/app
    tag: 1.0.0
    digest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
`)
	writeCmdTestFile(t, filepath.Join(root, "containers", "docker.io", "example", "app", "1.0.0.tar"), "fake-container-archive\n")
	pkgPath := filepath.Join(dir, top+".kodpkg")
	cmd := exec.Command("tar", "-C", dir, "-cJf", pkgPath, top)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create test .kodpkg failed: %v: %s", err, output)
	}
	return pkgPath
}

func installFakeCommand(t *testing.T, binDir, name, script string) {
	t.Helper()
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(binDir, name)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

const fakeHelmScript = `#!/bin/sh
printf '%s\n' "$@" >> "$HELM_LOG"
while [ "$#" -gt 0 ]; do
  if [ "$1" = "-f" ] && [ "$#" -ge 2 ]; then
    shift
    cp "$1" "$HELM_CAPTURE_DIR/$(basename "$1")" 2>/dev/null || true
  fi
  shift
done
exit 0
`

const fakeKubectlScript = `#!/bin/sh
exit 0
`

const fakeSkopeoScript = `#!/bin/sh
printf '%s\n' "$@" >> "$SKOPEO_LOG"
if [ "$1" = "login" ]; then
  echo "fake-user"
fi
exit 0
`

func savePopulateGlobals() func() {
	oldPackage := populatePackagePath
	oldRegistry := populateRegistryUrl
	oldProject := populateProjectFolder
	oldOutput := populateOutputPath
	oldNoDigests := populateNoDigests
	oldAllowLatest := populateAllowLatestTag
	return func() {
		populatePackagePath = oldPackage
		populateRegistryUrl = oldRegistry
		populateProjectFolder = oldProject
		populateOutputPath = oldOutput
		populateNoDigests = oldNoDigests
		populateAllowLatestTag = oldAllowLatest
	}
}

func saveDeployGlobals() func() {
	oldPackagePath := packagePath
	oldDeploymentName := deploymentName
	oldTargetNamespace := targetNamespace
	oldRegistryUrl := registryUrl
	oldProjectFolder := projectFolder
	oldValuesFiles := valuesFiles
	oldAdditionalSecrets := additionalImagePullSecrets
	oldSkipInstall := skipInstall
	oldCleanup := cleanup
	oldInsecure := insecureNoVerify
	oldHelmWait := helmWait
	oldCreateSecret := createSecret
	oldNoDigests := noDigests
	oldAllowLatest := deployAllowLatestTag
	oldTargetOS := deployTargetOS
	oldTargetArch := deployTargetArch
	return func() {
		packagePath = oldPackagePath
		deploymentName = oldDeploymentName
		targetNamespace = oldTargetNamespace
		registryUrl = oldRegistryUrl
		projectFolder = oldProjectFolder
		valuesFiles = oldValuesFiles
		additionalImagePullSecrets = oldAdditionalSecrets
		skipInstall = oldSkipInstall
		cleanup = oldCleanup
		insecureNoVerify = oldInsecure
		helmWait = oldHelmWait
		createSecret = oldCreateSecret
		noDigests = oldNoDigests
		deployAllowLatestTag = oldAllowLatest
		deployTargetOS = oldTargetOS
		deployTargetArch = oldTargetArch
	}
}

func resetDeployFlagChanged() {
	if flag := deployCmd.Flags().Lookup("registry"); flag != nil {
		flag.Changed = false
	}
	if flag := deployCmd.Flags().Lookup("project"); flag != nil {
		flag.Changed = false
	}
}

func TestPopulateAndDeployFromKodappIntegration(t *testing.T) {
	work := t.TempDir()
	binDir := filepath.Join(t.TempDir(), "bin")
	helmLog := filepath.Join(t.TempDir(), "helm.log")
	helmCapture := filepath.Join(t.TempDir(), "helm-capture")
	skopeoLog := filepath.Join(t.TempDir(), "skopeo.log")
	if err := os.MkdirAll(helmCapture, 0o755); err != nil {
		t.Fatal(err)
	}
	installFakeCommand(t, binDir, "helm", fakeHelmScript)
	installFakeCommand(t, binDir, "kubectl", fakeKubectlScript)
	installFakeCommand(t, binDir, "skopeo", fakeSkopeoScript)
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("HELM_LOG", helmLog)
	t.Setenv("HELM_CAPTURE_DIR", helmCapture)
	t.Setenv("SKOPEO_LOG", skopeoLog)

	pkgPath := makeCmdTestKodpkg(t, work)
	originalPkg, err := os.ReadFile(pkgPath)
	if err != nil {
		t.Fatal(err)
	}
	rawAppPath := filepath.Join(work, "kod-demo-1.0.0.kodapp")
	appPath := internal.ArchiveFilenameForPlatform(rawAppPath, runtime.GOOS, "amd64")
	restorePopulate := savePopulateGlobals()
	defer restorePopulate()
	populatePackagePath = pkgPath
	populateRegistryUrl = "https://registry.example"
	populateProjectFolder = "kod/containers"
	populateOutputPath = rawAppPath
	populateNoDigests = false
	populateCmd.Run(populateCmd, nil)

	afterPkg, err := os.ReadFile(pkgPath)
	if err != nil || string(afterPkg) != string(originalPkg) {
		t.Fatal("populate modified the source .kodpkg")
	}
	skopeoArgs, _ := os.ReadFile(skopeoLog)
	if !strings.Contains(string(skopeoArgs), "copy") || !strings.Contains(string(skopeoArgs), "docker://registry.example/kod/containers/docker.io/example/app:1.0.0") {
		t.Fatalf("unexpected skopeo populate arguments: %s", skopeoArgs)
	}
	extractDir := t.TempDir()
	extracted, err := internal.ExtractKodApp(appPath, extractDir)
	if err != nil {
		t.Fatalf("extract generated .kodapp failed: %v", err)
	}
	appRoot := extracted.RootFolder
	manifest := extracted.Metadata
	sourceSHA, err := internal.KodAppFileSHA256(pkgPath)
	if err != nil {
		t.Fatal(err)
	}
	if extracted.Package.Name != "demo" || extracted.Package.Version != "1.0.0" || manifest.Registry.Host != "registry.example" || manifest.Registry.Project != "kod/containers" {
		t.Fatalf("unexpected extracted .kodapp: %#v", extracted)
	}
	if manifest.Package.Filename != filepath.Base(pkgPath) || manifest.Package.SHA256 != sourceSHA || manifest.Package.FormatVersion != types.KodpkgFormatVersion {
		t.Fatalf("unexpected package provenance metadata: %#v (want sha %s)", manifest.Package, sourceSHA)
	}
	if manifest.Arch != "amd64" || extracted.Package.Arch != "amd64" || extracted.Local.Arch != "amd64" {
		t.Fatalf("arch not consistent across kod-app/kod-package/kod-package-local: %#v", extracted)
	}
	if len(extracted.Local.Containers) != 1 || extracted.Local.Containers[0].Local.Repository != "kod/containers/docker.io/example/app" || extracted.Local.Containers[0].Local.Registry != "registry.example" {
		t.Fatalf("unexpected local container mapping: %#v", extracted.Local.Containers)
	}
	if len(extracted.Package.Containers) != 1 || extracted.Package.Containers[0].Repository != "example/app" || extracted.Package.Containers[0].Registry != "docker.io" {
		t.Fatalf("original container reference not preserved in kod-package.yaml: %#v", extracted.Package.Containers)
	}
	if strings.Contains(string(mustReadFile(t, filepath.Join(appRoot, "kod-app.yaml"))), "containers:") || strings.Contains(string(mustReadFile(t, filepath.Join(appRoot, "kod-app.yaml"))), "architecture:") {
		t.Fatal("kod-app.yaml must be minimal and must not contain container mappings or wrapper.architecture")
	}
	if _, err := os.Stat(filepath.Join(appRoot, "kod-package-local.yaml")); err != nil {
		t.Fatalf("kod-package-local.yaml missing from .kodapp: %v", err)
	}
	if _, err := os.Stat(filepath.Join(appRoot, "charts", "demo-1.0.0-values-001.yaml")); err != nil {
		t.Fatalf("package-time values not preserved in .kodapp: %v", err)
	}
	if _, err := os.Stat(filepath.Join(appRoot, "containers")); err == nil {
		t.Fatal(".kodapp must not contain container blobs")
	}
	valuesBytes, err := os.ReadFile(filepath.Join(appRoot, "kod-values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(valuesBytes), "registry: registry.example") || !strings.Contains(string(valuesBytes), "repository: kod/containers/docker.io/example/app") {
		t.Fatalf("populated values missing local image reference:\n%s", valuesBytes)
	}
	if !strings.Contains(string(valuesBytes), "digest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef") {
		t.Fatalf("populated values missing digest override:\n%s", valuesBytes)
	}

	// Deploy from .kodapp must not need skopeo login; remove skopeo from PATH.
	helmOnlyBin := filepath.Join(t.TempDir(), "helmbin")
	installFakeCommand(t, helmOnlyBin, "helm", fakeHelmScript)
	installFakeCommand(t, helmOnlyBin, "kubectl", fakeKubectlScript)
	t.Setenv("PATH", helmOnlyBin+":/usr/bin:/bin")
	restoreDeploy := saveDeployGlobals()
	defer restoreDeploy()
	resetDeployFlagChanged()
	packagePath = appPath
	deploymentName = "demo"
	targetNamespace = "default"
	registryUrl = ""
	projectFolder = "kod/containers"
	additionalImagePullSecrets = []string{"pull-secret"}
	valuesFiles = nil
	skipInstall = false
	cleanup = false
	createSecret = false
	noDigests = false
	helmWait = false
	deployCmd.Run(deployCmd, nil)

	helmArgsBytes, _ := os.ReadFile(helmLog)
	helmArgs := string(helmArgsBytes)
	if !strings.Contains(helmArgs, "upgrade") || !strings.Contains(helmArgs, "--install") || !strings.Contains(helmArgs, "demo") {
		t.Fatalf("unexpected helm deploy arguments: %s", helmArgs)
	}
	captureEntries, err := os.ReadDir(helmCapture)
	if err != nil || len(captureEntries) == 0 {
		t.Fatalf("helm values files were not passed to helm: %v", err)
	}
	capturedCombined := ""
	for _, entry := range captureEntries {
		if data, err := os.ReadFile(filepath.Join(helmCapture, entry.Name())); err == nil {
			capturedCombined += string(data) + "\n"
		}
	}
	if !strings.Contains(capturedCombined, "registry: registry.example") || !strings.Contains(capturedCombined, "repository: kod/containers/docker.io/example/app") || !strings.Contains(capturedCombined, "pull-secret") {
		t.Fatalf("captured Helm values did not include populated image and pull secret:\n%s", capturedCombined)
	}
}

func TestDeployKodpkgAutoPopulateStillWorks(t *testing.T) {
	work := t.TempDir()
	binDir := filepath.Join(t.TempDir(), "bin")
	helmLog := filepath.Join(t.TempDir(), "helm.log")
	helmCapture := filepath.Join(t.TempDir(), "helm-capture")
	skopeoLog := filepath.Join(t.TempDir(), "skopeo.log")
	if err := os.MkdirAll(helmCapture, 0o755); err != nil {
		t.Fatal(err)
	}
	installFakeCommand(t, binDir, "helm", fakeHelmScript)
	installFakeCommand(t, binDir, "kubectl", fakeKubectlScript)
	installFakeCommand(t, binDir, "skopeo", fakeSkopeoScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("HELM_LOG", helmLog)
	t.Setenv("HELM_CAPTURE_DIR", helmCapture)
	t.Setenv("SKOPEO_LOG", skopeoLog)
	pkgPath := makeCmdTestKodpkg(t, work)

	restoreDeploy := saveDeployGlobals()
	defer restoreDeploy()
	resetDeployFlagChanged()
	packagePath = pkgPath
	deploymentName = "demo"
	targetNamespace = "default"
	registryUrl = "https://registry.example"
	projectFolder = "kod/containers"
	additionalImagePullSecrets = nil
	valuesFiles = nil
	skipInstall = false
	cleanup = false
	createSecret = false
	noDigests = false
	helmWait = false
	deployCmd.Run(deployCmd, nil)

	skopeoArgs, _ := os.ReadFile(skopeoLog)
	if !strings.Contains(string(skopeoArgs), "login") || !strings.Contains(string(skopeoArgs), "copy") {
		t.Fatalf("expected skopeo login and copy for .kodpkg deploy: %s", skopeoArgs)
	}
	helmArgs, _ := os.ReadFile(helmLog)
	if !strings.Contains(string(helmArgs), "upgrade") || !strings.Contains(string(helmArgs), "kod-demo-1.0.0") {
		t.Fatalf("unexpected helm args: %s", helmArgs)
	}
}

func TestPopulateFromKodociInput(t *testing.T) {
	if _, err := exec.LookPath("oras"); err != nil {
		t.Skip("oras CLI not available in PATH; skipping .kodoci populate test")
	}
	work := t.TempDir()
	pkgPath := makeCmdTestKodpkg(t, work)
	ociPath := filepath.Join(work, "kod-demo-1.0.0.kodoci")
	if _, err := internal.PackOCIFromKodpkg(pkgPath, ociPath, internal.OCIPackOptions{Architecture: "amd64", ArchitectureSource: "flag", CreatorVersion: "test"}); err != nil {
		t.Fatalf("create .kodoci fixture failed: %v", err)
	}
	binDir := filepath.Join(t.TempDir(), "bin")
	installFakeCommand(t, binDir, "skopeo", fakeSkopeoScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin:"+filepath.Dir(mustLookPath(t, "oras")))
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("SKOPEO_LOG", filepath.Join(t.TempDir(), "skopeo.log"))
	rawAppPath := filepath.Join(work, "from-kodoci.kodapp")
	appPath := internal.ArchiveFilenameForPlatform(rawAppPath, runtime.GOOS, "amd64")
	restorePopulate := savePopulateGlobals()
	defer restorePopulate()
	populatePackagePath = ociPath
	populateRegistryUrl = "https://registry.example"
	populateProjectFolder = "kod/containers"
	populateOutputPath = rawAppPath
	populateNoDigests = false
	populateCmd.Run(populateCmd, nil)
	beforeBytes, err := os.ReadFile(ociPath)
	if err != nil {
		t.Fatal(err)
	}
	inspect, err := internal.InspectOCIKodoci(ociPath)
	if err != nil {
		t.Fatalf("inspect fixture .kodoci failed: %v", err)
	}
	extracted, err := internal.ExtractKodApp(appPath, t.TempDir())
	if err != nil {
		t.Fatalf("extract .kodapp from .kodoci input failed: %v", err)
	}
	manifest := extracted.Metadata
	if extracted.Package.Name != "demo" || extracted.Package.Version != "1.0.0" || manifest.Package.SHA256 == "" {
		t.Fatalf("unexpected manifest from .kodoci populate: %#v", extracted)
	}
	if manifest.Wrapper == nil || manifest.Wrapper.Filename != filepath.Base(ociPath) || manifest.Wrapper.ManifestDigest != inspect.Manifest.Digest || manifest.Wrapper.KodpkgLayerDigest != inspect.Layer.Digest || manifest.Wrapper.KodpkgLayerDigest != manifest.Package.SHA256 {
		t.Fatalf("unexpected wrapper metadata: %#v (inspect %#v)", manifest.Wrapper, inspect)
	}
	if inspect.Package.Architecture != manifest.Arch || manifest.Arch != extracted.Package.Arch || extracted.Local.Arch != extracted.Package.Arch {
		t.Fatalf("wrapper/package/app/local arch mismatch: inspect=%#v manifest=%#v package=%#v local=%#v", inspect.Package, manifest, extracted.Package, extracted.Local)
	}
	if strings.Contains(string(mustReadFile(t, filepath.Join(extracted.RootFolder, "kod-app.yaml"))), "architecture:") {
		t.Fatal("kod-app.yaml wrapper metadata must not duplicate architecture")
	}
	afterBytes, err := os.ReadFile(ociPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(beforeBytes) != string(afterBytes) {
		t.Fatal("populate modified the source .kodoci bytes")
	}
	reInspect, err := internal.InspectOCIKodoci(ociPath)
	if err != nil || reInspect.Manifest.Digest != inspect.Manifest.Digest || reInspect.Layer.Digest != inspect.Layer.Digest {
		t.Fatalf("source .kodoci wrapper digests changed after populate: %v %#v", err, reInspect)
	}
}

func TestDeployKodociAutoDetectStillWorks(t *testing.T) {
	if _, err := exec.LookPath("oras"); err != nil {
		t.Skip("oras CLI not available in PATH; skipping .kodoci deploy test")
	}
	work := t.TempDir()
	pkgPath := makeCmdTestKodpkg(t, work)
	ociPath := filepath.Join(work, "kod-demo-1.0.0.kodoci")
	if _, err := internal.PackOCIFromKodpkg(pkgPath, ociPath, internal.OCIPackOptions{Architecture: "amd64", ArchitectureSource: "flag", CreatorVersion: "test"}); err != nil {
		t.Fatalf("create .kodoci fixture failed: %v", err)
	}
	binDir := filepath.Join(t.TempDir(), "bin")
	helmLog := filepath.Join(t.TempDir(), "helm.log")
	helmCapture := filepath.Join(t.TempDir(), "helm-capture")
	skopeoLog := filepath.Join(t.TempDir(), "skopeo.log")
	if err := os.MkdirAll(helmCapture, 0o755); err != nil {
		t.Fatal(err)
	}
	installFakeCommand(t, binDir, "helm", fakeHelmScript)
	installFakeCommand(t, binDir, "kubectl", fakeKubectlScript)
	installFakeCommand(t, binDir, "skopeo", fakeSkopeoScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin:"+filepath.Dir(mustLookPath(t, "oras")))
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("HELM_LOG", helmLog)
	t.Setenv("HELM_CAPTURE_DIR", helmCapture)
	t.Setenv("SKOPEO_LOG", skopeoLog)

	restoreDeploy := saveDeployGlobals()
	defer restoreDeploy()
	resetDeployFlagChanged()
	packagePath = ociPath
	deploymentName = "demo"
	targetNamespace = "default"
	registryUrl = "https://registry.example"
	projectFolder = "kod/containers"
	additionalImagePullSecrets = nil
	valuesFiles = nil
	skipInstall = false
	cleanup = false
	createSecret = false
	noDigests = false
	helmWait = false
	deployCmd.Run(deployCmd, nil)
	skopeoArgs, _ := os.ReadFile(skopeoLog)
	if !strings.Contains(string(skopeoArgs), "copy") {
		t.Fatalf("expected skopeo copy for .kodoci deploy: %s", skopeoArgs)
	}
	helmArgs, _ := os.ReadFile(helmLog)
	if !strings.Contains(string(helmArgs), "upgrade") {
		t.Fatalf("expected helm install for .kodoci deploy: %s", helmArgs)
	}
}

func mustLookPath(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPopulateNoDigestsOption(t *testing.T) {
	work := t.TempDir()
	binDir := filepath.Join(t.TempDir(), "bin")
	installFakeCommand(t, binDir, "skopeo", fakeSkopeoScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("SKOPEO_LOG", filepath.Join(t.TempDir(), "skopeo.log"))
	pkgPath := makeCmdTestKodpkg(t, work)
	rawAppPath := filepath.Join(work, "kod-demo-1.0.0-nodigests.kodapp")
	appPath := internal.ArchiveFilenameForPlatform(rawAppPath, runtime.GOOS, "amd64")
	restorePopulate := savePopulateGlobals()
	defer restorePopulate()
	populatePackagePath = pkgPath
	populateRegistryUrl = "https://registry.example"
	populateProjectFolder = "kod/containers"
	populateOutputPath = rawAppPath
	populateNoDigests = true
	populateCmd.Run(populateCmd, nil)

	extracted, err := internal.ExtractKodApp(appPath, t.TempDir())
	if err != nil {
		t.Fatalf("extract no-digests .kodapp failed: %v", err)
	}
	appRoot := extracted.RootFolder
	if !extracted.Metadata.Values.NoDigests {
		t.Fatal("expected manifest values.noDigests true")
	}
	valuesBytes, err := os.ReadFile(filepath.Join(appRoot, "kod-values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(valuesBytes), "digest:") {
		t.Fatalf("no-digests values unexpectedly contain digest:\n%s", valuesBytes)
	}
}

func TestResolveKodpkgInputRejectsKodapp(t *testing.T) {
	if _, _, err := resolveKodpkgInput("/tmp/example.kodapp"); err == nil {
		t.Fatal("expected .kodapp to be rejected by resolveKodpkgInput")
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func makeLegacyCmdTestKodpkg(t *testing.T, dir string) string {
	t.Helper()
	top := "kod-legacy-1.0.0"
	root := filepath.Join(dir, top)
	writeCmdTestFile(t, filepath.Join(root, "charts", "legacy-1.0.0", "Chart.yaml"), "apiVersion: v2\nname: legacy\nversion: 1.0.0\nappVersion: \"1.0.0\"\n")
	writeCmdTestFile(t, filepath.Join(root, "charts", "legacy-1.0.0", "values.yaml"), "image:\n  registry: docker.io\n  repository: example/legacy\n  tag: 1.0.0\n")
	writeCmdTestFile(t, filepath.Join(root, "charts", "legacy-1.0.0-hints.yaml"), `chartRef:
  name: legacy
  version: 1.0.0
imagePullSecrets: []
images:
  - parentPath: image
    registryPath: registry
    repositoryPath: repository
    tagPath: tag
    digestPath: digest
    packagedImage:
      registry: docker.io
      repository: example/legacy
      tag: 1.0.0
`)
	writeCmdTestFile(t, filepath.Join(root, "charts", "legacy-1.0.0-values-001.yaml"), "replicaCount: 1\n")
	writeCmdTestFile(t, filepath.Join(root, "kod-package.yaml"), `type: helm
name: legacy
version: 1.0.0
containers:
  - registry: docker.io
    repository: example/legacy
    tag: 1.0.0
`)
	writeCmdTestFile(t, filepath.Join(root, "containers", "docker.io", "example", "legacy", "1.0.0.tar"), "fake-container-archive\n")
	pkgPath := filepath.Join(dir, top+".kodpkg")
	cmd := exec.Command("tar", "-C", dir, "-cJf", pkgPath, top)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create legacy test .kodpkg failed: %v: %s", err, output)
	}
	return pkgPath
}

func TestPopulateLegacyKodpkgWithoutArchRemainsReadable(t *testing.T) {
	work := t.TempDir()
	binDir := filepath.Join(t.TempDir(), "bin")
	installFakeCommand(t, binDir, "skopeo", fakeSkopeoScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("SKOPEO_LOG", filepath.Join(t.TempDir(), "skopeo.log"))
	pkgPath := makeLegacyCmdTestKodpkg(t, work)
	rawAppPath := filepath.Join(work, "kod-legacy-1.0.0.kodapp")
	appPath := internal.ArchiveFilenameForPlatform(rawAppPath, runtime.GOOS, runtime.GOARCH)
	restorePopulate := savePopulateGlobals()
	defer restorePopulate()
	populatePackagePath = pkgPath
	populateRegistryUrl = "https://registry.example"
	populateProjectFolder = "kod/containers"
	populateOutputPath = rawAppPath
	populateNoDigests = false
	populateCmd.Run(populateCmd, nil)

	extracted, err := internal.ExtractKodApp(appPath, t.TempDir())
	if err != nil {
		t.Fatalf("legacy .kodpkg populate/extract should remain readable: %v", err)
	}
	if extracted.Package.Format != types.KodpkgFormat || extracted.Package.FormatVersion != types.KodpkgLegacyFormatVersion {
		t.Fatalf("legacy package defaults not applied: %#v", extracted.Package)
	}
	if extracted.Package.Arch == "" || extracted.Package.Arch != extracted.Metadata.Arch || extracted.Metadata.Arch != extracted.Local.Arch {
		t.Fatalf("legacy package arch defaults not consistent: %#v", extracted)
	}
	if extracted.Metadata.Package.FormatVersion != types.KodpkgLegacyFormatVersion {
		t.Fatalf("kod-app.yaml should record source package formatVersion: %#v", extracted.Metadata.Package)
	}
	if extracted.Local.Format != types.KodPackageLocalFormat || extracted.Local.FormatVersion != types.KodPackageLocalFormatVersion || extracted.Metadata.Format != types.KodAppFormat || extracted.Metadata.FormatVersion != types.KodAppFormatVersion {
		t.Fatalf("generated metadata format defaults unexpected: %#v", extracted)
	}
	if len(extracted.Local.Containers) != 1 || extracted.Local.Containers[0].Local.Repository != "kod/containers/docker.io/example/legacy" {
		t.Fatalf("legacy local mapping missing: %#v", extracted.Local.Containers)
	}
}
