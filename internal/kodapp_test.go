/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"archive/tar"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"kod/types"

	"gopkg.in/yaml.v3"
)

func testKodPackage() types.Package {
	return types.Package{
		Format:        types.KodpkgFormat,
		FormatVersion: types.KodpkgFormatVersion,
		Arch:          runtime.GOARCH,
		Type:          "helm",
		Name:          "demo",
		Version:       "1.0.0",
		Sources:       []string{"https://example.invalid/demo"},
		Containers: []types.ContainerImage{
			img("docker.io", "example/app", "1.0.0"),
		},
	}
}

func testKodPackageLocal(pkg types.Package) types.KodPackageLocal {
	local := types.KodPackageLocal{
		Format:        types.KodPackageLocalFormat,
		FormatVersion: types.KodPackageLocalFormatVersion,
		Arch:          pkg.Arch,
		Type:          pkg.Type,
		Name:          pkg.Name,
		Version:       pkg.Version,
		Sources:       append([]string(nil), pkg.Sources...),
		Containers:    make([]types.KodPackageLocalContainer, len(pkg.Containers)),
	}
	for idx, ctr := range pkg.Containers {
		local.Containers[idx] = types.KodPackageLocalContainer{
			Registry:   ctr.Registry,
			Repository: ctr.Repository,
			Tag:        ctr.Tag,
			Digest:     ctr.Digest,
			Local:      types.ContainerImage{Registry: "registry.example", Repository: "kod/containers/docker.io/example/app", Tag: ctr.Tag, Digest: ctr.Digest},
		}
	}
	return local
}

func testKodAppMetadata(pkg types.Package) types.KodAppMetadata {
	return types.KodAppMetadata{
		Format:        types.KodAppFormat,
		FormatVersion: types.KodAppFormatVersion,
		Arch:          pkg.Arch,
		Created:       "2026-12-29T15:00:00Z",
		Creator:       types.KodAppCreator{Name: "kod", Version: "test"},
		Package: types.KodAppMetadataPackage{
			Filename:      "kod-demo-1.0.0.kodpkg",
			FormatVersion: pkg.FormatVersion,
			SHA256:        HashBytes([]byte("source-kodpkg")),
		},
		Registry: types.KodAppRegistry{Host: "registry.example", Project: "kod/containers"},
		Values:   types.KodAppValues{File: "kod-values.yaml", NoDigests: false},
	}
}

func makeKodAppDirectory(t *testing.T, pkg types.Package, local types.KodPackageLocal, metadata types.KodAppMetadata) (string, string) {
	t.Helper()
	root := t.TempDir()
	appDir := filepath.Join(root, KodAppTopFolderFor(pkg.Name, pkg.Version))
	writeSimpleFile(t, filepath.Join(appDir, "kod-values.yaml"), "image:\n  repository: registry.example/kod/containers/docker.io/example/app\n  tag: 1.0.0\n")
	pkgBytes, err := yaml.Marshal(pkg)
	if err != nil {
		t.Fatal(err)
	}
	writeSimpleFile(t, filepath.Join(appDir, "kod-package.yaml"), string(pkgBytes))
	localBytes, err := yaml.Marshal(local)
	if err != nil {
		t.Fatal(err)
	}
	writeSimpleFile(t, filepath.Join(appDir, "kod-package-local.yaml"), string(localBytes))
	manifestBytes, err := yaml.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	writeSimpleFile(t, filepath.Join(appDir, "kod-app.yaml"), string(manifestBytes))
	chartDir := filepath.Join(appDir, "charts", "demo-1.0.0")
	writeSimpleFile(t, filepath.Join(chartDir, "Chart.yaml"), "apiVersion: v2\nname: demo\nversion: 1.0.0\n")
	writeSimpleFile(t, filepath.Join(chartDir, "values.yaml"), "image:\n  repository: docker.io/example/app\n  tag: 1.0.0\n")
	writeSimpleFile(t, filepath.Join(appDir, "charts", "demo-1.0.0-hints.yaml"), "chartRef:\n  name: demo\n  version: 1.0.0\n")
	writeSimpleFile(t, filepath.Join(appDir, "charts", "demo-1.0.0-values-001.yaml"), "replicaCount: 1\n")
	writeSimpleFile(t, filepath.Join(appDir, "charts", "sub-2.0.0", "Chart.yaml"), "apiVersion: v2\nname: sub\nversion: 2.0.0\n")
	if err := os.MkdirAll(filepath.Join(chartDir, "charts", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartDir, "charts", "sub", "placeholder"), []byte("sub\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, appDir
}

func TestKodAppArchiveExtractRoundTrip(t *testing.T) {
	pkg := testKodPackage()
	local := testKodPackageLocal(pkg)
	metadata := testKodAppMetadata(pkg)
	_, appDir := makeKodAppDirectory(t, pkg, local, metadata)
	archivePath := filepath.Join(t.TempDir(), "kod-demo-1.0.0.kodapp")
	if err := ArchiveKodApp(appDir, archivePath); err != nil {
		t.Fatalf("archive failed: %v", err)
	}
	extracted, err := ExtractKodApp(archivePath, t.TempDir())
	if err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	if filepath.Base(extracted.RootFolder) != "kod-app-demo-1.0.0" || extracted.Legacy {
		t.Fatalf("unexpected extraction: %#v", extracted)
	}
	if err := ValidateKodAppMetadataAgainstPackage(&extracted.Metadata, &extracted.Package); err != nil {
		t.Fatalf("extracted metadata invalid: %v", err)
	}
	if err := ValidateKodPackageLocalAgainstPackage(&extracted.Local, &extracted.Package); err != nil {
		t.Fatalf("extracted local overlay invalid: %v", err)
	}
	if extracted.Metadata.Arch != runtime.GOARCH || extracted.Local.Arch != runtime.GOARCH {
		t.Fatalf("arch not preserved: %#v", extracted)
	}
	if _, err := os.Stat(filepath.Join(extracted.RootFolder, "charts", "demo-1.0.0-values-001.yaml")); err != nil {
		t.Fatalf("package-time values not extracted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(extracted.RootFolder, "charts", "demo-1.0.0", "charts", "sub", "placeholder")); err != nil {
		t.Fatalf("regular subchart placeholder not extracted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(extracted.RootFolder, "containers")); err == nil {
		t.Fatal(".kodapp must not contain container blobs")
	}
}

func testKodAppTarEntry(t *testing.T, path string, entries []tar.Header, contents map[string][]byte) {
	t.Helper()
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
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
	xzCmd := exec.Command("xz", "-c")
	xzCmd.Stdin = bytes.NewReader(tarBuf.Bytes())
	compressed, err := xzCmd.Output()
	if err != nil {
		t.Fatalf("compressing test .kodapp with external xz: %v", err)
	}
	if err := os.WriteFile(path, compressed, 0o644); err != nil {
		t.Fatal(err)
	}
}

func requiredKodAppEntries(t *testing.T, pkg types.Package, local types.KodPackageLocal, metadata types.KodAppMetadata) ([]tar.Header, map[string][]byte) {
	t.Helper()
	top := KodAppTopFolderFor(pkg.Name, pkg.Version)
	manifestBytes, err := yaml.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	localBytes, err := yaml.Marshal(local)
	if err != nil {
		t.Fatal(err)
	}
	packageBytes, err := yaml.Marshal(pkg)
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
		{Name: top + "/kod-package-local.yaml", Typeflag: tar.TypeReg, Mode: 0o644},
	}
	contents := map[string][]byte{
		top + "/kod-app.yaml":           manifestBytes,
		top + "/kod-values.yaml":        []byte("{}\n"),
		top + "/kod-package.yaml":       packageBytes,
		top + "/kod-package-local.yaml": localBytes,
	}
	return headers, contents
}

func TestExtractKodAppRejectsUnsafeAndIncompleteArchives(t *testing.T) {
	pkg := testKodPackage()
	top := KodAppTopFolderFor(pkg.Name, pkg.Version)

	t.Run("path traversal", func(t *testing.T) {
		local := testKodPackageLocal(pkg)
		metadata := testKodAppMetadata(pkg)
		headers, contents := requiredKodAppEntries(t, pkg, local, metadata)
		headers = append(headers, tar.Header{Name: top + "/../evil", Typeflag: tar.TypeReg, Mode: 0o644})
		contents[top+"/../evil"] = []byte("x")
		path := filepath.Join(t.TempDir(), "bad.kodapp")
		testKodAppTarEntry(t, path, headers, contents)
		if _, err := ExtractKodApp(path, t.TempDir()); err == nil {
			t.Fatal("expected traversal rejection")
		}
	})

	t.Run("symlink escape", func(t *testing.T) {
		local := testKodPackageLocal(pkg)
		metadata := testKodAppMetadata(pkg)
		headers, contents := requiredKodAppEntries(t, pkg, local, metadata)
		headers = append(headers, tar.Header{Name: top + "/charts/escape", Typeflag: tar.TypeSymlink, Linkname: "../../outside"})
		path := filepath.Join(t.TempDir(), "bad.kodapp")
		testKodAppTarEntry(t, path, headers, contents)
		if _, err := ExtractKodApp(path, t.TempDir()); err == nil {
			t.Fatal("expected symlink escape rejection")
		}
	})

	t.Run("missing values", func(t *testing.T) {
		local := testKodPackageLocal(pkg)
		metadata := testKodAppMetadata(pkg)
		headers, contents := requiredKodAppEntries(t, pkg, local, metadata)
		filtered := headers[:0]
		for _, header := range headers {
			if header.Name != top+"/kod-values.yaml" {
				filtered = append(filtered, header)
			}
		}
		path := filepath.Join(t.TempDir(), "bad.kodapp")
		testKodAppTarEntry(t, path, filtered, contents)
		if _, err := ExtractKodApp(path, t.TempDir()); err == nil {
			t.Fatal("expected missing values file rejection")
		}
	})

	t.Run("missing local overlay", func(t *testing.T) {
		local := testKodPackageLocal(pkg)
		metadata := testKodAppMetadata(pkg)
		headers, contents := requiredKodAppEntries(t, pkg, local, metadata)
		filtered := headers[:0]
		for _, header := range headers {
			if header.Name != top+"/kod-package-local.yaml" {
				filtered = append(filtered, header)
			}
		}
		path := filepath.Join(t.TempDir(), "bad.kodapp")
		testKodAppTarEntry(t, path, filtered, contents)
		if _, err := ExtractKodApp(path, t.TempDir()); err == nil {
			t.Fatal("expected missing local overlay rejection")
		}
	})

	t.Run("unsupported format version", func(t *testing.T) {
		local := testKodPackageLocal(pkg)
		metadata := testKodAppMetadata(pkg)
		metadata.FormatVersion = "2"
		headers, contents := requiredKodAppEntries(t, pkg, local, metadata)
		path := filepath.Join(t.TempDir(), "bad.kodapp")
		testKodAppTarEntry(t, path, headers, contents)
		if _, err := ExtractKodApp(path, t.TempDir()); err == nil {
			t.Fatal("expected unsupported formatVersion rejection")
		}
	})

	t.Run("arch mismatch", func(t *testing.T) {
		local := testKodPackageLocal(pkg)
		metadata := testKodAppMetadata(pkg)
		if pkg.Arch == "arm64" {
			metadata.Arch = "amd64"
		} else {
			metadata.Arch = "arm64"
		}
		local.Arch = pkg.Arch
		headers, contents := requiredKodAppEntries(t, pkg, local, metadata)
		path := filepath.Join(t.TempDir(), "bad.kodapp")
		testKodAppTarEntry(t, path, headers, contents)
		if _, err := ExtractKodApp(path, t.TempDir()); err == nil {
			t.Fatal("expected arch mismatch rejection")
		}
	})

	t.Run("local overlay mismatch", func(t *testing.T) {
		local := testKodPackageLocal(pkg)
		local.Containers[0].Tag = "9.9.9"
		metadata := testKodAppMetadata(pkg)
		headers, contents := requiredKodAppEntries(t, pkg, local, metadata)
		path := filepath.Join(t.TempDir(), "bad.kodapp")
		testKodAppTarEntry(t, path, headers, contents)
		if _, err := ExtractKodApp(path, t.TempDir()); err == nil {
			t.Fatal("expected local overlay original reference mismatch rejection")
		}
	})
}

func TestExtractLegacyKodAppCompatibility(t *testing.T) {
	legacyPkg := types.Package{Type: "helm", Name: "demo", Version: "1.0.0", Containers: []types.ContainerImage{img("docker.io", "example/app", "1.0.0")}}
	legacyManifest := types.KodAppManifest{
		Format:        types.KodAppFormat,
		FormatVersion: types.KodAppFormatVersion,
		Created:       "2026-12-29T15:00:00Z",
		Creator:       types.KodAppCreator{Name: "kod", Version: "test"},
		Package: types.KodAppPackage{
			Name:          "demo",
			Version:       "1.0.0",
			Type:          "helm",
			FormatVersion: types.KodpkgLegacyFormatVersion,
			SHA256:        HashBytes([]byte("source-kodpkg")),
			Filename:      "kod-demo-1.0.0.kodpkg",
		},
		Registry: types.KodAppRegistry{Host: "registry.example", Project: "kod/containers"},
		Values:   types.KodAppValues{File: "kod-values.yaml"},
		Containers: []types.KodAppContainerMapping{{
			Original:  img("docker.io", "example/app", "1.0.0"),
			Populated: types.ContainerImage{Registry: "registry.example", Repository: "kod/containers/docker.io/example/app", Tag: "1.0.0"},
		}},
	}
	root := t.TempDir()
	top := KodAppTopFolder(legacyManifest)
	appDir := filepath.Join(root, top)
	writeSimpleFile(t, filepath.Join(appDir, "kod-values.yaml"), "{}\n")
	pkgBytes, _ := yaml.Marshal(legacyPkg)
	writeSimpleFile(t, filepath.Join(appDir, "kod-package.yaml"), string(pkgBytes))
	legacyBytes, _ := yaml.Marshal(legacyManifest)
	writeSimpleFile(t, filepath.Join(appDir, "kod-app.yaml"), string(legacyBytes))
	writeSimpleFile(t, filepath.Join(appDir, "charts", "demo-1.0.0", "Chart.yaml"), "apiVersion: v2\nname: demo\nversion: 1.0.0\n")
	archivePath := filepath.Join(t.TempDir(), "legacy.kodapp")
	if err := ArchiveKodApp(appDir, archivePath); err != nil {
		t.Fatalf("archive legacy .kodapp failed: %v", err)
	}
	extracted, err := ExtractKodApp(archivePath, t.TempDir())
	if err != nil {
		t.Fatalf("legacy .kodapp should remain readable: %v", err)
	}
	if !extracted.Legacy || extracted.Metadata.Arch != runtime.GOARCH || extracted.Package.Arch != runtime.GOARCH {
		t.Fatalf("unexpected legacy extraction: %#v", extracted)
	}
	if len(extracted.Local.Containers) != 1 || extracted.Local.Containers[0].Local.Repository != "kod/containers/docker.io/example/app" {
		t.Fatalf("legacy mapping not derived into local overlay: %#v", extracted.Local)
	}
	if err := ValidateKodPackageLocalAgainstPackage(&extracted.Local, &extracted.Package); err != nil {
		t.Fatalf("derived legacy local overlay invalid: %v", err)
	}
}

func TestKodAppRegularFilesOnlyRejectsSymlinks(t *testing.T) {
	pkg := testKodPackage()
	local := testKodPackageLocal(pkg)
	metadata := testKodAppMetadata(pkg)
	_, appDir := makeKodAppDirectory(t, pkg, local, metadata)
	if err := os.Symlink("../../sub-2.0.0", filepath.Join(appDir, "charts", "demo-1.0.0", "charts", "link")); err != nil {
		t.Fatal(err)
	}
	if err := ArchiveKodApp(appDir, filepath.Join(t.TempDir(), "kod-demo-1.0.0.kodapp")); err == nil {
		t.Fatal("ArchiveKodApp accepted a symlink")
	}
	// A safe relative symlink is also rejected by ExtractKodApp under the
	// regular-files-only policy.
	top := KodAppTopFolderFor(pkg.Name, pkg.Version)
	headers, contents := requiredKodAppEntries(t, pkg, local, metadata)
	headers = append(headers, tar.Header{Name: top + "/charts/link", Typeflag: tar.TypeSymlink, Linkname: "demo-1.0.0/Chart.yaml"})
	path := filepath.Join(t.TempDir(), "symlink.kodapp")
	testKodAppTarEntry(t, path, headers, contents)
	if _, err := ExtractKodApp(path, t.TempDir()); err == nil {
		t.Fatal("ExtractKodApp accepted a symlink")
	}
}
