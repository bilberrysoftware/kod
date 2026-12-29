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
	contents, err := os.ReadFile(filepath.Join("..", "examples", "kodapp.yaml"))
	if err != nil {
		t.Fatalf("failed to read sample kodapp.yaml: %v", err)
	}
	metadata := types.KodAppMetadata{}
	if err := yaml.Unmarshal(contents, &metadata); err != nil {
		t.Fatalf("failed to parse sample kodapp.yaml: %v", err)
	}
	return metadata
}

func TestSampleKodPackageLocalMirrorsKodPackage(t *testing.T) {
	gotLocal := yamlTopLevelKeys(t, filepath.Join("..", "examples", "kod-package-local.yaml"))
	wantLocal := []string{"containers", "name", "sources", "type", "version"}
	if !reflect.DeepEqual(gotLocal, wantLocal) {
		t.Fatalf("kod-package-local top-level keys = %#v, want %#v", gotLocal, wantLocal)
	}
	gotPackage := yamlTopLevelKeys(t, filepath.Join("..", "examples", "kod-package.yaml"))
	if !reflect.DeepEqual(gotPackage, wantLocal) {
		t.Fatalf("kod-package top-level keys = %#v, want %#v", gotPackage, wantLocal)
	}
	local := loadSampleKodPackageLocal(t)
	pkg := loadSampleKodPackage(t)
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
}

func TestSampleKodAppMetadataIsMinimalAndValid(t *testing.T) {
	keys := yamlTopLevelKeys(t, filepath.Join("..", "examples", "kodapp.yaml"))
	wantKeys := []string{"created", "creator", "format", "formatVersion", "package", "registry", "values", "wrapper"}
	if !reflect.DeepEqual(keys, wantKeys) {
		t.Fatalf("kodapp.yaml top-level keys = %#v, want %#v", keys, wantKeys)
	}
	metadata := loadSampleKodAppMetadata(t)
	if err := ValidateKodAppMetadata(&metadata); err != nil {
		t.Fatalf("sample kodapp.yaml failed validation: %v", err)
	}
	contents, err := os.ReadFile(filepath.Join("..", "examples", "kodapp.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	parsed := map[string]interface{}{}
	if err := yaml.Unmarshal(contents, &parsed); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(contents), "containers:") {
		t.Fatal("kodapp.yaml must not duplicate container mappings")
	}
	packageSection, ok := parsed["package"].(map[string]interface{})
	if !ok {
		t.Fatalf("sample kodapp.yaml package section missing: %#v", parsed["package"])
	}
	for _, duplicateKey := range []string{"name", "version", "type", "sources"} {
		if _, exists := packageSection[duplicateKey]; exists {
			t.Fatalf("kodapp.yaml package must not duplicate kernel field %q", duplicateKey)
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
		{"wrapper architecture", func(m *types.KodAppMetadata) { m.Wrapper.Architecture = "pdp11" }},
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
