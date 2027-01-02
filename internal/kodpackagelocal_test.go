/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"kod/types"

	"gopkg.in/yaml.v3"
)

func yamlTopLevelKeys(t *testing.T, path string) []string {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read %s: %v", path, err)
	}
	parsed := map[string]interface{}{}
	if err := yaml.Unmarshal(contents, &parsed); err != nil {
		t.Fatalf("failed to parse %s: %v", path, err)
	}
	keys := make([]string, 0, len(parsed))
	for key := range parsed {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func loadSampleKodPackageLocal(t *testing.T) types.KodPackageLocal {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join("..", "examples", "kod-package-local.yaml"))
	if err != nil {
		t.Fatalf("failed to read sample kod-package-local.yaml: %v", err)
	}
	manifest := types.KodPackageLocal{}
	if err := yaml.Unmarshal(contents, &manifest); err != nil {
		t.Fatalf("failed to parse sample kod-package-local.yaml: %v", err)
	}
	return manifest
}

func loadSampleKodPackage(t *testing.T) types.Package {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join("..", "examples", "kod-package.yaml"))
	if err != nil {
		t.Fatalf("failed to read sample kod-package.yaml: %v", err)
	}
	pkg := types.Package{}
	if err := yaml.Unmarshal(contents, &pkg); err != nil {
		t.Fatalf("failed to parse sample kod-package.yaml: %v", err)
	}
	return pkg
}

func loadSampleKodAppMetadata(t *testing.T) types.KodAppMetadata {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join("..", "examples", "kod-app.yaml"))
	if err != nil {
		t.Fatalf("failed to read sample kod-app.yaml: %v", err)
	}
	metadata := types.KodAppMetadata{}
	if err := yaml.Unmarshal(contents, &metadata); err != nil {
		t.Fatalf("failed to parse sample kod-app.yaml: %v", err)
	}
	return metadata
}

func TestSampleKodPackageLocalMirrorsKodPackage(t *testing.T) {
	gotLocal := yamlTopLevelKeys(t, filepath.Join("..", "examples", "kod-package-local.yaml"))
	wantLocal := []string{"arch", "containers", "format", "formatVersion", "name", "sources", "type", "version"}
	if !reflect.DeepEqual(gotLocal, wantLocal) {
		t.Fatalf("kod-package-local top-level keys = %#v, want %#v", gotLocal, wantLocal)
	}
	gotPackage := yamlTopLevelKeys(t, filepath.Join("..", "examples", "kod-package.yaml"))
	if !reflect.DeepEqual(gotPackage, wantLocal) {
		t.Fatalf("kod-package top-level keys = %#v, want %#v", gotPackage, wantLocal)
	}
	local := loadSampleKodPackageLocal(t)
	pkg := loadSampleKodPackage(t)
	if local.Format != types.KodPackageLocalFormat || local.FormatVersion != types.KodPackageLocalFormatVersion {
		t.Fatalf("unexpected local sample format/version: %#v", local)
	}
	if pkg.Format != types.KodpkgFormat || pkg.FormatVersion != types.KodpkgFormatVersion {
		t.Fatalf("unexpected package sample format/version: %#v", pkg)
	}
	if err := ValidateKodPackageLocalAgainstPackage(&local, &pkg); err != nil {
		t.Fatalf("sample kod-package-local.yaml does not mirror kod-package.yaml: %v", err)
	}
	if len(local.Containers) != 1 || local.Containers[0].Local.Repository != "kod/containers/docker.io/example/app" || local.Containers[0].Local.Registry != "registry.example.com:5000" {
		t.Fatalf("unexpected sample local container mapping: %#v", local.Containers)
	}
}

func TestKodPackageLocalValidationRejectsBadFields(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*types.KodPackageLocal)
	}{
		{"bad format", func(m *types.KodPackageLocal) { m.Format = "other" }},
		{"bad formatVersion", func(m *types.KodPackageLocal) { m.FormatVersion = "2" }},
		{"missing format", func(m *types.KodPackageLocal) { m.Format = "" }},
		{"missing arch", func(m *types.KodPackageLocal) { m.Arch = "" }},
		{"bad arch", func(m *types.KodPackageLocal) { m.Arch = "pdp11" }},
		{"missing type", func(m *types.KodPackageLocal) { m.Type = "" }},
		{"missing name", func(m *types.KodPackageLocal) { m.Name = "" }},
		{"missing version", func(m *types.KodPackageLocal) { m.Version = "" }},
		{"missing local reference", func(m *types.KodPackageLocal) { m.Containers[0].Local.Tag = "" }},
		{"bad local registry", func(m *types.KodPackageLocal) { m.Containers[0].Local.Registry = "https://registry.example" }},
		{"bad original registry", func(m *types.KodPackageLocal) { m.Containers[0].Registry = "user@registry.example" }},
		{"duplicate original", func(m *types.KodPackageLocal) { m.Containers = append(m.Containers, m.Containers[0]) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			local := loadSampleKodPackageLocal(t)
			tc.mutate(&local)
			if err := ValidateKodPackageLocal(&local); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestKodPackageLocalAgainstPackageRejectsMirrorMismatch(t *testing.T) {
	local := loadSampleKodPackageLocal(t)
	pkg := loadSampleKodPackage(t)
	pkg.Containers[0].Tag = "2.0.0"
	if err := ValidateKodPackageLocalAgainstPackage(&local, &pkg); err == nil {
		t.Fatal("expected container mismatch error")
	}
	pkg = loadSampleKodPackage(t)
	pkg.Name = "other"
	if err := ValidateKodPackageLocalAgainstPackage(&local, &pkg); err == nil {
		t.Fatal("expected name mismatch error")
	}
	local = loadSampleKodPackageLocal(t)
	pkg = loadSampleKodPackage(t)
	if pkg.Arch == "arm64" {
		local.Arch = "amd64"
	} else {
		local.Arch = "arm64"
	}
	if err := ValidateKodPackageLocalAgainstPackage(&local, &pkg); err == nil {
		t.Fatal("expected arch mismatch error")
	}
}

func TestSampleKodAppMetadataIsMinimalAndValid(t *testing.T) {
	keys := yamlTopLevelKeys(t, filepath.Join("..", "examples", "kod-app.yaml"))
	wantKeys := []string{"arch", "created", "creator", "format", "formatVersion", "package", "registry", "values", "wrapper"}
	if !reflect.DeepEqual(keys, wantKeys) {
		t.Fatalf("kod-app.yaml top-level keys = %#v, want %#v", keys, wantKeys)
	}
	metadata := loadSampleKodAppMetadata(t)
	if err := ValidateKodAppMetadata(&metadata); err != nil {
		t.Fatalf("sample kod-app.yaml failed validation: %v", err)
	}
	contents, err := os.ReadFile(filepath.Join("..", "examples", "kod-app.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	parsed := map[string]interface{}{}
	if err := yaml.Unmarshal(contents, &parsed); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(contents), "containers:") {
		t.Fatal("kod-app.yaml must not duplicate container mappings")
	}
	packageSection, ok := parsed["package"].(map[string]interface{})
	if !ok {
		t.Fatalf("sample kod-app.yaml package section missing: %#v", parsed["package"])
	}
	for _, duplicateKey := range []string{"name", "version", "type", "sources"} {
		if _, exists := packageSection[duplicateKey]; exists {
			t.Fatalf("kod-app.yaml package must not duplicate kernel field %q", duplicateKey)
		}
	}
	if metadata.Wrapper == nil || metadata.Wrapper.KodpkgLayerDigest != metadata.Package.SHA256 {
		t.Fatalf("unexpected sample wrapper metadata: %#v", metadata.Wrapper)
	}
}

func TestKodAppMetadataValidationRejectsBadFields(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*types.KodAppMetadata)
	}{
		{"bad format", func(m *types.KodAppMetadata) { m.Format = "other" }},
		{"bad version", func(m *types.KodAppMetadata) { m.FormatVersion = "2" }},
		{"missing created", func(m *types.KodAppMetadata) { m.Created = "" }},
		{"missing creator", func(m *types.KodAppMetadata) { m.Creator.Name = "" }},
		{"bad package filename", func(m *types.KodAppMetadata) { m.Package.Filename = "../kod-demo.kodpkg" }},
		{"bad package digest", func(m *types.KodAppMetadata) { m.Package.SHA256 = "sha256:abc" }},
		{"bad registry host", func(m *types.KodAppMetadata) { m.Registry.Host = "https://registry.example" }},
		{"bad values file", func(m *types.KodAppMetadata) { m.Values.File = "../values.yaml" }},
		{"wrapper manifest digest", func(m *types.KodAppMetadata) { m.Wrapper.ManifestDigest = "not-a-digest" }},
		{"wrapper layer mismatch", func(m *types.KodAppMetadata) {
			m.Wrapper.KodpkgLayerDigest = "sha256:" + "4444444444444444444444444444444444444444444444444444444444444444"
		}},
		{"bad arch", func(m *types.KodAppMetadata) { m.Arch = "pdp11" }},
		{"missing arch", func(m *types.KodAppMetadata) { m.Arch = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			metadata := loadSampleKodAppMetadata(t)
			tc.mutate(&metadata)
			if err := ValidateKodAppMetadata(&metadata); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestKodAppMetadataWrapperIsOptional(t *testing.T) {
	metadata := loadSampleKodAppMetadata(t)
	metadata.Wrapper = nil
	if err := ValidateKodAppMetadata(&metadata); err != nil {
		t.Fatalf("wrapper should be optional: %v", err)
	}
}

func TestSampleGeneratedMetadataFiles(t *testing.T) {
	hintsBytes, err := os.ReadFile(filepath.Join("..", "examples", "chart-1.0.0-hints.yaml"))
	if err != nil {
		t.Fatalf("failed to read sample hints: %v", err)
	}
	hints := types.HintsFile{}
	if err := yaml.Unmarshal(hintsBytes, &hints); err != nil {
		t.Fatalf("failed to parse sample hints: %v", err)
	}
	NormaliseHintsMetadata(&hints)
	if err := ValidateHintsMetadata(&hints); err != nil {
		t.Fatalf("sample hints failed validation: %v", err)
	}
	if hints.Format != types.KodHintsFormat || hints.FormatVersion != types.KodHintsFormatVersion {
		t.Fatalf("unexpected sample hints format/version: %#v", hints)
	}
	complianceBytes, err := os.ReadFile(filepath.Join("..", "examples", "kod-compliance-report.yaml"))
	if err != nil {
		t.Fatalf("failed to read sample compliance report: %v", err)
	}
	report := types.ComplianceReport{}
	if err := yaml.Unmarshal(complianceBytes, &report); err != nil {
		t.Fatalf("failed to parse sample compliance report: %v", err)
	}
	NormaliseComplianceReportMetadata(&report)
	if err := ValidateComplianceReportMetadata(&report); err != nil {
		t.Fatalf("sample compliance report failed validation: %v", err)
	}
	if report.Format != types.KodComplianceReportFormat || report.FormatVersion != types.KodComplianceReportFormatVersion {
		t.Fatalf("unexpected sample compliance format/version: %#v", report)
	}
	valuesBytes, err := os.ReadFile(filepath.Join("..", "examples", "kod-values.yaml"))
	if err != nil {
		t.Fatalf("failed to read sample kod-values: %v", err)
	}
	valuesMap := map[string]interface{}{}
	if err := yaml.Unmarshal(valuesBytes, &valuesMap); err != nil {
		t.Fatalf("failed to parse sample kod-values: %v", err)
	}
	for _, metadataKey := range []string{"format", "formatVersion"} {
		if _, exists := valuesMap[metadataKey]; exists {
			t.Fatalf("kod-values.yaml must remain pure Helm values without %q", metadataKey)
		}
	}
}

func TestMetadataDefaultsForLegacyReaders(t *testing.T) {
	pkg := types.Package{Type: "helm", Name: "demo", Version: "1.0.0"}
	NormalisePackageMetadata(&pkg)
	if err := ValidatePackageMetadata(&pkg); err != nil || pkg.Format != types.KodpkgFormat || pkg.FormatVersion != types.KodpkgLegacyFormatVersion {
		t.Fatalf("legacy package defaults failed: %#v %v", pkg, err)
	}
	legacyAliasPackage := types.Package{Format: "kodpkg", FormatVersion: types.KodpkgFormatVersion}
	NormalisePackageMetadata(&legacyAliasPackage)
	if err := ValidatePackageMetadata(&legacyAliasPackage); err != nil || legacyAliasPackage.Format != types.KodpkgFormat {
		t.Fatalf("legacy kodpkg alias failed: %#v %v", legacyAliasPackage, err)
	}
	legacyVersionPackage := types.Package{Format: types.KodpkgFormat, FormatVersion: types.KodpkgLegacyFormatVersion}
	NormalisePackageMetadata(&legacyVersionPackage)
	if err := ValidatePackageMetadata(&legacyVersionPackage); err != nil {
		t.Fatalf("legacy 0.2.0 package formatVersion should remain readable: %v", err)
	}
	hints := types.HintsFile{}
	NormaliseHintsMetadata(&hints)
	if err := ValidateHintsMetadata(&hints); err != nil || hints.Format != types.KodHintsFormat || hints.FormatVersion != types.KodHintsFormatVersion {
		t.Fatalf("legacy hints defaults failed: %#v %v", hints, err)
	}
	report := types.ComplianceReport{}
	NormaliseComplianceReportMetadata(&report)
	if err := ValidateComplianceReportMetadata(&report); err != nil || report.Format != types.KodComplianceReportFormat || report.FormatVersion != types.KodComplianceReportFormatVersion {
		t.Fatalf("legacy compliance defaults failed: %#v %v", report, err)
	}
	local := types.KodPackageLocal{Type: "helm", Name: "demo", Version: "1.0.0"}
	NormaliseKodPackageLocalMetadata(&local)
	if err := ValidateKodPackageLocal(&local); err != nil || local.Format != types.KodPackageLocalFormat || local.FormatVersion != types.KodPackageLocalFormatVersion {
		t.Fatalf("legacy local overlay defaults failed: %#v %v", local, err)
	}
	metadata := types.KodAppMetadata{}
	NormaliseKodAppMetadata(&metadata)
	if metadata.Format != types.KodAppFormat || metadata.FormatVersion != types.KodAppFormatVersion {
		t.Fatalf("legacy kod-app metadata defaults failed: %#v", metadata)
	}
	legacyAliasMetadata := types.KodAppMetadata{Format: "kodapp", FormatVersion: types.KodAppFormatVersion}
	NormaliseKodAppMetadata(&legacyAliasMetadata)
	if legacyAliasMetadata.Format != types.KodAppFormat {
		t.Fatalf("legacy kodapp alias failed: %#v", legacyAliasMetadata)
	}
	runtimeManifest := types.KodAppManifest{}
	NormaliseKodAppManifest(&runtimeManifest)
	if runtimeManifest.Format != types.KodAppFormat || runtimeManifest.FormatVersion != types.KodAppFormatVersion {
		t.Fatalf("legacy runtime kod-app defaults failed: %#v", runtimeManifest)
	}
}

func TestGeneratedHintsFileIncludesFormatMetadata(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	chartFolder, err := filepath.Abs(filepath.Join("testdata", "charts", "postgres"))
	if err != nil {
		t.Fatal(err)
	}
	result := types.HelmChartProcessingResult{}
	rootFolder, _, err := ProcessChartFolder(nil, "", true, chartFolder, true, &result)
	if err != nil {
		t.Fatal(err)
	}
	hintsBytes, err := os.ReadFile(filepath.Join(rootFolder, "charts", "postgres-1.0.0-hints.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	hints := types.HintsFile{}
	if err := yaml.Unmarshal(hintsBytes, &hints); err != nil {
		t.Fatal(err)
	}
	if hints.Format != types.KodHintsFormat || hints.FormatVersion != types.KodHintsFormatVersion {
		t.Fatalf("generated hints missing format metadata: %#v", hints)
	}
}

func TestLegacyMetadataReadersDefaultFormats(t *testing.T) {
	// Old files without format/formatVersion must normalise to existing defaults.
	pkg := types.Package{}
	if err := yaml.Unmarshal([]byte("type: helm\nname: demo\nversion: 1.0.0\n"), &pkg); err != nil {
		t.Fatal(err)
	}
	NormalisePackageMetadata(&pkg)
	if err := ValidatePackageMetadata(&pkg); err != nil {
		t.Fatalf("legacy kod-package failed: %v", err)
	}
	hints := types.HintsFile{}
	if err := yaml.Unmarshal([]byte("chartRef:\n  name: demo\n  version: 1.0.0\nimages: []\n"), &hints); err != nil {
		t.Fatal(err)
	}
	NormaliseHintsMetadata(&hints)
	if err := ValidateHintsMetadata(&hints); err != nil {
		t.Fatalf("legacy hints failed: %v", err)
	}
	report := types.ComplianceReport{}
	if err := yaml.Unmarshal([]byte("generatedBy: kod\ngenerated: now\ncomplianceWarnings: []\n"), &report); err != nil {
		t.Fatal(err)
	}
	NormaliseComplianceReportMetadata(&report)
	if err := ValidateComplianceReportMetadata(&report); err != nil {
		t.Fatalf("legacy compliance report failed: %v", err)
	}
	local := types.KodPackageLocal{}
	if err := yaml.Unmarshal([]byte("type: helm\nname: demo\nversion: 1.0.0\n"), &local); err != nil {
		t.Fatal(err)
	}
	NormaliseKodPackageLocalMetadata(&local)
	if err := ValidateKodPackageLocal(&local); err != nil {
		t.Fatalf("legacy local overlay failed: %v", err)
	}
}

func TestMetadataValidationRequiresFormatFields(t *testing.T) {
	if err := ValidatePackageMetadata(&types.Package{}); err == nil {
		t.Fatal("expected missing kod-package format fields to fail validation")
	}
	if err := ValidateHintsMetadata(&types.HintsFile{}); err == nil {
		t.Fatal("expected missing kod-hints format fields to fail validation")
	}
	if err := ValidateComplianceReportMetadata(&types.ComplianceReport{}); err == nil {
		t.Fatal("expected missing compliance format fields to fail validation")
	}
	if err := ValidateKodPackageLocal(&types.KodPackageLocal{}); err == nil {
		t.Fatal("expected missing local overlay format fields to fail validation")
	}
	if err := ValidateKodAppMetadata(&types.KodAppMetadata{}); err == nil {
		t.Fatal("expected missing kod-app metadata format fields to fail validation")
	}
	if err := ValidateKodAppManifest(&types.KodAppManifest{}); err == nil {
		t.Fatal("expected missing runtime kod-app manifest format fields to fail validation")
	}
}

func TestOCIMetadataDefaultsAndAnnotationsRemainConsistent(t *testing.T) {
	pkgPath := makeTestKodpkg(t, "demo", "1.0.0", nil)
	meta, _, err := readKodpkgMetadata(pkgPath)
	if err != nil {
		t.Fatalf("read legacy kodpkg metadata failed: %v", err)
	}
	if meta.Format != types.KodpkgFormat || meta.FormatVersion != types.KodpkgLegacyFormatVersion {
		t.Fatalf("legacy OCI metadata defaults changed: %#v", meta)
	}
	annotations := buildOCIAnnotations(meta, "amd64", "flag", "sha256:"+strings.Repeat("a", 64), 1, "kod-demo-1.0.0.kodpkg", "test", "2026-12-29T16:00:00Z")
	if annotations["com.bilberrysoftware.kod.kodpkg.format"] != "kodpkg" || annotations["com.bilberrysoftware.kod.kodpkg.formatVersion"] != types.KodpkgLegacyFormatVersion {
		t.Fatalf("legacy OCI annotations not consistent: %#v", annotations)
	}
	meta.FormatVersion = types.KodpkgFormatVersion
	currentAnnotations := buildOCIAnnotations(meta, "amd64", "flag", "sha256:"+strings.Repeat("a", 64), 1, "kod-demo-1.0.0.kodpkg", "test", "2026-12-29T16:00:00Z")
	if currentAnnotations["com.bilberrysoftware.kod.kodpkg.format"] != "kodpkg" || currentAnnotations["com.bilberrysoftware.kod.kodpkg.formatVersion"] != types.KodpkgFormatVersion {
		t.Fatalf("current OCI annotations not consistent: %#v", currentAnnotations)
	}
}

func TestExtractKodAppDefaultsLegacyManifestFormat(t *testing.T) {
	pkg := testKodPackage()
	pkg.Format = ""
	pkg.FormatVersion = ""
	pkg.Arch = "arm64"
	local := testKodPackageLocal(testKodPackage())
	local.Format = ""
	local.FormatVersion = ""
	local.Arch = ""
	metadata := testKodAppMetadata(testKodPackage())
	metadata.Format = ""
	metadata.FormatVersion = ""
	metadata.Arch = ""
	metadata.Package.FormatVersion = types.KodpkgLegacyFormatVersion
	headers, contents := requiredKodAppEntries(t, pkg, local, metadata)
	path := filepath.Join(t.TempDir(), "legacy.kodapp")
	testKodAppTarEntry(t, path, headers, contents)
	extracted, err := ExtractKodApp(path, t.TempDir())
	if err != nil {
		t.Fatalf("legacy .kodapp without format/arch fields should be accepted: %v", err)
	}
	if extracted.Metadata.Format != types.KodAppFormat || extracted.Metadata.FormatVersion != types.KodAppFormatVersion {
		t.Fatalf("legacy kod-app.yaml defaults not applied: %#v", extracted.Metadata)
	}
	if extracted.Package.Format != types.KodpkgFormat || extracted.Package.FormatVersion != types.KodpkgLegacyFormatVersion {
		t.Fatalf("legacy kod-package.yaml defaults not applied: %#v", extracted.Package)
	}
	if extracted.Local.Format != types.KodPackageLocalFormat || extracted.Local.FormatVersion != types.KodPackageLocalFormatVersion {
		t.Fatalf("legacy kod-package-local.yaml defaults not applied: %#v", extracted.Local)
	}
	if extracted.Package.Arch != "arm64" || extracted.Metadata.Arch != "arm64" || extracted.Local.Arch != "arm64" {
		t.Fatalf("missing arch should derive from source package: %#v", extracted)
	}
}

func TestKodAppMetadataAgainstPackageRejectsArchMismatch(t *testing.T) {
	pkg := loadSampleKodPackage(t)
	metadata := loadSampleKodAppMetadata(t)
	if pkg.Arch == "arm64" {
		metadata.Arch = "amd64"
	} else {
		metadata.Arch = "arm64"
	}
	if err := ValidateKodAppMetadataAgainstPackage(&metadata, &pkg); err == nil {
		t.Fatal("expected arch mismatch error")
	}
}

func TestKodPackageLocalValidationAllowsRegistryNamespace(t *testing.T) {
	local := loadSampleKodPackageLocal(t)
	local.Containers[0].Registry = "public.ecr.aws/docker/library"
	local.Containers[0].Repository = "redis"
	local.Containers[0].Local.Repository = "kod/containers/public.ecr.aws/docker/library/redis"
	if err := ValidateKodPackageLocal(&local); err != nil {
		t.Fatalf("registry plus namespace prefix must be accepted: %v", err)
	}
	for _, bad := range []string{"/registry.example", "registry.example/"} {
		local = loadSampleKodPackageLocal(t)
		local.Containers[0].Registry = bad
		if err := ValidateKodPackageLocal(&local); err == nil {
			t.Fatalf("registry %q should be rejected", bad)
		}
	}
}
