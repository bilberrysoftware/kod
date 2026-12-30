/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kod/internal"
	"kod/types"
)

const s04DeployNamespacesContent = `format: kod-namespaces
formatVersion: "1"
namespaces:
  - name: myapp
    labels:
      istio-injection: enabled
    annotations:
      example.com/owner: platform-team
  - name: existing-ns
    labels:
      custom: keep
`

const s04OrderKubectlScript = `#!/bin/sh
if [ -n "${ORDER_LOG:-}" ]; then
  { printf 'kubectl'; for arg in "$@"; do printf ' %s' "$arg"; done; printf '\n'; } >> "$ORDER_LOG"
fi
if [ "$1" = "get" ] && [ "$2" = "namespace" ]; then
  name="$3"
  for existing in ${EXISTING_NAMESPACES:-}; do
    if [ "$existing" = "$name" ]; then echo "namespace/$name"; fi
  done
  exit 0
fi
if [ "$1" = "get" ] && [ "$2" = "namespaces" ]; then
  for name in ${OWNED_NAMESPACES:-}; do echo "namespace/$name"; done
  exit 0
fi
if [ "$1" = "create" ] && [ "${FAIL_CREATE_NAMESPACE:-}" = "$3" ]; then
  echo "simulated namespace create failure" >&2
  exit 1
fi
exit 0
`

const s04OrderHelmScript = `#!/bin/sh
if [ -n "${ORDER_LOG:-}" ]; then
  { printf 'helm'; for arg in "$@"; do printf ' %s' "$arg"; done; printf '\n'; } >> "$ORDER_LOG"
fi
if [ "${HELM_FAIL:-0}" = "1" ]; then
  echo "simulated helm failure" >&2
  exit 1
fi
exit 0
`

const s04OrderHelmfileScript = `#!/bin/sh
if [ "$1" = "--version" ] || [ "$1" = "version" ]; then
  echo "helmfile version 1.10.0"
  exit 0
fi
if [ "$1" = "list" ]; then
  echo "[]"
  exit 0
fi
if [ -n "${ORDER_LOG:-}" ]; then
  { printf 'helmfile'; for arg in "$@"; do printf ' %s' "$arg"; done; printf '\n'; } >> "$ORDER_LOG"
fi
if [ "${HELMFILE_FAIL:-0}" = "1" ]; then
  echo "simulated helmfile failure" >&2
  exit 1
fi
exit 0
`

const s04OrderSkopeoScript = `#!/bin/sh
if [ -n "${SKOPEO_LOG:-}" ]; then printf '%s\n' "$@" >> "$SKOPEO_LOG"; fi
if [ "$1" = "login" ]; then
  echo "fake-user"
  exit 0
fi
if [ "$1" = "inspect" ]; then
  if [ "$2" = "--config" ]; then
    echo '{"architecture":"amd64"}'
    exit 0
  fi
  echo '{"Name":"example/app","Digest":"sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","RepoTags":["1.0.0"],"Architecture":"amd64","Os":"linux"}'
  exit 0
fi
if [ "$1" = "copy" ]; then
  for arg in "$@"; do
    case "$arg" in
      docker-archive:*) dest="${arg#docker-archive:}" ;;
    esac
  done
  if [ -n "${dest:-}" ]; then
    mkdir -p "$(dirname "$dest")"
    printf 'fake archive\n' > "$dest"
  fi
  exit 0
fi
exit 0
`

func setupS04OrderTools(t *testing.T, withHelmfile bool) {
	t.Helper()
	binDir := filepath.Join(t.TempDir(), "bin")
	installFakeCommand(t, binDir, "kubectl", s04OrderKubectlScript)
	installFakeCommand(t, binDir, "helm", s04OrderHelmScript)
	installFakeCommand(t, binDir, "skopeo", s04OrderSkopeoScript)
	if withHelmfile {
		installFakeCommand(t, binDir, "helmfile", s04OrderHelmfileScript)
	}
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("ORDER_LOG", filepath.Join(t.TempDir(), "order.log"))
	t.Setenv("SKOPEO_LOG", filepath.Join(t.TempDir(), "skopeo.log"))
	t.Setenv("TMPDIR", t.TempDir())
}

func resetS04DeployFlags() {
	for _, name := range []string{"os", "arch", "registry", "project", "namespace", "deployment", "package", "values", "imagePullSecrets", "no-install", "cleanup", "create-secret", "no-digests", "wait", "allow-latest-tag", "insecure-no-verify"} {
		if flag := deployCmd.Flags().Lookup(name); flag != nil {
			flag.Changed = false
		}
	}
}

func setS04ChartDeployGlobals(pkgPath string, skip bool) {
	resetS04DeployFlags()
	packagePath = pkgPath
	deploymentName = "demo"
	targetNamespace = "default"
	registryUrl = "https://registry.example"
	projectFolder = "kod/containers"
	additionalImagePullSecrets = nil
	valuesFiles = nil
	skipInstall = skip
	cleanup = false
	createSecret = false
	noDigests = false
	helmWait = false
	deployAllowLatestTag = false
	deployTargetOS = runtime.GOOS
	deployTargetArch = runtime.GOARCH
}

func readOrderLog(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(os.Getenv("ORDER_LOG"))
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatal(err)
	}
	return string(data)
}

func TestDeployNamespacesCreatedBeforeHelmAndExitingNamespaceUntouched(t *testing.T) {
	work := t.TempDir()
	setupS04OrderTools(t, false)
	t.Setenv("EXISTING_NAMESPACES", "default existing-ns")
	pkgPath := makeS04TestKodpkgWithNamespaces(t, work, []byte(s04DeployNamespacesContent))
	restore := saveDeployGlobals()
	defer restore()
	setS04ChartDeployGlobals(pkgPath, false)
	deployCmd.Run(deployCmd, nil)
	log := readOrderLog(t)
	helmIdx := strings.Index(log, "helm upgrade")
	if helmIdx < 0 {
		t.Fatalf("helm upgrade was not invoked: %s", log)
	}
	for _, want := range []string{
		"kubectl create namespace myapp",
		"kubectl label namespace myapp istio-injection=enabled --overwrite",
		"kubectl annotate namespace myapp example.com/owner=platform-team --overwrite",
		"kubectl label namespace myapp app.kubernetes.io/managed-by=kod app.kubernetes.io/name=demo app.kubernetes.io/instance=demo --overwrite",
		"kubectl annotate namespace myapp kod.bilberrysoftware.com/package-version=1.0.0 --overwrite",
	} {
		idx := strings.Index(log, want)
		if idx < 0 {
			t.Fatalf("missing namespace command %q in log:\n%s", want, log)
		}
		if idx > helmIdx {
			t.Fatalf("namespace command %q occurred after helm upgrade:\n%s", want, log)
		}
	}
	if strings.Contains(log, "kubectl create namespace existing-ns") || strings.Contains(log, "kubectl label namespace existing-ns") || strings.Contains(log, "kubectl annotate namespace existing-ns") {
		t.Fatalf("existing namespace was modified:\n%s", log)
	}
	if !strings.Contains(log, "kubectl get namespace existing-ns --ignore-not-found -o name") {
		t.Fatalf("existing namespace existence was not checked:\n%s", log)
	}
}

func TestDeployWithoutNamespacesFileMakesNoExtraKubectlCalls(t *testing.T) {
	work := t.TempDir()
	setupS04OrderTools(t, false)
	t.Setenv("EXISTING_NAMESPACES", "default")
	pkgPath := makeCmdTestKodpkg(t, work)
	restore := saveDeployGlobals()
	defer restore()
	setS04ChartDeployGlobals(pkgPath, false)
	deployCmd.Run(deployCmd, nil)
	log := readOrderLog(t)
	if strings.Contains(log, "create namespace") || strings.Contains(log, "label namespace") || strings.Contains(log, "annotate namespace") {
		t.Fatalf("unexpected namespace setup without namespaces file:\n%s", log)
	}
	if !strings.Contains(log, "helm upgrade") {
		t.Fatalf("helm upgrade missing:\n%s", log)
	}
}

func TestDeployNamespaceFailureAbortsBeforeHelm(t *testing.T) {
	if os.Getenv("KOD_S04_DEPLOY_FAIL_HELPER") == "1" {
		restore := saveDeployGlobals()
		defer restore()
		setS04ChartDeployGlobals(os.Getenv("KOD_S04_PACKAGE"), false)
		deployCmd.Run(deployCmd, nil)
		return
	}
	work := t.TempDir()
	setupS04OrderTools(t, false)
	t.Setenv("EXISTING_NAMESPACES", "default")
	t.Setenv("FAIL_CREATE_NAMESPACE", "failns")
	nsContent := strings.Replace(s04DeployNamespacesContent, "name: myapp", "name: failns", 1)
	pkgPath := makeS04TestKodpkgWithNamespaces(t, work, []byte(nsContent))
	cmd := exec.Command(os.Args[0], "-test.run=^TestDeployNamespaceFailureAbortsBeforeHelm$")
	cmd.Env = append(os.Environ(),
		"KOD_S04_DEPLOY_FAIL_HELPER=1",
		"KOD_S04_PACKAGE="+pkgPath,
	)
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected deploy failure, got success: %s", output)
	}
	log := readOrderLog(t)
	if !strings.Contains(log, "kubectl create namespace failns") {
		t.Fatalf("expected namespace create attempt before failure: %s", log)
	}
	if strings.Contains(log, "helm upgrade") {
		t.Fatalf("helm upgrade ran after namespace failure: %s", log)
	}
}

func TestDeployNoInstallSkipsNamespaces(t *testing.T) {
	if os.Getenv("KOD_S04_DEPLOY_NOINSTALL_HELPER") == "1" {
		restore := saveDeployGlobals()
		defer restore()
		setS04ChartDeployGlobals(os.Getenv("KOD_S04_PACKAGE"), true)
		deployCmd.Run(deployCmd, nil)
		return
	}
	work := t.TempDir()
	setupS04OrderTools(t, false)
	pkgPath := makeS04TestKodpkgWithNamespaces(t, work, []byte(s04DeployNamespacesContent))
	cmd := exec.Command(os.Args[0], "-test.run=^TestDeployNoInstallSkipsNamespaces$")
	cmd.Env = append(os.Environ(),
		"KOD_S04_DEPLOY_NOINSTALL_HELPER=1",
		"KOD_S04_PACKAGE="+pkgPath,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("no-install deploy failed: %v: %s", err, output)
	}
	log := readOrderLog(t)
	if strings.Contains(log, "kubectl") || strings.Contains(log, "helm upgrade") {
		t.Fatalf("no-install deploy made namespace or Helm calls:\n%s", log)
	}
}

func TestDeployHelmfileNamespacesAppliedBeforeHelmfileSync(t *testing.T) {
	setupHelmfileTestTools(t)
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })
	_, helmfilePath := writeHelmfileTestInput(t)
	result, err := packageHelmfileWithNamespaces(helmfilePath, nil, []byte(s04DeployNamespacesContent), "linux", "amd64", nil, false)
	if err != nil {
		t.Fatalf("package helmfile failed: %v", err)
	}
	setupS04OrderTools(t, true)
	t.Setenv("EXISTING_NAMESPACES", "default")
	restore := saveDeployGlobals()
	defer restore()
	resetS04DeployFlags()
	packagePath = result.PackagePath
	deploymentName = ""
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
	deployAllowLatestTag = false
	deployTargetOS = runtime.GOOS
	deployTargetArch = runtime.GOARCH
	deployCmd.Run(deployCmd, nil)
	log := readOrderLog(t)
	syncIdx := strings.Index(log, "helmfile sync")
	if syncIdx < 0 {
		t.Fatalf("helmfile sync was not invoked: %s", log)
	}
	createIdx := strings.Index(log, "kubectl create namespace myapp")
	if createIdx < 0 || createIdx > syncIdx {
		t.Fatalf("namespace setup did not precede helmfile sync:\n%s", log)
	}
	for _, want := range []string{
		"app.kubernetes.io/managed-by=kod",
		"app.kubernetes.io/name=" + result.PackageName,
		"app.kubernetes.io/instance=" + result.PackageName,
		"kod.bilberrysoftware.com/package-version=" + result.Version,
	} {
		if !strings.Contains(log, want) {
			t.Fatalf("missing Helmfile ownership metadata %q:\n%s", want, log)
		}
	}
}

func TestDeployKodappAppliesNamespacesBeforeHelm(t *testing.T) {
	work := t.TempDir()
	populateBin := filepath.Join(t.TempDir(), "populate-bin")
	installFakeCommand(t, populateBin, "skopeo", fakeSkopeoScript)
	t.Setenv("PATH", populateBin+":/usr/bin:/bin")
	t.Setenv("SKOPEO_LOG", filepath.Join(t.TempDir(), "populate-skopeo.log"))
	t.Setenv("TMPDIR", t.TempDir())
	pkgPath := makeS04TestKodpkgWithNamespaces(t, work, []byte(s04DeployNamespacesContent))
	rawAppPath := filepath.Join(work, "kod-demo-ns.kodapp")
	appPath := internal.ArchiveFilenameForPlatform(rawAppPath, runtime.GOOS, "amd64")
	restorePopulate := savePopulateGlobals()
	defer restorePopulate()
	populatePackagePath = pkgPath
	populateRegistryUrl = "https://registry.example"
	populateProjectFolder = "kod/containers"
	populateOutputPath = rawAppPath
	populateNoDigests = false
	populateAllowLatestTag = false
	populateCmd.Run(populateCmd, nil)

	setupS04OrderTools(t, false)
	t.Setenv("EXISTING_NAMESPACES", "default")
	restoreDeploy := saveDeployGlobals()
	defer restoreDeploy()
	resetS04DeployFlags()
	packagePath = appPath
	deploymentName = "demo"
	targetNamespace = "default"
	registryUrl = ""
	projectFolder = "kod/containers"
	additionalImagePullSecrets = nil
	valuesFiles = nil
	skipInstall = false
	cleanup = false
	createSecret = false
	noDigests = false
	helmWait = false
	deployAllowLatestTag = false
	deployTargetOS = runtime.GOOS
	deployTargetArch = runtime.GOARCH
	deployCmd.Run(deployCmd, nil)
	log := readOrderLog(t)
	helmIdx := strings.Index(log, "helm upgrade")
	createIdx := strings.Index(log, "kubectl create namespace myapp")
	if helmIdx < 0 || createIdx < 0 || createIdx > helmIdx {
		t.Fatalf("kodapp namespace setup did not precede helm upgrade:\n%s", log)
	}
	if !strings.Contains(log, "app.kubernetes.io/managed-by=kod app.kubernetes.io/name=demo app.kubernetes.io/instance=demo") {
		t.Fatalf("kodapp ownership labels missing:\n%s", log)
	}
}

func TestDestroyChartUninstallsThenDeletesOwnedNamespaces(t *testing.T) {
	setupS04OrderTools(t, false)
	t.Setenv("OWNED_NAMESPACES", "myapp backend")
	pkg := types.Package{Type: "helm", Name: "demo", Version: "1.0.0"}
	if err := destroyPackage(t.TempDir(), pkg, "demo", "default", false, nil); err != nil {
		t.Fatalf("destroyPackage failed: %v", err)
	}
	log := readOrderLog(t)
	helmIdx := strings.Index(log, "helm uninstall demo --namespace default --ignore-not-found")
	listIdx := strings.Index(log, "kubectl get namespaces -l app.kubernetes.io/managed-by=kod,app.kubernetes.io/name=demo,app.kubernetes.io/instance=demo -o name")
	deleteIdx := strings.Index(log, "kubectl delete namespace myapp --wait=true")
	if helmIdx < 0 || listIdx < 0 || deleteIdx < 0 {
		t.Fatalf("missing expected destroy commands:\n%s", log)
	}
	if helmIdx > listIdx || listIdx > deleteIdx {
		t.Fatalf("release teardown did not precede namespace selection/deletion:\n%s", log)
	}
	if !strings.Contains(log, "kubectl delete namespace backend --wait=true") {
		t.Fatalf("second owned namespace was not deleted:\n%s", log)
	}
	if strings.Contains(log, "delete namespace pre-existing") {
		t.Fatalf("pre-existing namespace was deleted:\n%s", log)
	}
}

func TestDestroyChartAbortsBeforeNamespaceDeletionWhenUninstallFails(t *testing.T) {
	setupS04OrderTools(t, false)
	t.Setenv("HELM_FAIL", "1")
	t.Setenv("OWNED_NAMESPACES", "myapp")
	pkg := types.Package{Type: "helm", Name: "demo", Version: "1.0.0"}
	err := destroyPackage(t.TempDir(), pkg, "demo", "default", false, nil)
	if err == nil || !strings.Contains(err.Error(), "helm uninstall failed") {
		t.Fatalf("expected helm uninstall error, got %v", err)
	}
	log := readOrderLog(t)
	if strings.Contains(log, "kubectl") {
		t.Fatalf("namespace deletion attempted after failed uninstall:\n%s", log)
	}
}

func TestDestroyHelmfileRunsOfflineDestroyBeforeNamespaceDeletion(t *testing.T) {
	setupS04OrderTools(t, true)
	t.Setenv("OWNED_NAMESPACES", "myapp")
	tmpFolder := t.TempDir()
	chartFolder := filepath.Join(tmpFolder, "charts", "demo-1.0.0")
	if err := os.MkdirAll(chartFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartFolder, "Chart.yaml"), []byte("apiVersion: v2\nname: demo\nversion: 1.0.0\nappVersion: \"1.0.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	helmfileDir := filepath.Join(tmpFolder, "helmfile")
	if err := os.MkdirAll(helmfileDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(helmfileDir, "helmfile.yaml"), []byte("releases:\n  - name: demo\n    namespace: demo-ns\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stateValues := filepath.Join(t.TempDir(), "state-values.yaml")
	if err := os.WriteFile(stateValues, []byte("releases: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkg := types.Package{
		Type: "helmfile", Name: "hf", Version: "1.2.3",
		Helmfile: &types.HelmfilePackage{
			File:   "helmfile/helmfile.yaml",
			Charts: []types.HelmfileChart{{Key: "demo-1.0.0", Name: "demo", Version: "1.0.0"}},
			Releases: []types.HelmfileRelease{{
				Name: "demo", Namespace: "demo-ns", ChartKey: "demo-1.0.0", ChartVersion: "1.0.0",
			}},
		},
		Deploy: &types.DeploySpec{List: []types.DeployListEntry{{Name: "demo", Namespace: "demo-ns", Chart: "demo-1.0.0", Version: "1.0.0"}}},
	}
	if err := destroyPackage(tmpFolder, pkg, "", "default", false, []string{stateValues}); err != nil {
		t.Fatalf("destroyPackage Helmfile failed: %v", err)
	}
	log := readOrderLog(t)
	destroyIdx := strings.Index(log, "helmfile destroy --file ")
	listIdx := strings.Index(log, "kubectl get namespaces -l app.kubernetes.io/managed-by=kod,app.kubernetes.io/name=hf,app.kubernetes.io/instance=hf -o name")
	if destroyIdx < 0 || listIdx < 0 || destroyIdx > listIdx {
		t.Fatalf("helmfile destroy did not precede namespace deletion:\n%s", log)
	}
	for _, want := range []string{"--skip-deps", "--skip-refresh", "--state-values-file " + stateValues, "helmfile/deploy-helmfile.yaml"} {
		if !strings.Contains(log, want) {
			t.Fatalf("helmfile destroy missing %q:\n%s", want, log)
		}
	}
}

func TestDestroyHelmfileRejectsExplicitNamespace(t *testing.T) {
	setupS04OrderTools(t, true)
	pkg := types.Package{
		Type: "helmfile", Name: "hf", Version: "1.2.3",
		Helmfile: &types.HelmfilePackage{File: "helmfile/helmfile.yaml"},
		Deploy:   &types.DeploySpec{List: []types.DeployListEntry{{Name: "demo", Namespace: "demo-ns", Chart: "demo-1.0.0", Version: "1.0.0"}}},
	}
	if err := destroyPackage(t.TempDir(), pkg, "", "custom", true, nil); err == nil || !strings.Contains(err.Error(), "-n/--namespace cannot be used") {
		t.Fatalf("expected explicit namespace rejection, got %v", err)
	}
	if log := readOrderLog(t); log != "" {
		t.Fatalf("helmfile/kubectl commands ran despite rejected flag: %s", log)
	}
}
