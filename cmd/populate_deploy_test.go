package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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
	writeCmdTestFile(t, filepath.Join(root, "kod-package.yaml"), `type: helm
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
	return func() {
		populatePackagePath = oldPackage
		populateRegistryUrl = oldRegistry
		populateProjectFolder = oldProject
		populateOutputPath = oldOutput
		populateNoDigests = oldNoDigests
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
	appPath := filepath.Join(work, "kod-demo-1.0.0.kodapp")
	restorePopulate := savePopulateGlobals()
	defer restorePopulate()
	populatePackagePath = pkgPath
	populateRegistryUrl = "https://registry.example"
	populateProjectFolder = "kod/containers"
	populateOutputPath = appPath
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
	appRoot, manifest, err := internal.ExtractKodApp(appPath, extractDir)
	if err != nil {
		t.Fatalf("extract generated .kodapp failed: %v", err)
	}
	if manifest.Package.Name != "demo" || manifest.Package.Version != "1.0.0" || manifest.Registry.Host != "registry.example" || manifest.Registry.Project != "kod/containers" {
		t.Fatalf("unexpected manifest: %#v", manifest)
	}
	if len(manifest.Containers) != 1 || manifest.Containers[0].Populated.Repository != "kod/containers/docker.io/example/app" {
		t.Fatalf("unexpected container mapping: %#v", manifest.Containers)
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
	appPath := filepath.Join(work, "from-kodoci.kodapp")
	restorePopulate := savePopulateGlobals()
	defer restorePopulate()
	populatePackagePath = ociPath
	populateRegistryUrl = "https://registry.example"
	populateProjectFolder = "kod/containers"
	populateOutputPath = appPath
	populateNoDigests = false
	populateCmd.Run(populateCmd, nil)
	_, manifest, err := internal.ExtractKodApp(appPath, t.TempDir())
	if err != nil {
		t.Fatalf("extract .kodapp from .kodoci input failed: %v", err)
	}
	if manifest.Package.Name != "demo" || manifest.Package.Version != "1.0.0" || manifest.Package.SHA256 == "" {
		t.Fatalf("unexpected manifest from .kodoci populate: %#v", manifest)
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
	appPath := filepath.Join(work, "kod-demo-1.0.0-nodigests.kodapp")
	restorePopulate := savePopulateGlobals()
	defer restorePopulate()
	populatePackagePath = pkgPath
	populateRegistryUrl = "https://registry.example"
	populateProjectFolder = "kod/containers"
	populateOutputPath = appPath
	populateNoDigests = true
	populateCmd.Run(populateCmd, nil)

	appRoot, manifest, err := internal.ExtractKodApp(appPath, t.TempDir())
	if err != nil {
		t.Fatalf("extract no-digests .kodapp failed: %v", err)
	}
	if !manifest.Values.NoDigests {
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
