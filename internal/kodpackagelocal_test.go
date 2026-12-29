package internal

import (
	"os"
	"path/filepath"
	"testing"

	"kod/types"

	"gopkg.in/yaml.v3"
)

func sampleKodPackageLocal(t *testing.T) types.KodPackageLocalManifest {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join("..", "examples", "kod-package-local.yaml"))
	if err != nil {
		t.Fatalf("failed to read sample kod-package-local.yaml: %v", err)
	}
	manifest := types.KodPackageLocalManifest{}
	if err := yaml.Unmarshal(contents, &manifest); err != nil {
		t.Fatalf("failed to parse sample kod-package-local.yaml: %v", err)
	}
	return manifest
}

func TestSampleKodPackageLocalSchemaIsValid(t *testing.T) {
	manifest := sampleKodPackageLocal(t)
	if err := ValidateKodPackageLocal(&manifest); err != nil {
		t.Fatalf("sample kod-package-local.yaml failed validation: %v", err)
	}
	if manifest.Format != types.KodPackageLocalFormat || manifest.FormatVersion != types.KodPackageLocalFormatVersion {
		t.Fatalf("unexpected sample format/version: %#v", manifest)
	}
	if len(manifest.Containers) != 1 || manifest.Containers[0].Local.Repository != "kod/containers/docker.io/example/app" {
		t.Fatalf("unexpected sample containers: %#v", manifest.Containers)
	}
	if manifest.Wrapper == nil || manifest.Wrapper.KodpkgLayerDigest != manifest.Package.SHA256 {
		t.Fatalf("unexpected sample wrapper metadata: %#v", manifest.Wrapper)
	}
}

func TestKodPackageLocalValidationRejectsBadFields(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*types.KodPackageLocalManifest)
	}{
		{"bad format", func(m *types.KodPackageLocalManifest) { m.Format = "other" }},
		{"bad version", func(m *types.KodPackageLocalManifest) { m.FormatVersion = "2" }},
		{"missing created", func(m *types.KodPackageLocalManifest) { m.Created = "" }},
		{"bad package digest", func(m *types.KodPackageLocalManifest) { m.Package.SHA256 = "sha256:abc" }},
		{"bad package filename", func(m *types.KodPackageLocalManifest) { m.Package.Filename = "../kod.kodpkg" }},
		{"bad registry host", func(m *types.KodPackageLocalManifest) { m.Registry.Host = "https://registry.example" }},
		{"bad registry project", func(m *types.KodPackageLocalManifest) { m.Registry.Project = "kod/../containers" }},
		{"wrapper manifest digest", func(m *types.KodPackageLocalManifest) { m.Wrapper.ManifestDigest = "not-a-digest" }},
		{"wrapper layer mismatch", func(m *types.KodPackageLocalManifest) {
			m.Wrapper.KodpkgLayerDigest = "sha256:" + "4444444444444444444444444444444444444444444444444444444444444444"
		}},
		{"wrapper architecture", func(m *types.KodPackageLocalManifest) { m.Wrapper.Architecture = "pdp11" }},
		{"missing local reference", func(m *types.KodPackageLocalManifest) { m.Containers[0].Local.Tag = "" }},
		{"bad local registry", func(m *types.KodPackageLocalManifest) { m.Containers[0].Local.Registry = "https://registry.example" }},
		{"duplicate original", func(m *types.KodPackageLocalManifest) { m.Containers = append(m.Containers, m.Containers[0]) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manifest := sampleKodPackageLocal(t)
			tc.mutate(&manifest)
			if err := ValidateKodPackageLocal(&manifest); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestKodPackageLocalWrapperIsOptional(t *testing.T) {
	manifest := sampleKodPackageLocal(t)
	manifest.Wrapper = nil
	if err := ValidateKodPackageLocal(&manifest); err != nil {
		t.Fatalf("wrapper should be optional: %v", err)
	}
}
