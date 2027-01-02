/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package internal

import (
	"archive/tar"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func makeKodinfoBundleBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	for _, name := range names {
		data := []byte(files[name])
		header := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return compressKodinfoTestXZ(t, buf.Bytes())
}

func compressKodinfoTestXZ(t *testing.T, tarBytes []byte) []byte {
	t.Helper()
	cmd := exec.Command("xz", "-c")
	cmd.Stdin = bytes.NewReader(tarBytes)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("xz compression of test kodinfo bundle failed: %v", err)
	}
	return out
}

func TestLoadKodinfoHTTPSBundle(t *testing.T) {
	originalClient := kodinfoHTTPClient
	t.Cleanup(func() { kodinfoHTTPClient = originalClient })
	files := map[string]string{
		"app.kodinfo":   "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  path: ./app-1.0.0.tgz\nvalues:\n  - path: values.yaml\nhints:\n  - path: hints.yaml\n",
		"values.yaml":   "replicaCount: 2\n",
		"hints.yaml":    "ignoreImages: []\n",
		"app-1.0.0.tgz": "fake-chart-archive",
	}
	bundle := makeKodinfoBundleBytes(t, files)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/meta/app.kodinfo.tar.xz" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(bundle)
	}))
	defer server.Close()
	kodinfoHTTPClient = server.Client()
	loaded, err := LoadKodinfoInput(server.URL + "/meta/app.kodinfo.tar.xz")
	if err != nil {
		t.Fatalf("LoadKodinfoInput bundle failed: %v", err)
	}
	defer func() {
		for _, dir := range loaded.TempDirs {
			_ = os.RemoveAll(dir)
		}
	}()
	if loaded.Doc.Chart == nil || loaded.Doc.Chart.Name != "app" {
		t.Fatalf("unexpected loaded chart: %#v", loaded.Doc.Chart)
	}
	if len(loaded.ValuePaths) != 1 || len(loaded.HintPaths) != 1 || loaded.ChartPath == "" {
		t.Fatalf("bundle files not resolved: %#v", loaded)
	}
	valueData, err := os.ReadFile(loaded.ValuePaths[0])
	if err != nil || string(valueData) != "replicaCount: 2\n" {
		t.Fatalf("unexpected values: %q, %v", valueData, err)
	}
}

func TestLoadKodinfoHTTPSBundleRejectsTraversalAndBadURLs(t *testing.T) {
	originalClient := kodinfoHTTPClient
	t.Cleanup(func() { kodinfoHTTPClient = originalClient })
	badBundle := makeKodinfoBundleBytes(t, map[string]string{
		"app.kodinfo": "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  repository: oci://registry.example.com/charts/app\n",
		"../escape":   "evil",
	})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(badBundle)
	}))
	defer server.Close()
	kodinfoHTTPClient = server.Client()
	if _, err := LoadKodinfoInput(server.URL + "/app.kodinfo.tar.xz"); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("expected traversal rejection, got %v", err)
	}
	for _, input := range []string{
		"http://example.test/app.kodinfo.tar.xz",
		"https://user:pass@example.test/app.kodinfo.tar.xz",
		"https://example.test/app.kodinfo.tar.xz?token=1",
		"https://example.test/app.kodinfo.tar.gz",
		"https://example.test/app.kodinfo.tgz",
	} {
		if _, err := LoadKodinfoInput(input); err == nil {
			t.Fatalf("expected invalid bundle URL %q to fail", input)
		}
	}
}

func TestIsKodinfoInputRecognisesBundleAndOCIURLs(t *testing.T) {
	for _, input := range []string{
		"oci://registry.example.com/kod/kodinfo/app:1.0.0",
		"OCI://registry.example.com/kod/kodinfo/app:1.0.0",
		"https://example.test/app.kodinfo.tar.xz",
	} {
		if !IsKodinfoInput(input) {
			t.Fatalf("expected %q to be recognised as kodinfo input", input)
		}
	}
	if IsKodinfoInput("https://example.test/app.tar.gz") {
		t.Fatal("non-kodinfo archive must not be recognised")
	}
	if IsKodinfoInput("https://example.test/app.kodinfo.tar.gz") || IsKodinfoInput("https://example.test/app.kodinfo.tgz") {
		t.Fatal("legacy gzip kodinfo bundle URLs must not be recognised")
	}
}

func TestPackAndInspectKodinfoOCI(t *testing.T) {
	if _, err := exec.LookPath("oras"); err != nil {
		t.Skip("oras CLI not available in PATH; skipping kodinfo OCI pack test")
	}
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "app.kodinfo"), "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  path: ./app-1.0.0.tgz\nvalues:\n  - path: values.yaml\n")
	writeTestFile(t, filepath.Join(root, "values.yaml"), "replicaCount: 2\n")
	writeTestFile(t, filepath.Join(root, "app-1.0.0.tgz"), "fake-chart-archive")
	archivePath := filepath.Join(t.TempDir(), "app.kodinfooci")
	result, err := PackKodinfoOCI(filepath.Join(root, "app.kodinfo"), archivePath, "test")
	if err != nil {
		t.Fatalf("PackKodinfoOCI failed: %v", err)
	}
	if result.Root != "app.kodinfo" || result.OutputPath != archivePath || result.ManifestDigest == "" || result.LayerDigest == "" {
		t.Fatalf("unexpected pack result: %#v", result)
	}
	info, err := InspectKodinfoOCI(archivePath)
	if err != nil {
		t.Fatalf("InspectKodinfoOCI failed: %v", err)
	}
	if info.Root != "app.kodinfo" || info.FormatVersion != "1" || len(info.Files) != 3 {
		t.Fatalf("unexpected inspect info: %#v", info)
	}
	// Tamper the archive and ensure inspection rejects it.
	tampered := filepath.Join(t.TempDir(), "tampered.kodinfooci")
	raw, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	idx := bytes.Index(raw, []byte("schemaVersion"))
	if idx < 0 {
		t.Fatal("schemaVersion not found in OCI archive")
	}
	for i := idx; i < len(raw); i++ {
		if raw[i] == '2' {
			raw[i] = '3'
			break
		}
	}
	if err := os.WriteFile(tampered, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectKodinfoOCI(tampered); err == nil {
		t.Fatal("expected tampered kodinfo OCI archive to be rejected")
	}
}

func TestKodinfoBundleExcludesUnreferencedFilesAndRejectsSymlinks(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "app.kodinfo"), "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  path: ./app-1.0.0.tgz\n")
	writeTestFile(t, filepath.Join(root, "app-1.0.0.tgz"), "chart")
	writeTestFile(t, filepath.Join(root, "secret.txt"), "not referenced")
	_, _, includes, err := collectKodinfoBundleIncludes(filepath.Join(root, "app.kodinfo"))
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(includes, ",")
	if strings.Contains(joined, "secret.txt") {
		t.Fatalf("unreferenced file included in bundle: %v", includes)
	}
	if err := os.Symlink(filepath.Join(root, "app-1.0.0.tgz"), filepath.Join(root, "link.tgz")); err != nil {
		t.Skip("symlinks unsupported on this filesystem")
	}
	writeTestFile(t, filepath.Join(root, "link.kodinfo"), "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  path: ./link.tgz\n")
	if _, _, _, err := collectKodinfoBundleIncludes(filepath.Join(root, "link.kodinfo")); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("expected symlink rejection, got %v", err)
	}
}

func TestKodinfoBundleNestedChartKodinfoRefsAndRoundTrip(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "helmfile.kodinfo"), "format: kodinfo\nformatVersion: \"1\"\nhelmfile:\n  path: helmfile.yaml\n  chartKodinfos:\n    - ./charts/app.kodinfo\n")
	writeTestFile(t, filepath.Join(root, "helmfile.yaml"), "releases: []\n")
	writeTestFile(t, filepath.Join(root, "charts", "app.kodinfo"), "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  path: ./app-1.0.0.tgz\nhints:\n  - path: hints.yaml\nvalues:\n  - path: values.yaml\n")
	writeTestFile(t, filepath.Join(root, "charts", "values.yaml"), "replicaCount: 7\n")
	writeTestFile(t, filepath.Join(root, "charts", "hints.yaml"), "ignoreImages: []\n")
	writeTestFile(t, filepath.Join(root, "charts", "app-1.0.0.tgz"), "chart-archive")
	// A root-level same-named values file must not be picked instead of the child's.
	writeTestFile(t, filepath.Join(root, "values.yaml"), "wrong: true\n")

	rootDir, rootName, includes, err := collectKodinfoBundleIncludes(filepath.Join(root, "helmfile.kodinfo"))
	if err != nil {
		t.Fatalf("collectKodinfoBundleIncludes failed: %v", err)
	}
	joined := strings.Join(includes, ",")
	for _, want := range []string{"charts/app.kodinfo", "charts/values.yaml", "charts/hints.yaml", "charts/app-1.0.0.tgz"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing child bundle entry %q in includes %v", want, includes)
		}
	}
	if strings.Contains(joined, ",values.yaml") || strings.HasPrefix(joined, "values.yaml,") {
		t.Fatalf("root-level same-named values file wrongly included: %v", includes)
	}
	layerPath := filepath.Join(t.TempDir(), "bundle.tar.xz")
	if _, _, err := writeKodinfoBundleLayer(rootDir, includes, layerPath); err != nil {
		t.Fatalf("writeKodinfoBundleLayer failed: %v", err)
	}
	if _, err := validateKodinfoBundleLayerFile(layerPath); err != nil {
		t.Fatalf("validateKodinfoBundleLayerFile failed: %v", err)
	}
	extractDir := t.TempDir()
	if _, err := extractKodinfoBundleToDir(layerPath, extractDir); err != nil {
		t.Fatalf("extractKodinfoBundleToDir failed: %v", err)
	}
	loaded, err := LoadKodinfoInput(filepath.Join(extractDir, rootName))
	if err != nil {
		t.Fatalf("round-trip LoadKodinfoInput failed: %v", err)
	}
	defer func() {
		for _, dir := range loaded.TempDirs {
			_ = os.RemoveAll(dir)
		}
	}()
	if len(loaded.ChartKodinfos) != 1 || len(loaded.ChartKodinfos[0].ValuePaths) != 1 || len(loaded.ChartKodinfos[0].HintPaths) != 1 {
		t.Fatalf("nested chartKodinfo resources not resolved after extraction: %#v", loaded.ChartKodinfos)
	}
	valueData, err := os.ReadFile(loaded.ChartKodinfos[0].ValuePaths[0])
	if err != nil || string(valueData) != "replicaCount: 7\n" {
		t.Fatalf("unexpected nested values after round-trip: %q, %v", valueData, err)
	}
}

func TestKodinfoBundleLayerValidationRejectsNestedTraversal(t *testing.T) {
	layerPath := filepath.Join(t.TempDir(), "bad.tar.xz")
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	for _, name := range []string{"app.kodinfo", "a/../b"} {
		data := []byte("x")
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(layerPath, compressKodinfoTestXZ(t, tarBuf.Bytes()), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := validateKodinfoBundleLayerFile(layerPath); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("expected nested traversal rejection, got %v", err)
	}
}

func TestLoadAndPullKodinfoOCIWithMockOras(t *testing.T) {
	if _, err := exec.LookPath("oras"); err != nil {
		t.Skip("oras CLI not available in PATH; skipping mock OCI test")
	}
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "app.kodinfo"), "format: kodinfo\nformatVersion: \"1\"\nchart:\n  name: app\n  version: 1.0.0\n  path: ./app-1.0.0.tgz\nvalues:\n  - path: values.yaml\n")
	writeTestFile(t, filepath.Join(root, "values.yaml"), "replicaCount: 2\n")
	writeTestFile(t, filepath.Join(root, "app-1.0.0.tgz"), "fake-chart-archive")
	archivePath := filepath.Join(t.TempDir(), "app.kodinfooci")
	if _, err := PackKodinfoOCI(filepath.Join(root, "app.kodinfo"), archivePath, "test"); err != nil {
		t.Fatalf("PackKodinfoOCI failed: %v", err)
	}
	fixtureLayout := filepath.Join(t.TempDir(), "fixture-layout")
	if err := extractOCILayoutArchive(archivePath, fixtureLayout); err != nil {
		t.Fatalf("extract fixture layout failed: %v", err)
	}
	binDir := t.TempDir()
	script := `#!/bin/sh
if [ "$1" = "version" ]; then
  echo "Version:    1.5.0"
  exit 0
fi
if [ "$1" = "cp" ]; then
  for last; do true; done
  dest="${last%:*}"
  mkdir -p "$dest"
  cp -a "$FIXTURE_LAYOUT"/. "$dest"/
  exit 0
fi
exit 1
`
	install := filepath.Join(binDir, "oras")
	if err := os.WriteFile(install, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("FIXTURE_LAYOUT", fixtureLayout)

	for _, bad := range []string{
		"oci://registry.example.test/kod/kodinfo/app",
		"oci://user:pass@registry.example.test/kod/kodinfo/app:1.0.0",
		"oci://registry.example.test/kod/kodinfo/app:1.0.0?x=1",
	} {
		if _, err := LoadKodinfoInput(bad); err == nil {
			t.Fatalf("expected invalid OCI kodinfo URL %q to fail", bad)
		}
	}
	loaded, err := LoadKodinfoInputWithOptions("oci://registry.example.test/kod/kodinfo/app:1.0.0", KodinfoLoadOptions{})
	if err != nil {
		t.Fatalf("LoadKodinfoInput OCI failed: %v", err)
	}
	defer func() {
		for _, dir := range loaded.TempDirs {
			_ = os.RemoveAll(dir)
		}
	}()
	if loaded.Doc.Chart == nil || loaded.Doc.Chart.Name != "app" || len(loaded.ValuePaths) != 1 {
		t.Fatalf("unexpected OCI-loaded kodinfo: %#v", loaded)
	}
	valueData, err := os.ReadFile(loaded.ValuePaths[0])
	if err != nil || string(valueData) != "replicaCount: 2\n" {
		t.Fatalf("unexpected OCI-loaded values %q, %v", valueData, err)
	}
	pulledPath := filepath.Join(t.TempDir(), "pulled.kodinfooci")
	if _, err := PullKodinfoOCI("registry.example.test/kod/kodinfo/app:1.0.0", pulledPath, OCIRegistryOptions{}); err != nil {
		t.Fatalf("PullKodinfoOCI failed: %v", err)
	}
	info, err := InspectKodinfoOCI(pulledPath)
	if err != nil || info.Root != "app.kodinfo" {
		t.Fatalf("pulled kodinfo archive invalid: %#v, %v", info, err)
	}
}

var _ = io.EOF
