/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package internal

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kod/types"
)

type testOCIImageFixture struct {
	layoutDir      string
	archivePath    string
	manifestBytes  []byte
	configBytes    []byte
	layerBytes     []byte
	manifestDigest string
	configDigest   string
	layerDigest    string
	diffID         string
}

func newTestOCIImageFixture(t *testing.T, tamperLayer bool) testOCIImageFixture {
	t.Helper()
	fixture := testOCIImageFixture{}
	fixture.layerBytes = []byte("oci-layer-content\n")
	fixture.diffID = "sha256:" + sha256HexBytes(fixture.layerBytes)
	fixture.configBytes = []byte(`{"architecture":"amd64","os":"linux","rootfs":{"type":"layers","diff_ids":["` + fixture.diffID + `"]}}`)
	fixture.configDigest = "sha256:" + sha256HexBytes(fixture.configBytes)
	fixture.layerDigest = "sha256:" + sha256HexBytes(fixture.layerBytes)
	fixture.manifestBytes = []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"` + fixture.configDigest + `","size":` + intToString(len(fixture.configBytes)) + `},"layers":[{"mediaType":"application/vnd.oci.image.layer.v1.tar","digest":"` + fixture.layerDigest + `","size":` + intToString(len(fixture.layerBytes)) + `}]}`)
	fixture.manifestDigest = "sha256:" + sha256HexBytes(fixture.manifestBytes)
	indexBytes := []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"` + fixture.manifestDigest + `","size":` + intToString(len(fixture.manifestBytes)) + `,"annotations":{"org.opencontainers.image.ref.name":"kod-image"}}]}`)
	fixture.layoutDir = t.TempDir()
	write := func(name string, data []byte) {
		path := filepath.Join(fixture.layoutDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("oci-layout", []byte(`{"imageLayoutVersion":"1.0.0"}`))
	write("index.json", indexBytes)
	write("blobs/sha256/"+strings.TrimPrefix(fixture.manifestDigest, "sha256:"), fixture.manifestBytes)
	write("blobs/sha256/"+strings.TrimPrefix(fixture.configDigest, "sha256:"), fixture.configBytes)
	layer := append([]byte(nil), fixture.layerBytes...)
	if tamperLayer {
		layer = []byte("tampered-content\n")
	}
	write("blobs/sha256/"+strings.TrimPrefix(fixture.layerDigest, "sha256:"), layer)
	fixture.archivePath = filepath.Join(t.TempDir(), "image.tar")
	if err := writeOCIArchiveFromLayout(fixture.layoutDir, fixture.archivePath); err != nil {
		t.Fatalf("writeOCIArchiveFromLayout: %v", err)
	}
	return fixture
}

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestVerifyOCIArchiveRoundTripAndTamper(t *testing.T) {
	fixture := newTestOCIImageFixture(t, false)
	expected := SourceImageDigestInfo{
		SourceManifestDigest: fixture.manifestDigest,
		SourceConfigDigest:   fixture.configDigest,
		SourceLayerDigests:   []string{fixture.layerDigest},
		SourceDiffIDs:        []string{fixture.diffID},
		SourceOS:             "linux",
		SourceArchitecture:   "amd64",
	}
	info, err := VerifyContainerArchive(fixture.archivePath, types.ContainerImageFormatOCIArchive, expected)
	if err != nil {
		t.Fatalf("VerifyContainerArchive failed: %v", err)
	}
	if info.ManifestDigest != fixture.manifestDigest || info.ConfigDigest != fixture.configDigest || info.Architecture != "amd64" {
		t.Fatalf("unexpected verified info: %#v", info)
	}
	tampered := newTestOCIImageFixture(t, true)
	if _, err := VerifyOCIArchive(tampered.archivePath, expected); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("expected tampered layer digest rejection, got %v", err)
	}
	badExpected := expected
	badExpected.SourceLayerDigests = []string{"sha256:" + strings.Repeat("0", 64)}
	if _, err := VerifyOCIArchive(fixture.archivePath, badExpected); err == nil {
		t.Fatal("expected mismatched expected layer rejection")
	}
}

func TestCopyImageToOCIArchiveWithFakeORAS(t *testing.T) {
	fixture := newTestOCIImageFixture(t, false)
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "oras.log")
	script := `#!/bin/sh
printf '%s\n' "$@" >> "$ORAS_LOG"
if [ "$1" = "cp" ]; then
  for last; do true; done
  dest="${last%:*}"
  mkdir -p "$dest"
  cp -a "$FIXTURE_LAYOUT"/. "$dest"/
  exit 0
fi
exit 1
`
	if err := os.WriteFile(filepath.Join(binDir, "oras"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("ORAS_LOG", logPath)
	t.Setenv("FIXTURE_LAYOUT", fixture.layoutDir)
	outPath := filepath.Join(t.TempDir(), "copied.tar")
	output, err := CopyImageToOCIArchive("docker://registry.example/example/app:1.0.0", outPath, "linux", "amd64", "")
	if err != nil {
		t.Fatalf("CopyImageToOCIArchive failed: %s: %v", output, err)
	}
	if _, err := InspectOCIArchive(outPath); err != nil {
		t.Fatalf("copied OCI archive is invalid: %v", err)
	}
	args, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "cp") || !strings.Contains(string(args), "--platform") || !strings.Contains(string(args), "registry.example/example/app:1.0.0") {
		t.Fatalf("unexpected ORAS arguments: %s", args)
	}
}

func TestNormalizeContainerImageFormat(t *testing.T) {
	for input, want := range map[string]string{
		"":               types.ContainerImageFormatDockerArchive,
		"docker":         types.ContainerImageFormatDockerArchive,
		"docker-archive": types.ContainerImageFormatDockerArchive,
		"oci":            types.ContainerImageFormatOCIArchive,
		"oci-layout":     types.ContainerImageFormatOCIArchive,
		"oci-archive":    types.ContainerImageFormatOCIArchive,
	} {
		got, err := NormalizeContainerImageFormat(input)
		if err != nil || got != want {
			t.Fatalf("NormalizeContainerImageFormat(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	if _, err := NormalizeContainerImageFormat("tar"); err == nil {
		t.Fatal("expected unsupported format rejection")
	}
}

func TestPackageMetadataValidatesContainerImageFormat(t *testing.T) {
	pkg := types.Package{
		Format:        types.KodpkgFormat,
		FormatVersion: types.KodpkgFormatVersion,
		Arch:          "amd64",
		Type:          "helm",
		Name:          "demo",
		Version:       "1.0.0",
		Containers:    []types.ContainerImage{{Repository: "example/app", Tag: "1.0.0", ImageFormat: types.ContainerImageFormatOCIArchive}},
	}
	if err := ValidatePackageMetadata(&pkg); err != nil {
		t.Fatalf("valid imageFormat rejected: %v", err)
	}
	pkg.Containers[0].ImageFormat = "tar"
	if err := ValidatePackageMetadata(&pkg); err == nil {
		t.Fatal("expected invalid imageFormat rejection")
	}
}
