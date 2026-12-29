package internal

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"kod/types"
)

type testContainer struct {
	arch string
	name string
}

func writeSimpleFile(t *testing.T, filename, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filename, err)
	}
	if err := os.WriteFile(filename, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", filename, err)
	}
}

func makeDockerArchive(t *testing.T, destination, architecture string) {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	configName := "config.json"
	configContent := fmt.Sprintf(`{"architecture":%q,"os":"linux"}`, architecture)
	if architecture == "" {
		configContent = `{"os":"linux"}`
	}
	manifestContent := fmt.Sprintf(`[{"Config":%q,"RepoTags":["example:1"]}]`, configName)
	for name, content := range map[string]string{
		"manifest.json": manifestContent,
		configName:      configContent,
		"layer.tar":     "not-a-real-layer\n",
	} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}); err != nil {
			t.Fatalf("write inner header: %v", err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatalf("write inner content: %v", err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close inner tar: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		t.Fatalf("mkdir container dir: %v", err)
	}
	if err := os.WriteFile(destination, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write container tar: %v", err)
	}
}

func makeTestKodpkg(t *testing.T, name, version string, containers []testContainer) string {
	t.Helper()
	root := t.TempDir()
	top := "kod-" + name + "-" + version
	chartDir := filepath.Join(root, top, "charts", name+"-"+version)
	writeSimpleFile(t, filepath.Join(chartDir, "Chart.yaml"), fmt.Sprintf("apiVersion: v2\nname: %s\nversion: %s\nappVersion: \"1.0.0\"\n", name, version))
	writeSimpleFile(t, filepath.Join(chartDir, "values.yaml"), "image:\n  registry: docker.io\n  repository: example/app\n  tag: \"1.0.0\"\n")
	writeSimpleFile(t, filepath.Join(root, top, "charts", name+"-"+version+"-hints.yaml"), fmt.Sprintf("chartRef:\n  name: %s\n  version: %s\nimages: []\n", name, version))
	writeSimpleFile(t, filepath.Join(root, top, "kod-compliance-report.yaml"), "generatedBy: kod\ncomplianceWarnings: []\n")
	images := []types.ContainerImage{}
	for i, ctr := range containers {
		containerName := ctr.name
		if containerName == "" {
			containerName = fmt.Sprintf("image%d", i)
		}
		makeDockerArchive(t, filepath.Join(root, top, "containers", "docker.io", "example", containerName, "1.0.0.tar"), ctr.arch)
		images = append(images, types.ContainerImage{Registry: "docker.io", Repository: "example/" + containerName, Tag: "1.0.0", Digest: "sha256:abc"})
	}
	pkg := types.Package{Type: "helm", Name: name, Version: version, Containers: images}
	pkgYaml, err := yaml.Marshal(pkg)
	if err != nil {
		t.Fatalf("marshal package: %v", err)
	}
	writeSimpleFile(t, filepath.Join(root, top, "kod-package.yaml"), string(pkgYaml))
	pkgPath := filepath.Join(root, top+".kodpkg")
	tarCmd := exec.Command("tar", "-C", root, "-cJf", pkgPath, top)
	if output, err := tarCmd.CombinedOutput(); err != nil {
		t.Fatalf("create test kodpkg: %v: %s", err, output)
	}
	return pkgPath
}

func buildTestOCILayoutDir(t *testing.T, pkgPath string, mutate func(layoutDir string, manifest *OCIManifest, index *OCIIndex)) string {
	t.Helper()
	meta, _, err := readKodpkgMetadata(pkgPath)
	if err != nil {
		t.Fatalf("read metadata: %v", err)
	}
	layerBytes, err := os.ReadFile(pkgPath)
	if err != nil {
		t.Fatal(err)
	}
	layerHash := sha256.Sum256(layerBytes)
	layerDigest := "sha256:" + hex.EncodeToString(layerHash[:])
	filename := filepath.Base(pkgPath)
	annotations := buildOCIAnnotations(meta, "amd64", "flag", layerDigest, int64(len(layerBytes)), filename, "test", "2026-12-28T00:00:00Z")
	manifest := buildOCIManifest(layerDigest, int64(len(layerBytes)), filename, annotations)
	layoutDir := t.TempDir()
	writeSimpleFile(t, filepath.Join(layoutDir, "oci-layout"), `{"imageLayoutVersion":"1.0.0"}`)
	configBytes := []byte("{}")
	configHash := sha256.Sum256(configBytes)
	configHex := hex.EncodeToString(configHash[:])
	manifestBytes, _ := json.Marshal(manifest)
	manifestHash := sha256.Sum256(manifestBytes)
	manifestDigest := "sha256:" + hex.EncodeToString(manifestHash[:])
	index := OCIIndex{
		SchemaVersion: 2,
		MediaType:     OCIIndexMediaType,
		Manifests: []OCIDescriptor{{
			MediaType:    OCIManifestMediaType,
			Digest:       manifestDigest,
			Size:         int64(len(manifestBytes)),
			ArtifactType: manifest.ArtifactType,
			Annotations:  map[string]string{"org.opencontainers.image.ref.name": layoutTagFor(meta.Name, meta.Version)},
		}},
	}
	writeSimpleFile(t, filepath.Join(layoutDir, "blobs", "sha256", configHex), string(configBytes))
	writeSimpleFile(t, filepath.Join(layoutDir, "blobs", "sha256", strings.TrimPrefix(layerDigest, "sha256:")), string(layerBytes))
	writeSimpleFile(t, filepath.Join(layoutDir, "blobs", "sha256", strings.TrimPrefix(manifestDigest, "sha256:")), string(manifestBytes))
	indexBytes, _ := json.Marshal(index)
	writeSimpleFile(t, filepath.Join(layoutDir, "index.json"), string(indexBytes))
	if mutate != nil {
		mutate(layoutDir, &manifest, &index)
	}
	return layoutDir
}

func tarOCILayoutDir(t *testing.T, layoutDir, outputPath string) {
	t.Helper()
	file, err := os.Create(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	tw := tar.NewWriter(file)
	walkErr := filepath.Walk(layoutDir, func(pathName string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(layoutDir, pathName)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		name := filepath.ToSlash(rel)
		if info.IsDir() {
			return tw.WriteHeader(&tar.Header{Name: name + "/", Mode: 0o755, Typeflag: tar.TypeDir})
		}
		data, err := os.ReadFile(pathName)
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err = tw.Write(data)
		return err
	})
	if walkErr != nil {
		t.Fatal(walkErr)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOCIManifestContract(t *testing.T) {
	annotations := map[string]string{
		"org.opencontainers.image.title":                      "kod-demo-1.0.0",
		"org.opencontainers.image.version":                    "1.0.0",
		"org.opencontainers.image.created":                    "2026-12-28T00:00:00Z",
		"com.bilberrysoftware.kod.oci.wrapperVersion":         OCIWrapperVersion,
		"com.bilberrysoftware.kod.kodpkg.format":              "kodpkg",
		"com.bilberrysoftware.kod.kodpkg.formatVersion":       "0.2.0",
		"com.bilberrysoftware.kod.kodpkg.filename":            "kod-demo-1.0.0.kodpkg",
		"com.bilberrysoftware.kod.kodpkg.digest":              "sha256:" + strings.Repeat("a", 64),
		"com.bilberrysoftware.kod.kodpkg.size":                "123",
		"com.bilberrysoftware.kod.package.name":               "demo",
		"com.bilberrysoftware.kod.package.version":            "1.0.0",
		"com.bilberrysoftware.kod.package.type":               "helm",
		"com.bilberrysoftware.kod.package.architecture":       "amd64",
		"com.bilberrysoftware.kod.package.architectureSource": "flag",
		"com.bilberrysoftware.kod.creator.name":               "kod",
		"com.bilberrysoftware.kod.creator.version":            "test",
	}
	manifest := buildOCIManifest("sha256:"+strings.Repeat("a", 64), 123, "kod-demo-1.0.0.kodpkg", annotations)
	info, err := validateOCIManifestContract(manifest)
	if err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	if info.LayerTitle != "kod-demo-1.0.0.kodpkg" || info.Architecture != "amd64" || info.LayerDigest == "" {
		t.Fatalf("unexpected info: %#v", info)
	}
	tampered := manifest
	tampered.ArtifactType = "application/vnd.example.wrong"
	if _, err := validateOCIManifestContract(tampered); err == nil {
		t.Fatal("expected unsupported artifactType rejection")
	}
	tampered = manifest
	tampered.Layers = append([]OCIDescriptor{}, manifest.Layers...)
	tampered.Layers[0].MediaType = "application/vnd.example.wrong"
	if _, err := validateOCIManifestContract(tampered); err == nil {
		t.Fatal("expected unsupported layer mediaType rejection")
	}
	tampered = manifest
	tampered.Layers = append([]OCIDescriptor{}, manifest.Layers...)
	tampered.Layers[0].Annotations = map[string]string{"org.opencontainers.image.title": "../evil.kodpkg"}
	if _, err := validateOCIManifestContract(tampered); err == nil {
		t.Fatal("expected path traversal layer title rejection")
	}
	tampered = manifest
	tampered.Config.Digest = "sha256:" + strings.Repeat("b", 64)
	if _, err := validateOCIManifestContract(tampered); err == nil {
		t.Fatal("expected wrong empty config rejection")
	}
}

func TestNormalizeArchitecture(t *testing.T) {
	for input, want := range map[string]string{"amd64": "amd64", "x86_64": "amd64", "aarch64": "arm64", "ARM64": "arm64", "multi": "multi"} {
		got, err := normalizeArchitecture(input)
		if err != nil || got != want {
			t.Fatalf("normalizeArchitecture(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, bad := range []string{"", "not-an-arch", "unknown"} {
		if _, err := normalizeArchitecture(bad); err == nil {
			t.Fatalf("expected invalid architecture %q to fail", bad)
		}
	}
}

func TestParseOrasVersion(t *testing.T) {
	major, minor, patch, text, err := parseOrasVersion("Version:        1.5.0\nGo version: go1.27.4\n")
	if err != nil || major != 1 || minor != 5 || patch != 0 || text != "1.5.0" {
		t.Fatalf("unexpected parse result: %d.%d.%d %q %v", major, minor, patch, text, err)
	}
	if _, _, _, _, err := parseOrasVersion("not a version"); err == nil {
		t.Fatal("expected parse failure")
	}
}

func TestResolveArchitecture(t *testing.T) {
	missing := makeTestKodpkg(t, "missing", "1.0.0", nil)
	meta, folder, err := readKodpkgMetadata(missing)
	if err != nil {
		t.Fatal(err)
	}
	if arch, source, err := resolveArchitecture(meta, OCIPackOptions{Architecture: "amd64", ArchitectureSource: "flag"}, missing, folder); err != nil || arch != "amd64" || source != "flag" {
		t.Fatalf("explicit arch failed: %q %q %v", arch, source, err)
	}
	if _, _, err := resolveArchitecture(meta, OCIPackOptions{Architecture: "not-an-arch"}, missing, folder); err == nil {
		t.Fatal("expected invalid explicit arch error")
	}
	if _, _, err := resolveArchitecture(meta, OCIPackOptions{}, missing, folder); err == nil || !strings.Contains(err.Error(), "--arch") {
		t.Fatalf("expected --arch requirement for missing arch, got %v", err)
	}
	meta.Architecture = "arm64"
	if arch, source, err := resolveArchitecture(meta, OCIPackOptions{}, missing, folder); err != nil || arch != "arm64" || source != "metadata" {
		t.Fatalf("metadata arch failed: %q %q %v", arch, source, err)
	}
	meta.Architecture = "invalid"
	if _, _, err := resolveArchitecture(meta, OCIPackOptions{}, missing, folder); err == nil {
		t.Fatal("expected invalid metadata arch error")
	}
	meta = kodpkgMetadata{Arch: "arm64"}
	if arch, source, err := resolveArchitecture(meta, OCIPackOptions{}, missing, folder); err != nil || arch != "arm64" || source != "metadata" {
		t.Fatalf("top-level arch metadata failed: %q %q %v", arch, source, err)
	}
	if arch, source, err := resolveArchitecture(meta, OCIPackOptions{Architecture: "arm64"}, missing, folder); err != nil || arch != "arm64" || source != "flag" {
		t.Fatalf("matching explicit arch failed: %q %q %v", arch, source, err)
	}
	if _, _, err := resolveArchitecture(meta, OCIPackOptions{Architecture: "amd64"}, missing, folder); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("expected conflicting --arch error, got %v", err)
	}

	inferred := makeTestKodpkg(t, "inferred", "1.0.0", []testContainer{{arch: "amd64", name: "one"}})
	meta, folder, err = readKodpkgMetadata(inferred)
	if err != nil {
		t.Fatal(err)
	}
	if arch, source, err := resolveArchitecture(meta, OCIPackOptions{}, inferred, folder); err != nil || arch != "amd64" || source != "containers" {
		t.Fatalf("container inferred arch failed: %q %q %v", arch, source, err)
	}

	ambiguous := makeTestKodpkg(t, "ambiguous", "1.0.0", []testContainer{{arch: "amd64", name: "one"}, {arch: "arm64", name: "two"}})
	meta, folder, err = readKodpkgMetadata(ambiguous)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveArchitecture(meta, OCIPackOptions{}, ambiguous, folder); err == nil || !strings.Contains(err.Error(), "--arch") {
		t.Fatalf("expected --arch requirement for ambiguous images, got %v", err)
	}
}

func TestUnpackOCIKodociRoundTripAndValidation(t *testing.T) {
	pkg := makeTestKodpkg(t, "demo", "1.0.0", []testContainer{{arch: "amd64", name: "one"}})
	layoutDir := buildTestOCILayoutDir(t, pkg, nil)
	if info, err := validateOCILayoutDir(layoutDir, true); err != nil {
		t.Fatalf("valid generated layout rejected: %v", err)
	} else if info.Architecture != "amd64" || info.PackageName != "demo" {
		t.Fatalf("unexpected layout info: %#v", info)
	}
	validTar := filepath.Join(t.TempDir(), "demo.kodoci")
	tarOCILayoutDir(t, layoutDir, validTar)
	outDir := t.TempDir()
	restored, err := UnpackOCIKodoci(validTar, outDir)
	if err != nil {
		t.Fatalf("unpack valid .kodoci: %v", err)
	}
	original, _ := os.ReadFile(pkg)
	got, _ := os.ReadFile(restored)
	if !bytes.Equal(original, got) {
		t.Fatal("restored .kodpkg is not byte-identical")
	}
	if _, err := UnpackOCIKodoci(validTar, outDir); err == nil {
		t.Fatal("expected existing output file refusal")
	}

	// Tampered layer content while keeping the descriptor digest must fail.
	badLayout := buildTestOCILayoutDir(t, pkg, func(layoutDir string, manifest *OCIManifest, index *OCIIndex) {
		layerPath := filepath.Join(layoutDir, "blobs", "sha256", strings.TrimPrefix(manifest.Layers[0].Digest, "sha256:"))
		data, _ := os.ReadFile(layerPath)
		_ = os.WriteFile(layerPath, append(data, 'x'), 0o644)
	})
	badTar := filepath.Join(t.TempDir(), "bad.kodoci")
	tarOCILayoutDir(t, badLayout, badTar)
	if _, err := UnpackOCIKodoci(badTar, t.TempDir()); err == nil {
		t.Fatal("expected tampered layer digest/size rejection")
	}

	// Path traversal entry in outer tar must be rejected.
	traversalTar := filepath.Join(t.TempDir(), "traversal.kodoci")
	writeTarWithTraversal(t, traversalTar)
	if _, err := UnpackOCIKodoci(traversalTar, t.TempDir()); err == nil {
		t.Fatal("expected path traversal entry rejection")
	}
}

func writeTarWithTraversal(t *testing.T, destination string) {
	t.Helper()
	file, err := os.Create(destination)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	tw := tar.NewWriter(file)
	for name, content := range map[string]string{"../evil": "bad", "oci-layout": `{"imageLayoutVersion":"1.0.0"}`} {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(content))
	}
	_ = tw.Close()
}

func TestPackOCIFromKodpkgWithORAS(t *testing.T) {
	if _, err := exec.LookPath("oras"); err != nil {
		t.Skip("oras CLI not available in PATH; skipping ORAS round-trip test")
	}
	pkg := makeTestKodpkg(t, "demo", "1.0.0", []testContainer{{arch: "amd64", name: "one"}})
	outPath := filepath.Join(t.TempDir(), "demo.kodoci")
	result, err := PackOCIFromKodpkg(pkg, outPath, OCIPackOptions{Architecture: "amd64", ArchitectureSource: "flag", CreatorVersion: "test"})
	if err != nil {
		t.Fatalf("pack failed: %v", err)
	}
	if result.Architecture != "amd64" || result.ArchitectureSource != "flag" || result.ManifestDigest == "" || result.KodpkgDigest == "" {
		t.Fatalf("unexpected pack result: %#v", result)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("output missing: %v", err)
	}
	// Verify the outer .kodoci is a raw tar with layout entries at root.
	file, err := os.Open(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	tr := tar.NewReader(file)
	names := map[string]bool{}
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names[strings.TrimSuffix(header.Name, "/")] = true
	}
	if !names["oci-layout"] || !names["index.json"] {
		t.Fatalf("missing layout entries in .kodoci: %#v", names)
	}
	restored, err := UnpackOCIKodoci(outPath, t.TempDir())
	if err != nil {
		t.Fatalf("unpack failed: %v", err)
	}
	original, _ := os.ReadFile(pkg)
	got, _ := os.ReadFile(restored)
	if !bytes.Equal(original, got) {
		t.Fatal("ORAS round-trip did not preserve exact .kodpkg")
	}
	listCmd := exec.Command("tar", "-tJf", restored)
	if output, err := listCmd.CombinedOutput(); err != nil {
		t.Fatalf("tar -tJf failed on restored package: %v: %s", err, output)
	}
}

func TestPackOCIFromKodpkgRequiresOras(t *testing.T) {
	t.Setenv("PATH", "")
	if err := CheckOrasVersion(); err == nil || !strings.Contains(strings.ToLower(err.Error()), "oras") {
		t.Fatalf("expected clear missing ORAS error, got %v", err)
	}
}

func TestPackOCIFromKodpkgValidatesInputBeforeORAS(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	missing := filepath.Join(t.TempDir(), "missing.kodpkg")
	out := filepath.Join(t.TempDir(), "out.kodoci")
	_, err := PackOCIFromKodpkg(missing, out, OCIPackOptions{Architecture: "amd64"})
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("expected missing package error before ORAS lookup, got %v", err)
	}
}
