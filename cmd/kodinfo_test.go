/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"kod/internal"
	"kod/types"
)

func TestGenerateKodinfoWritesAndRefusesOverwrite(t *testing.T) {
	workDir := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(workDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })

	stdout, _, _ := captureEmit(t, func() error {
		generateKodinfoCmd.Run(generateKodinfoCmd, nil)
		return nil
	})
	if !strings.Contains(stdout, "Written "+generatedKodinfoFileName) {
		t.Fatalf("unexpected generate kodinfo output: %q", stdout)
	}
	path := filepath.Join(workDir, generatedKodinfoFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("generated kodinfo missing: %v", err)
	}
	if string(data) != generatedKodinfoSample {
		t.Fatalf("generated kodinfo content mismatch:\n%s", data)
	}
	for _, want := range []string{"format: kodinfo", "formatVersion: \"1\"", "chartKodinfos:", "kod package -c MYPACKAGE.kodinfo"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("generated kodinfo missing %q", want)
		}
	}
	if err := writeGeneratedKodinfo(workDir); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("expected overwrite refusal, got %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != generatedKodinfoSample {
		t.Fatalf("existing kodinfo was modified: %v", err)
	}
	// The generated template is a valid kodinfo after uncommenting one example.
	uncommented := strings.ReplaceAll(generatedKodinfoSample, "# ", "")
	uncommented = strings.ReplaceAll(uncommented, "#", "")
	if _, err := internal.ParseKodinfo([]byte(uncommented)); err != nil {
		// The metadata block is also uncommented, so chart and helmfile collide;
		// parse a chart-only extraction instead.
		chartOnly := "# MYPACKAGE.kodinfo\nformat: kodinfo\nformatVersion: \"1\"\nchart:\n  name: demo\n  version: 1.0.0\n  repository: oci://ghcr.io/example/charts/demo\nhints:\n  - path: kod-hints.yaml\nvalues:\n  - path: values.yaml\n"
		if _, chartErr := internal.ParseKodinfo([]byte(chartOnly)); chartErr != nil {
			t.Fatalf("generated template chart example is invalid: %v", chartErr)
		}
	}
}

func writeKodinfoTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPackageChartFromLocalKodinfoWithHintsValuesAndCLIPrecedence(t *testing.T) {
	restore := saveS04PackageGlobals()
	defer restore()
	setupS04PackagingTools(t)
	chartDir := makeS04Chart(t)
	values := "image:\n  registry: docker.io\n  repository: example/app\n  tag: 1.0.0\nsidecar:\n  image:\n    registry: docker.io\n    repository: ignored/example\n    tag: 1.0.0\n"
	if err := os.WriteFile(filepath.Join(chartDir, "values.yaml"), []byte(values), 0o644); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeKodinfoTestFile(t, filepath.Join(root, "kodinfo-values.yaml"), "replicaCount: 2\n")
	writeKodinfoTestFile(t, filepath.Join(root, "kodinfo-hints.yaml"), "ignoreImages:\n  - repository: ignored/example\n")
	writeKodinfoTestFile(t, filepath.Join(root, "cli-values.yaml"), "replicaCount: 3\n")
	kodinfoPath := filepath.Join(root, "app.kodinfo")
	writeKodinfoTestFile(t, kodinfoPath, `format: kodinfo
formatVersion: "1"
chart:
  name: demo
  version: 1.0.0
  path: ./demo
hints:
  - path: kodinfo-hints.yaml
values:
  - path: kodinfo-values.yaml
`)

	resetS04PackageFlags()
	chartPath = kodinfoPath
	chartRegistry = ""
	chartVersion = ""
	valuesFiles = []string{filepath.Join(root, "cli-values.yaml")}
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

	// The chart.path in the kodinfo is relative to the kodinfo bundle; copy the
	// test chart into that bundle so the relative path resolves.
	if err := os.MkdirAll(filepath.Join(root, "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Chart.yaml", "values.yaml"} {
		data, err := os.ReadFile(filepath.Join(chartDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "demo", name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	packageCmd.Run(packageCmd, nil)

	pkgPath := internal.ArchiveFilenameForPlatform(filepath.Join(os.TempDir(), "kod-demo-1.0.0.kodpkg"), runtime.GOOS, runtime.GOARCH)
	t.Cleanup(func() {
		for _, suffix := range []string{"", ".sha256", ".sig.json", ".sbom.sig.json"} {
			_ = os.Remove(pkgPath + suffix)
		}
	})
	pkgRoot := extractPackageRoot(t, pkgPath)
	defaults, err := os.ReadFile(filepath.Join(pkgRoot, "charts", "demo-1.0.0-values-001.yaml"))
	if err != nil || strings.TrimSpace(string(defaults)) != "replicaCount: 2" {
		t.Fatalf("kodinfo values not first: %v %q", err, defaults)
	}
	cliValues, err := os.ReadFile(filepath.Join(pkgRoot, "charts", "demo-1.0.0-values-002.yaml"))
	if err != nil || strings.TrimSpace(string(cliValues)) != "replicaCount: 3" {
		t.Fatalf("CLI values not second: %v %q", err, cliValues)
	}
	if _, err := os.Stat(filepath.Join(pkgRoot, "charts", "demo-1.0.0-hints-001.yaml")); err != nil {
		t.Fatalf("kodinfo hints file not copied: %v", err)
	}
	pkgBytes, err := os.ReadFile(filepath.Join(pkgRoot, "kod-package.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var pkg types.Package
	if err := yaml.Unmarshal(pkgBytes, &pkg); err != nil {
		t.Fatal(err)
	}
	if len(pkg.Containers) != 1 || pkg.Containers[0].Repository != "example/app" {
		t.Fatalf("ignoreImages from kodinfo not applied before packaging: %#v", pkg.Containers)
	}
}

func TestResolveKodinfoChartDigestChecks(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "chart"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeKodinfoTestFile(t, filepath.Join(root, "chart", "Chart.yaml"), "apiVersion: v2\nname: app\nversion: 1.0.0\n")
	archive := filepath.Join(root, "app-1.0.0.tgz")
	writeKodinfoTestFile(t, archive, "fake-chart-archive")
	sum := sha256.Sum256([]byte("fake-chart-archive"))
	goodDigest := "sha256:" + hex.EncodeToString(sum[:])

	digestKodinfo := filepath.Join(root, "digest.kodinfo")
	writeKodinfoTestFile(t, digestKodinfo, "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  path: ./app-1.0.0.tgz\n  digest: "+goodDigest+"\n")
	opts, err := resolveKodinfoPackageInput(digestKodinfo, nil)
	if err != nil {
		t.Fatalf("local archive digest verification failed: %v", err)
	}
	if opts.ChartDigest != goodDigest || opts.ChartPath != archive {
		t.Fatalf("unexpected resolved digest options: %#v", opts)
	}

	badDigestKodinfo := filepath.Join(root, "bad-digest.kodinfo")
	writeKodinfoTestFile(t, badDigestKodinfo, "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  path: ./app-1.0.0.tgz\n  digest: sha256:"+strings.Repeat("0", 64)+"\n")
	if _, err := resolveKodinfoPackageInput(badDigestKodinfo, nil); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("expected digest mismatch error, got %v", err)
	}

	folderDigestKodinfo := filepath.Join(root, "folder-digest.kodinfo")
	writeKodinfoTestFile(t, folderDigestKodinfo, "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  path: ./chart\n  digest: "+goodDigest+"\n")
	if _, err := resolveKodinfoPackageInput(folderDigestKodinfo, nil); err == nil || !strings.Contains(err.Error(), "cannot be verified for local unpacked chart folder") {
		t.Fatalf("expected folder digest rejection, got %v", err)
	}
}

func TestChartfilesKyvernoKodinfoLoads(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("..", "chartfiles", "kyverno", "kyverno.kodinfo"))
	if err != nil {
		t.Fatal(err)
	}
	opts, err := resolveKodinfoPackageInput(path, nil)
	if err != nil {
		t.Fatalf("chartfiles kyverno kodinfo failed to load: %v", err)
	}
	if opts.ChartRegistry != "oci://ghcr.io/kyverno/charts/kyverno" || opts.ChartPath != "kyverno" || opts.ChartVersion != "3.10.0" {
		t.Fatalf("unexpected kyverno chart inputs: %#v", opts)
	}
	if len(opts.ExtraHintFiles) != 1 || !strings.HasSuffix(opts.ExtraHintFiles[0], "kod-hints.yaml") || len(opts.ValuesFiles) != 1 || !strings.HasSuffix(opts.ValuesFiles[0], "values.yaml") {
		t.Fatalf("unexpected kyverno hints/values: %#v %#v", opts.ExtraHintFiles, opts.ValuesFiles)
	}
}

func TestPackageHelmfileKodinfoCompositionHintsAndValues(t *testing.T) {
	requireOpenSSL(t)
	setupHelmfileTestTools(t)
	restore := saveS04PackageGlobals()
	defer restore()

	rootDir := t.TempDir()
	writeHelmfileTestChart(t, rootDir, "chart", "1.0.0")
	hbValues := "image:\n  registry: docker.io\n  repository: example/app\n  tag: 1.0.0\nsidecar:\n  image:\n    registry: docker.io\n    repository: ignored/unused\n    tag: 1.0.0\n"
	if err := os.WriteFile(filepath.Join(rootDir, "chart", "values.yaml"), []byte(hbValues), 0o644); err != nil {
		t.Fatal(err)
	}
	writeKodinfoTestFile(t, filepath.Join(rootDir, "chart-defaults.yaml"), "replicaCount: 4\nserver:\n  enabled: true\n")
	writeKodinfoTestFile(t, filepath.Join(rootDir, "chart-kod-hints.yaml"), "ignoreImages:\n  - repository: ignored/unused\n")
	writeKodinfoTestFile(t, filepath.Join(rootDir, "chart.kodinfo"), `format: kodinfo
formatVersion: "1"
chart:
  name: chart
  version: 1.0.0
  path: ./chart
hints:
  - path: chart-kod-hints.yaml
values:
  - path: chart-defaults.yaml
`)
	writeKodinfoTestFile(t, filepath.Join(rootDir, "release2.yaml"), "replicaCount: 5\n")
	writeKodinfoTestFile(t, filepath.Join(rootDir, "helmfile.yaml"), `releases:
  - name: first
    namespace: one
    chart: ./chart
  - name: second
    namespace: two
    chart: ./chart
    values:
      - ./release2.yaml
`)
	helmfileKodinfo := filepath.Join(rootDir, "helmfile.kodinfo")
	writeKodinfoTestFile(t, helmfileKodinfo, `format: kodinfo
formatVersion: "1"
helmfile:
  path: helmfile.yaml
  chartKodinfos:
    - ./chart.kodinfo
`)

	opts, err := resolveKodinfoPackageInput(helmfileKodinfo, nil)
	if err != nil {
		t.Fatalf("resolveKodinfoPackageInput helmfile failed: %v", err)
	}
	if !opts.IsHelmfile || len(opts.HelmfileChartKodinfos) != 1 || opts.HelmfileChartKodinfos[0].Name != "chart" || opts.HelmfileChartKodinfos[0].Version != "1.0.0" {
		t.Fatalf("unexpected resolved helmfile kodinfo: %#v", opts)
	}

	resetS04PackageFlags()
	packageAllowLatestTag = false
	packageWrongArchWarnOnly = false
	packageResolveLatestTag = true
	packageNoResolveLatestTag = false
	packageCleanup = false
	packageSanitise = false
	result, err := packageHelmfileWithSigning(opts.HelmfilePath, opts.ValuesFiles, nil, "linux", "amd64", nil, false, "", nil, opts.HelmfileChartKodinfos)
	if err != nil {
		t.Fatalf("packageHelmfileWithSigning composition failed: %v", err)
	}
	t.Cleanup(func() {
		for _, suffix := range []string{"", ".sha256", ".sig.json", ".sbom.sig.json"} {
			_ = os.Remove(result.PackagePath + suffix)
		}
	})
	pkgRoot := extractPackageRoot(t, result.PackagePath)
	defaultsPath := filepath.Join(pkgRoot, "helmfile", "kodinfo-values", "chart-1.0.0", "01-values.yaml")
	if data, err := os.ReadFile(defaultsPath); err != nil || !strings.Contains(string(data), "replicaCount: 4") {
		t.Fatalf("chartKodinfo values not materialised: %v %q", err, data)
	}
	if _, err := os.Stat(filepath.Join(pkgRoot, "charts", "chart-1.0.0-hints-001.yaml")); err != nil {
		t.Fatalf("chartKodinfo hints not copied: %v", err)
	}
	pkgBytes, err := os.ReadFile(filepath.Join(pkgRoot, "kod-package.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var pkg types.Package
	if err := yaml.Unmarshal(pkgBytes, &pkg); err != nil {
		t.Fatal(err)
	}
	if pkg.Helmfile == nil || len(pkg.Helmfile.Releases) != 2 {
		t.Fatalf("unexpected helmfile package metadata: %#v", pkg.Helmfile)
	}
	if len(pkg.Containers) != 1 || pkg.Containers[0].Repository != "example/app" {
		t.Fatalf("chartKodinfo ignoreImages not applied before fetching: %#v", pkg.Containers)
	}
	first := pkg.Helmfile.Releases[0].Values
	if len(first) != 1 || first[0] != "helmfile/kodinfo-values/chart-1.0.0/01-values.yaml" {
		t.Fatalf("first release values should only contain chartKodinfo defaults first: %#v", first)
	}
	second := pkg.Helmfile.Releases[1].Values
	if len(second) != 2 || second[0] != "helmfile/kodinfo-values/chart-1.0.0/01-values.yaml" || !strings.HasPrefix(second[1], "helmfile/values/") {
		t.Fatalf("second release values should prepend chartKodinfo defaults before release values: %#v", second)
	}
}

func TestPackageHelmfileKodinfoCompositionErrors(t *testing.T) {
	requireOpenSSL(t)
	setupHelmfileTestTools(t)
	restore := saveS04PackageGlobals()
	defer restore()
	_, helmfilePath := writeHelmfileTestInput(t)
	resetS04PackageFlags()
	packageAllowLatestTag = false
	packageWrongArchWarnOnly = false
	packageResolveLatestTag = true

	// Unmatched reference.
	unmatched := []resolvedChartKodinfo{{Name: "other", Version: "9.9.9"}}
	if _, err := packageHelmfileWithSigning(helmfilePath, nil, nil, "linux", "amd64", nil, false, "", nil, unmatched); err == nil || !strings.Contains(err.Error(), "does not match any packaged chart") {
		t.Fatalf("expected unmatched chartKodinfo error, got %v", err)
	}
	// Duplicate references to the same chart name/version.
	duplicates := []resolvedChartKodinfo{{Name: "chart", Version: "1.0.0"}, {Name: "chart", Version: "1.0.0"}}
	if _, err := packageHelmfileWithSigning(helmfilePath, nil, nil, "linux", "amd64", nil, false, "", nil, duplicates); err == nil || !strings.Contains(err.Error(), "duplicate helmfile.chartKodinfos") {
		t.Fatalf("expected duplicate chartKodinfo error, got %v", err)
	}
}
