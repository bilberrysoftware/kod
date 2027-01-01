/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"kod/internal"
	"kod/internal/supplychain"
	"kod/types"
)

func TestBuildSanitiseRegistryMapDeterministic(t *testing.T) {
	regMap := buildSanitiseRegistryMap([]string{"ghcr.io", "registry.corp.example:5000", "ghcr.io", "", "docker.io"})
	want := map[string]string{
		"docker.io":                  "kod-registry-1.invalid",
		"ghcr.io":                    "kod-registry-2.invalid",
		"registry.corp.example:5000": "kod-registry-3.invalid",
	}
	if len(regMap) != len(want) {
		t.Fatalf("registry map = %#v, want %#v", regMap, want)
	}
	for orig, neutral := range want {
		if regMap[orig] != neutral {
			t.Fatalf("registry map[%q] = %q, want %q (map=%#v)", orig, regMap[orig], neutral, regMap)
		}
	}
	if _, ok := regMap[""]; ok {
		t.Fatal("empty registry must not be mapped")
	}
}

func TestNeutraliseContainersAndSkippedRegistries(t *testing.T) {
	regMap := map[string]string{"internal.registry.test:5000": "kod-registry-1.invalid"}
	containers := []types.ContainerImage{{Registry: "internal.registry.test:5000", Repository: "team/app", Tag: "1.2.3", Digest: "sha256:abc"}}
	skipped := []types.SkippedContainer{{Registry: "internal.registry.test:5000", Repository: "team/skip", Tag: "1.0.0", Reason: "test"}}

	neutralContainers := neutraliseContainerRegistries(containers, regMap)
	if neutralContainers[0].Registry != "kod-registry-1.invalid" || neutralContainers[0].Repository != "team/app" || neutralContainers[0].Tag != "1.2.3" || neutralContainers[0].Digest != "sha256:abc" {
		t.Fatalf("neutralised container = %#v", neutralContainers[0])
	}
	if containers[0].Registry != "internal.registry.test:5000" {
		t.Fatalf("input containers mutated: %#v", containers[0])
	}
	neutralSkipped := neutraliseSkippedRegistries(skipped, regMap)
	if neutralSkipped[0].Registry != "kod-registry-1.invalid" || neutralSkipped[0].Repository != "team/skip" {
		t.Fatalf("neutralised skipped = %#v", neutralSkipped[0])
	}
}

func TestApplySanitiseToPackageRewritesTextAndPaths(t *testing.T) {
	tempPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tempPath, "containers", "internal.registry.test:5000", "team", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	binaryArchive := []byte{0x00, 0x01, 'i', 'n', 't', 'e', 'r', 'n', 'a', 'l'}
	if err := os.WriteFile(filepath.Join(tempPath, "containers", "internal.registry.test:5000", "team", "app", "1.2.3.tar"), binaryArchive, 0o644); err != nil {
		t.Fatal(err)
	}
	chartDir := filepath.Join(tempPath, "charts", "demo-1.0.0", "templates")
	if err := os.MkdirAll(chartDir, 0o755); err != nil {
		t.Fatal(err)
	}
	values := "image:\n  registry: internal.registry.test:5000\n  repository: team/app\n  tag: 1.2.3\n"
	if err := os.WriteFile(filepath.Join(tempPath, "charts", "demo-1.0.0", "values.yaml"), []byte(values), 0o644); err != nil {
		t.Fatal(err)
	}
	template := "image: internal.registry.test:5000/team/app:1.2.3\n"
	if err := os.WriteFile(filepath.Join(chartDir, "deployment.yaml"), []byte(template), 0o644); err != nil {
		t.Fatal(err)
	}
	hints := "images:\n  - parentPath: image\n    registryPath: registry\n    repositoryPath: repository\n    tagPath: tag\n    packagedImage:\n      registry: internal.registry.test:5000\n      repository: team/app\n      tag: 1.2.3\n"
	if err := os.WriteFile(filepath.Join(tempPath, "charts", "demo-1.0.0-hints.yaml"), []byte(hints), 0o644); err != nil {
		t.Fatal(err)
	}

	regMap := buildSanitiseRegistryMap([]string{"internal.registry.test:5000"})
	if err := applySanitiseToPackage(tempPath, regMap); err != nil {
		t.Fatalf("applySanitiseToPackage failed: %v", err)
	}

	if _, err := os.Stat(filepath.Join(tempPath, "containers", "kod-registry-1.invalid", "team", "app", "1.2.3.tar")); err != nil {
		t.Fatalf("renamed container archive missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tempPath, "containers", "internal.registry.test:5000")); !os.IsNotExist(err) {
		t.Fatalf("original registry container directory still present: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(tempPath, "containers", "kod-registry-1.invalid", "team", "app", "1.2.3.tar")); err != nil || !bytes.Equal(got, binaryArchive) {
		t.Fatalf("binary archive changed: %v %v", err, got)
	}
	if err := filepath.WalkDir(tempPath, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			return nil
		}
		if strings.Contains(string(data), "internal.registry.test") {
			t.Fatalf("text file still contains original registry name: %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rewrittenValues, err := os.ReadFile(filepath.Join(tempPath, "charts", "demo-1.0.0", "values.yaml"))
	if err != nil || !strings.Contains(string(rewrittenValues), "kod-registry-1.invalid") {
		t.Fatalf("values.yaml not rewritten: %v %s", err, rewrittenValues)
	}
}

func TestApplySanitiseToPackageOverlappingRegistryHosts(t *testing.T) {
	tempPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tempPath, "charts", "demo-1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	values := "registryLong: registry.example.com/team/app\nregistryShort: example.com/team/app\n"
	if err := os.WriteFile(filepath.Join(tempPath, "charts", "demo-1.0.0", "values.yaml"), []byte(values), 0o644); err != nil {
		t.Fatal(err)
	}
	regMap := buildSanitiseRegistryMap([]string{"example.com", "registry.example.com"})
	if regMap["example.com"] != "kod-registry-1.invalid" || regMap["registry.example.com"] != "kod-registry-2.invalid" {
		t.Fatalf("unexpected sorted registry map: %#v", regMap)
	}
	if err := applySanitiseToPackage(tempPath, regMap); err != nil {
		t.Fatalf("applySanitiseToPackage failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(tempPath, "charts", "demo-1.0.0", "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, "registry.kod-registry-1.invalid") {
		t.Fatalf("overlapping registry host was partially rewritten:\n%s", text)
	}
	if !strings.Contains(text, "registryLong: kod-registry-2.invalid/team/app") || !strings.Contains(text, "registryShort: kod-registry-1.invalid/team/app") {
		t.Fatalf("overlapping registry hosts were not rewritten correctly:\n%s", text)
	}
}

func TestValidatePackageSanitiseFlags(t *testing.T) {
	if err := validatePackageSanitiseFlags(true, nil); err != nil {
		t.Fatalf("sanitise alone should be allowed: %v", err)
	}
	if err := validatePackageSanitiseFlags(false, []string{"internal"}); err != nil {
		t.Fatalf("hide-registries alone should be allowed: %v", err)
	}
	if err := validatePackageSanitiseFlags(true, []string{"internal"}); err == nil || !strings.Contains(err.Error(), "cannot be combined with -H/--hide-registries") {
		t.Fatalf("expected combined flags error, got %v", err)
	}
}

func TestCleanupTempPathsRemovesOnlyListedFolders(t *testing.T) {
	base := t.TempDir()
	workFolder := filepath.Join(base, "kod-package-demo-1.0.0")
	keepFolder := filepath.Join(base, "keep")
	if err := os.MkdirAll(workFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(keepFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	cleanupTempPaths([]string{workFolder, workFolder, "", keepFolder + "/missing"})
	if _, err := os.Stat(workFolder); !os.IsNotExist(err) {
		t.Fatalf("working folder still exists: %v", err)
	}
	if _, err := os.Stat(keepFolder); err != nil {
		t.Fatalf("unlisted folder was removed: %v", err)
	}
}

func TestPackageCleanupAndSanitiseFlagRegistration(t *testing.T) {
	for _, name := range []string{"cleanup", "sanitise"} {
		flag := packageCmd.Flags().Lookup(name)
		if flag == nil || flag.DefValue != "false" {
			t.Fatalf("package --%s flag missing or default not false: %#v", name, flag)
		}
	}
}

func TestPackageChartSanitiseCleanupAndVerify(t *testing.T) {
	restore := saveS04PackageGlobals()
	defer restore()
	setupS04PackagingTools(t)
	chartDir := makeS04Chart(t)
	const originalHost = "internal.registry.test:5000"
	values := "image:\n  registry: " + originalHost + "\n  repository: example/app\n  tag: 1.0.0\n"
	if err := os.WriteFile(filepath.Join(chartDir, "values.yaml"), []byte(values), 0o644); err != nil {
		t.Fatal(err)
	}

	resetS04PackageFlags()
	chartPath = chartDir
	chartRegistry = ""
	chartVersion = ""
	valuesFiles = nil
	hideRegistries = nil
	packageNamespacesFile = ""
	packageOCI = false
	packageAllowLatestTag = false
	packageResolveLatestTag = true
	packageNoResolveLatestTag = false
	packageWrongArchWarnOnly = false
	packageCleanup = true
	packageSanitise = true
	packageTargetOS = runtime.GOOS
	packageTargetArch = runtime.GOARCH
	packageCmd.Run(packageCmd, nil)

	pkgPath := internal.ArchiveFilenameForPlatform(filepath.Join(os.TempDir(), "kod-demo-1.0.0.kodpkg"), runtime.GOOS, runtime.GOARCH)
	t.Cleanup(func() {
		for _, suffix := range []string{"", ".sha256", ".sig.json", ".sbom.sig.json"} {
			_ = os.Remove(pkgPath + suffix)
		}
	})
	root := extractPackageRoot(t, pkgPath)
	if err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			return nil
		}
		if strings.Contains(string(data), originalHost) || strings.Contains(string(data), "internal.registry.test") {
			t.Fatalf("packaged text file still contains original registry name: %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "containers", "kod-registry-1.invalid", "example", "app", "1.0.0.tar")); err != nil {
		t.Fatalf("neutral container archive missing: %v", err)
	}
	hintsData, err := os.ReadFile(filepath.Join(root, "charts", "demo-1.0.0-hints.yaml"))
	if err != nil || !strings.Contains(string(hintsData), "kod-registry-1.invalid") {
		t.Fatalf("hints file not sanitised: %v %s", err, hintsData)
	}
	pkgData, err := os.ReadFile(filepath.Join(root, "kod-package.yaml"))
	if err != nil || !strings.Contains(string(pkgData), "kod-registry-1.invalid") {
		t.Fatalf("kod-package.yaml not sanitised: %v %s", err, pkgData)
	}
	// Cleanup removes the working folder but preserves the final package and sidecars.
	if _, err := os.Stat(filepath.Join(os.TempDir(), "kod-package-demo-1.0.0")); !os.IsNotExist(err) {
		t.Fatalf("package working folder was not cleaned up: %v", err)
	}
	for _, suffix := range []string{"", ".sha256", ".sig.json", ".sbom.sig.json"} {
		if _, err := os.Stat(pkgPath + suffix); err != nil {
			t.Fatalf("package output %s missing after cleanup: %v", pkgPath+suffix, err)
		}
	}
	if sourceData, err := os.ReadFile(filepath.Join(chartDir, "values.yaml")); err != nil || string(sourceData) != values {
		t.Fatalf("source chart values changed: %v %s", err, sourceData)
	}
	if _, err := supplychain.VerifyArchive(pkgPath, supplychain.VerifyOptions{TrustAnchorPath: os.Getenv(supplychain.EnvTrustAnchorFile)}); err != nil {
		t.Fatalf("sanitised signed package failed verification: %v", err)
	}
}

func TestPackageResolveLatestTagDefaultResolvesAndWarns(t *testing.T) {
	restore := saveS04PackageGlobals()
	defer restore()
	setupFakeResolveLatestSkopeo(t, []string{"latest", "v1.0"})
	binDir := filepath.Join(t.TempDir(), "bin-helm")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	installFakeCommand(t, binDir, "helm", "#!/bin/sh\nexit 0\n")
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	chartDir := makeS04Chart(t)
	values := "image:\n  registry: docker.io\n  repository: example/app\n  tag: latest\n"
	if err := os.WriteFile(filepath.Join(chartDir, "values.yaml"), []byte(values), 0o644); err != nil {
		t.Fatal(err)
	}

	resetS04PackageFlags()
	chartPath = chartDir
	chartRegistry = ""
	chartVersion = ""
	valuesFiles = nil
	hideRegistries = nil
	packageNamespacesFile = ""
	packageOCI = false
	packageAllowLatestTag = false
	packageResolveLatestTag = true
	packageNoResolveLatestTag = false
	packageWrongArchWarnOnly = false
	packageCleanup = false
	packageSanitise = false
	packageTargetOS = runtime.GOOS
	packageTargetArch = runtime.GOARCH

	stdout, _, _ := captureEmit(t, func() error {
		packageCmd.Run(packageCmd, nil)
		return nil
	})
	if strings.Contains(stdout, "\x1b[") {
		t.Fatalf("non-TTY package output contains ANSI escapes: %q", stdout)
	}
	if !strings.Contains(stdout, "resolved latest-tag image") || !strings.Contains(stdout, "--no-resolve-latest-tag") {
		t.Fatalf("expected default resolution warning, got:\n%s", stdout)
	}
	pkgPath := internal.ArchiveFilenameForPlatform(filepath.Join(os.TempDir(), "kod-demo-1.0.0.kodpkg"), runtime.GOOS, runtime.GOARCH)
	t.Cleanup(func() {
		for _, suffix := range []string{"", ".sha256", ".sig.json", ".sbom.sig.json"} {
			_ = os.Remove(pkgPath + suffix)
		}
	})
	root := extractPackageRoot(t, pkgPath)
	hintsData, err := os.ReadFile(filepath.Join(root, "charts", "demo-1.0.0-hints.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(hintsData), "tag: v1.0") || strings.Contains(string(hintsData), "tag: latest") {
		t.Fatalf("hints file does not use resolved alias tag:\n%s", hintsData)
	}
}

func TestPackageHelmfileSanitiseAndCleanup(t *testing.T) {
	requireOpenSSL(t)
	setupHelmfileTestTools(t)
	restore := saveS04PackageGlobals()
	defer restore()

	rootDir := t.TempDir()
	writeHelmfileTestChart(t, rootDir, "chart", "1.0.0")
	const originalHost = "internal.registry.test:5000"
	values := "image:\n  registry: " + originalHost + "\n  repository: example/app\n  tag: 1.0.0\n"
	if err := os.WriteFile(filepath.Join(rootDir, "chart", "values.yaml"), []byte(values), 0o644); err != nil {
		t.Fatal(err)
	}
	helmfilePath := filepath.Join(rootDir, "helmfile.yaml")
	helmfile := "releases:\n  - name: first\n    namespace: one\n    chart: ./chart\n"
	if err := os.WriteFile(helmfilePath, []byte(helmfile), 0o644); err != nil {
		t.Fatal(err)
	}

	resetS04PackageFlags()
	packageAllowLatestTag = false
	packageWrongArchWarnOnly = false
	packageResolveLatestTag = true
	packageNoResolveLatestTag = false
	packageCleanup = true
	packageSanitise = true
	result, err := packageHelmfileWithSigning(helmfilePath, nil, nil, "linux", "amd64", nil, false, "", nil, nil)
	if err != nil {
		t.Fatalf("packageHelmfileWithSigning failed: %v", err)
	}
	t.Cleanup(func() {
		for _, suffix := range []string{"", ".sha256", ".sig.json", ".sbom.sig.json"} {
			_ = os.Remove(result.PackagePath + suffix)
		}
	})
	if _, err := os.Stat(result.TempPath); !os.IsNotExist(err) {
		t.Fatalf("helmfile package working folder was not cleaned up: %v", err)
	}
	pkgRoot := extractPackageRoot(t, result.PackagePath)
	if err := filepath.WalkDir(pkgRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			return nil
		}
		if strings.Contains(string(data), "internal.registry.test") {
			t.Fatalf("helmfile package text file still contains original registry: %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(pkgRoot, "containers", "kod-registry-1.invalid", "example", "app", "1.0.0.tar")); err != nil {
		t.Fatalf("helmfile neutral container archive missing: %v", err)
	}
}
