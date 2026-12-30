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
)

func saveS04PackageGlobals() func() {
	oldChartPath := chartPath
	oldChartRegistry := chartRegistry
	oldChartVersion := chartVersion
	oldHide := hideRegistries
	oldNamespaces := packageNamespacesFile
	oldOCI := packageOCI
	oldAllowLatest := packageAllowLatestTag
	oldOS := packageTargetOS
	oldArch := packageTargetArch
	oldWrongArch := packageWrongArchWarnOnly
	oldValues := valuesFiles
	return func() {
		chartPath = oldChartPath
		chartRegistry = oldChartRegistry
		chartVersion = oldChartVersion
		hideRegistries = oldHide
		packageNamespacesFile = oldNamespaces
		packageOCI = oldOCI
		packageAllowLatestTag = oldAllowLatest
		packageTargetOS = oldOS
		packageTargetArch = oldArch
		packageWrongArchWarnOnly = oldWrongArch
		valuesFiles = oldValues
		for _, name := range []string{"chart-version", "os", "arch", "oci", "namespaces", "wrong-arch-warn-only", "allow-latest-tag"} {
			if flag := packageCmd.Flags().Lookup(name); flag != nil {
				flag.Changed = false
			}
		}
	}
}

func resetS04PackageFlags() {
	for _, name := range []string{"chart-version", "os", "arch", "oci", "namespaces", "wrong-arch-warn-only", "allow-latest-tag"} {
		if flag := packageCmd.Flags().Lookup(name); flag != nil {
			flag.Changed = false
		}
	}
}

func makeS04Chart(t *testing.T) string {
	t.Helper()
	chartDir := filepath.Join(t.TempDir(), "demo")
	if err := os.MkdirAll(chartDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartDir, "Chart.yaml"), []byte("apiVersion: v2\nname: demo\nversion: 1.0.0\nappVersion: \"1.0.0\"\ntype: application\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartDir, "values.yaml"), []byte("image:\n  registry: docker.io\n  repository: example/app\n  tag: 1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return chartDir
}

func setupS04PackagingTools(t *testing.T) string {
	t.Helper()
	binDir := filepath.Join(t.TempDir(), "bin")
	installFakeCommand(t, binDir, "skopeo", fakeHelmfileSkopeo)
	installFakeCommand(t, binDir, "helm", "#!/bin/sh\nexit 0\n")
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("SKOPEO_LOG", filepath.Join(t.TempDir(), "skopeo.log"))
	t.Setenv("TMPDIR", t.TempDir())
	return binDir
}

func writeS04NamespacesFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kod-namespaces.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const s04NamespacesContent = `# preserve this comment exactly
format: kod-namespaces
formatVersion: "1"
namespaces:
  - name: myapp
    labels:
      istio-injection: enabled
    annotations:
      example.com/owner: platform-team
`

func extractPackageRoot(t *testing.T, packagePath string) string {
	t.Helper()
	extractDir := t.TempDir()
	cmd := exec.Command("tar", "-xJf", packagePath, "-C", extractDir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("extract package %s failed: %v: %s", packagePath, err, output)
	}
	entries, err := os.ReadDir(extractDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			return filepath.Join(extractDir, entry.Name())
		}
	}
	t.Fatalf("no top-level folder in package %s", packagePath)
	return ""
}

func TestPackageChartNamespacesEmbeddedBytesAndOmittedOption(t *testing.T) {
	restore := saveS04PackageGlobals()
	defer restore()
	setupS04PackagingTools(t)
	chartDir := makeS04Chart(t)
	namespacesPath := writeS04NamespacesFile(t, s04NamespacesContent)

	resetS04PackageFlags()
	chartPath = chartDir
	chartRegistry = ""
	chartVersion = ""
	valuesFiles = nil
	hideRegistries = nil
	packageNamespacesFile = namespacesPath
	packageOCI = false
	packageAllowLatestTag = false
	packageTargetOS = runtime.GOOS
	packageTargetArch = runtime.GOARCH
	packageWrongArchWarnOnly = false
	packageCmd.Run(packageCmd, nil)

	pkgPath := internal.ArchiveFilenameForPlatform(filepath.Join(os.TempDir(), "kod-demo-1.0.0.kodpkg"), runtime.GOOS, runtime.GOARCH)
	root := extractPackageRoot(t, pkgPath)
	embedded, err := os.ReadFile(filepath.Join(root, "kod-namespaces.yaml"))
	if err != nil {
		t.Fatalf("packaged chart missing kod-namespaces.yaml: %v", err)
	}
	if string(embedded) != s04NamespacesContent {
		t.Fatalf("embedded namespaces bytes changed:\n got: %q\nwant: %q", embedded, s04NamespacesContent)
	}

	// Package again without --namespaces and verify the file is absent.
	restore()
	restore = saveS04PackageGlobals()
	defer restore()
	setupS04PackagingTools(t)
	resetS04PackageFlags()
	chartPath = chartDir
	chartRegistry = ""
	chartVersion = ""
	valuesFiles = nil
	hideRegistries = nil
	packageNamespacesFile = ""
	packageOCI = false
	packageAllowLatestTag = false
	packageTargetOS = runtime.GOOS
	packageTargetArch = runtime.GOARCH
	packageWrongArchWarnOnly = false
	packageCmd.Run(packageCmd, nil)
	pkgPath = internal.ArchiveFilenameForPlatform(filepath.Join(os.TempDir(), "kod-demo-1.0.0.kodpkg"), runtime.GOOS, runtime.GOARCH)
	root = extractPackageRoot(t, pkgPath)
	if _, err := os.Stat(filepath.Join(root, "kod-namespaces.yaml")); !os.IsNotExist(err) {
		t.Fatalf("unexpected kod-namespaces.yaml without --namespaces: %v", err)
	}
}

func TestPackageHelmfileWithNamespacesEmbeddedBytes(t *testing.T) {
	setupHelmfileTestTools(t)
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })
	_, helmfilePath := writeHelmfileTestInput(t)
	namespacesBytes := []byte(s04NamespacesContent)
	result, err := packageHelmfileWithNamespaces(helmfilePath, nil, namespacesBytes, "linux", "amd64", nil, false)
	if err != nil {
		t.Fatalf("packageHelmfileWithNamespaces failed: %v", err)
	}
	root := extractPackageRoot(t, result.PackagePath)
	embedded, err := os.ReadFile(filepath.Join(root, "kod-namespaces.yaml"))
	if err != nil {
		t.Fatalf("packaged Helmfile missing kod-namespaces.yaml: %v", err)
	}
	if string(embedded) != string(namespacesBytes) {
		t.Fatalf("embedded Helmfile namespaces bytes changed:\n got: %q\nwant: %q", embedded, namespacesBytes)
	}
	if _, err := internal.LoadNamespacesFromPackageDir(root); err != nil {
		t.Fatalf("embedded Helmfile namespaces file does not validate: %v", err)
	}
}

func TestPackageNamespacesValidationRejectedBeforePackaging(t *testing.T) {
	chartDir := makeS04Chart(t)
	invalidPath := writeS04NamespacesFile(t, "format: kod-namespaces\nformatVersion: \"1\"\nnamespaces:\n  - name: myapp\n  - name: myapp\n")
	err := validatePackageInputs(packageInputs{
		ChartPath:      chartDir,
		NamespacesFile: invalidPath,
	})
	if err == nil || !strings.Contains(err.Error(), "--namespaces") || !strings.Contains(err.Error(), "duplicated") {
		t.Fatalf("invalid namespaces file was not rejected clearly: %v", err)
	}
}

func makeS04TestKodpkgWithNamespaces(t *testing.T, dir string, namespacesBytes []byte) string {
	t.Helper()
	pkgPath := makeCmdTestKodpkg(t, dir)
	extractDir := t.TempDir()
	cmd := exec.Command("tar", "-xJf", pkgPath, "-C", extractDir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("extract test package failed: %v: %s", err, output)
	}
	if err := os.WriteFile(filepath.Join(extractDir, "kod-demo-1.0.0", "kod-namespaces.yaml"), namespacesBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("tar", "-C", extractDir, "-cJf", pkgPath, "kod-demo-1.0.0")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("repack test package failed: %v: %s", err, output)
	}
	return pkgPath
}

func TestPopulateCopiesNamespacesFileIntoKodapp(t *testing.T) {
	work := t.TempDir()
	binDir := filepath.Join(t.TempDir(), "bin")
	installFakeCommand(t, binDir, "skopeo", fakeSkopeoScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("SKOPEO_LOG", filepath.Join(t.TempDir(), "skopeo.log"))
	nsBytes := []byte(s04NamespacesContent)
	pkgPath := makeS04TestKodpkgWithNamespaces(t, work, nsBytes)
	rawAppPath := filepath.Join(work, "kod-demo-ns.kodapp")
	appPath := internal.ArchiveFilenameForPlatform(rawAppPath, runtime.GOOS, "amd64")
	restore := savePopulateGlobals()
	defer restore()
	populatePackagePath = pkgPath
	populateRegistryUrl = "https://registry.example"
	populateProjectFolder = "kod/containers"
	populateOutputPath = rawAppPath
	populateNoDigests = false
	populateAllowLatestTag = false
	populateCmd.Run(populateCmd, nil)
	extracted, err := internal.ExtractKodApp(appPath, t.TempDir())
	if err != nil {
		t.Fatalf("extract generated .kodapp failed: %v", err)
	}
	appNamespaces, err := os.ReadFile(filepath.Join(extracted.RootFolder, "kod-namespaces.yaml"))
	if err != nil {
		t.Fatalf(".kodapp missing kod-namespaces.yaml: %v", err)
	}
	if string(appNamespaces) != string(nsBytes) {
		t.Fatalf(".kodapp namespaces bytes changed: got %q want %q", appNamespaces, nsBytes)
	}
}
