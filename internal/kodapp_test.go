package internal

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"kod/types"

	"github.com/ulikunitz/xz"
	"gopkg.in/yaml.v3"
)

func testKodAppManifest() types.KodAppManifest {
	digest := HashBytes([]byte("source-kodpkg"))
	return types.KodAppManifest{
		Format:        types.KodAppFormat,
		FormatVersion: types.KodAppFormatVersion,
		Created:       "2026-12-29T15:00:00Z",
		Creator:       types.KodAppCreator{Name: "kod", Version: "test"},
		Package: types.KodAppPackage{
			Name:          "demo",
			Version:       "1.0.0",
			Type:          "helm",
			Sources:       []string{"https://example.invalid/demo"},
			FormatVersion: types.KodpkgFormatVersion,
			SHA256:        digest,
			Filename:      "kod-demo-1.0.0.kodpkg",
		},
		Registry: types.KodAppRegistry{Host: "registry.example", Project: "kod/containers"},
		Values:   types.KodAppValues{File: "kod-values.yaml", NoDigests: false},
		Containers: []types.KodAppContainerMapping{
			{
				Original:  img("docker.io", "example/app", "1.0.0"),
				Populated: types.ContainerImage{Registry: "registry.example", Repository: "kod/containers/docker.io/example/app", Tag: "1.0.0", Digest: "sha256:abc"},
			},
		},
	}
}

func makeKodAppDirectory(t *testing.T, manifest types.KodAppManifest) (string, string) {
	t.Helper()
	root := t.TempDir()
	top := KodAppTopFolder(manifest)
	appDir := filepath.Join(root, top)
	writeSimpleFile(t, filepath.Join(appDir, "kod-values.yaml"), "image:\n  repository: registry.example/kod/containers/docker.io/example/app\n  tag: 1.0.0\n")
	writeSimpleFile(t, filepath.Join(appDir, "kod-package.yaml"), "type: helm\nname: demo\nversion: 1.0.0\n")
	chartDir := filepath.Join(appDir, "charts", "demo-1.0.0")
	writeSimpleFile(t, filepath.Join(chartDir, "Chart.yaml"), "apiVersion: v2\nname: demo\nversion: 1.0.0\n")
	writeSimpleFile(t, filepath.Join(chartDir, "values.yaml"), "image:\n  repository: docker.io/example/app\n  tag: 1.0.0\n")
	writeSimpleFile(t, filepath.Join(appDir, "charts", "demo-1.0.0-hints.yaml"), "chartRef:\n  name: demo\n  version: 1.0.0\n")
	writeSimpleFile(t, filepath.Join(appDir, "charts", "demo-1.0.0-values-001.yaml"), "replicaCount: 1\n")
	writeSimpleFile(t, filepath.Join(appDir, "charts", "sub-2.0.0", "Chart.yaml"), "apiVersion: v2\nname: sub\nversion: 2.0.0\n")
	if err := os.MkdirAll(filepath.Join(chartDir, "charts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../sub-2.0.0", filepath.Join(chartDir, "charts", "sub")); err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := yaml.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	writeSimpleFile(t, filepath.Join(appDir, "kod-app.yaml"), string(manifestBytes))
	return root, appDir
}

func TestKodAppArchiveExtractRoundTrip(t *testing.T) {
	manifest := testKodAppManifest()
	_, appDir := makeKodAppDirectory(t, manifest)
	archivePath := filepath.Join(t.TempDir(), "kod-demo-1.0.0.kodapp")
	if err := ArchiveKodApp(appDir, archivePath); err != nil {
		t.Fatalf("archive failed: %v", err)
	}
	target := t.TempDir()
	extractedRoot, extractedManifest, err := ExtractKodApp(archivePath, target)
	if err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	if filepath.Base(extractedRoot) != "kod-app-demo-1.0.0" {
		t.Fatalf("unexpected extracted root %q", extractedRoot)
	}
	if err := ValidateKodAppManifest(&extractedManifest); err != nil {
		t.Fatalf("extracted manifest invalid: %v", err)
	}
	if extractedManifest.Package.Name != manifest.Package.Name || extractedManifest.Package.SHA256 != manifest.Package.SHA256 || len(extractedManifest.Containers) != 1 {
		t.Fatalf("manifest not preserved: %#v", extractedManifest)
	}
	if _, err := os.Stat(filepath.Join(extractedRoot, "charts", "demo-1.0.0-values-001.yaml")); err != nil {
		t.Fatalf("package-time values not extracted: %v", err)
	}
	linkTarget, err := os.Readlink(filepath.Join(extractedRoot, "charts", "demo-1.0.0", "charts", "sub"))
	if err != nil || linkTarget != "../../sub-2.0.0" {
		t.Fatalf("symlink not preserved: %q %v", linkTarget, err)
	}
	if _, err := os.Stat(filepath.Join(extractedRoot, "containers")); err == nil {
		t.Fatal(".kodapp must not contain container blobs")
	}
}

func TestKodAppManifestValidationRejectsBadFields(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*types.KodAppManifest)
	}{
		{"bad format", func(m *types.KodAppManifest) { m.Format = "other" }},
		{"bad version", func(m *types.KodAppManifest) { m.FormatVersion = "99" }},
		{"missing package version", func(m *types.KodAppManifest) { m.Package.Version = "" }},
		{"bad digest", func(m *types.KodAppManifest) { m.Package.SHA256 = "md5:abc" }},
		{"bad registry host", func(m *types.KodAppManifest) { m.Registry.Host = "https://registry.example" }},
		{"bad project traversal", func(m *types.KodAppManifest) { m.Registry.Project = "kod/../containers" }},
		{"bad values file", func(m *types.KodAppManifest) { m.Values.File = "../values.yaml" }},
		{"incomplete populated ref", func(m *types.KodAppManifest) { m.Containers[0].Populated.Repository = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manifest := testKodAppManifest()
			tc.mutate(&manifest)
			if err := ValidateKodAppManifest(&manifest); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func testKodAppTarEntry(t *testing.T, path string, entries []tar.Header, contents map[string][]byte) {
	t.Helper()
	var buf bytes.Buffer
	xzWriter, err := xz.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(xzWriter)
	for i := range entries {
		header := entries[i]
		if header.Typeflag == tar.TypeReg || header.Typeflag == tar.TypeRegA {
			if data, ok := contents[header.Name]; ok {
				header.Size = int64(len(data))
				if err := tw.WriteHeader(&header); err != nil {
					t.Fatal(err)
				}
				if _, err := tw.Write(data); err != nil {
					t.Fatal(err)
				}
				continue
			}
		}
		header.Size = 0
		if err := tw.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := xzWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func requiredKodAppEntries(t *testing.T, manifest types.KodAppManifest) ([]tar.Header, map[string][]byte) {
	t.Helper()
	top := KodAppTopFolder(manifest)
	manifestBytes, err := yaml.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	headers := []tar.Header{
		{Name: top + "/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: top + "/charts/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: top + "/charts/demo-1.0.0/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: top + "/kod-app.yaml", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: top + "/kod-values.yaml", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: top + "/kod-package.yaml", Typeflag: tar.TypeReg, Mode: 0o644},
	}
	contents := map[string][]byte{
		top + "/kod-app.yaml":     manifestBytes,
		top + "/kod-values.yaml":  []byte("{}\n"),
		top + "/kod-package.yaml": []byte("type: helm\nname: demo\nversion: 1.0.0\n"),
	}
	return headers, contents
}

func TestExtractKodAppRejectsUnsafeAndIncompleteArchives(t *testing.T) {
	manifest := testKodAppManifest()
	top := KodAppTopFolder(manifest)

	t.Run("path traversal", func(t *testing.T) {
		headers, contents := requiredKodAppEntries(t, manifest)
		headers = append(headers, tar.Header{Name: top + "/../evil", Typeflag: tar.TypeReg, Mode: 0o644})
		contents[top+"/../evil"] = []byte("x")
		path := filepath.Join(t.TempDir(), "bad.kodapp")
		testKodAppTarEntry(t, path, headers, contents)
		if _, _, err := ExtractKodApp(path, t.TempDir()); err == nil {
			t.Fatal("expected traversal rejection")
		}
	})

	t.Run("symlink escape", func(t *testing.T) {
		headers, contents := requiredKodAppEntries(t, manifest)
		headers = append(headers, tar.Header{Name: top + "/charts/escape", Typeflag: tar.TypeSymlink, Linkname: "../../outside"})
		path := filepath.Join(t.TempDir(), "bad.kodapp")
		testKodAppTarEntry(t, path, headers, contents)
		if _, _, err := ExtractKodApp(path, t.TempDir()); err == nil {
			t.Fatal("expected symlink escape rejection")
		}
	})

	t.Run("missing values", func(t *testing.T) {
		headers, contents := requiredKodAppEntries(t, manifest)
		filtered := headers[:0]
		for _, header := range headers {
			if header.Name != top+"/kod-values.yaml" {
				filtered = append(filtered, header)
			}
		}
		path := filepath.Join(t.TempDir(), "bad.kodapp")
		testKodAppTarEntry(t, path, filtered, contents)
		if _, _, err := ExtractKodApp(path, t.TempDir()); err == nil {
			t.Fatal("expected missing values file rejection")
		}
	})

	t.Run("unsupported format version", func(t *testing.T) {
		badManifest := manifest
		badManifest.FormatVersion = "2"
		headers, contents := requiredKodAppEntries(t, badManifest)
		path := filepath.Join(t.TempDir(), "bad.kodapp")
		testKodAppTarEntry(t, path, headers, contents)
		if _, _, err := ExtractKodApp(path, t.TempDir()); err == nil {
			t.Fatal("expected unsupported formatVersion rejection")
		}
	})
}
