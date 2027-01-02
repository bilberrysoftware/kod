/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"archive/tar"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kod/types"
)

func writeFakeDigestOCIArchive(t *testing.T, archivePath string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(archivePath), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestDigest := fakeDigestSHA(fakeDigestManifest)
	configDigest := fakeDigestSHA(fakeDigestConfig)
	layerDigest := fakeDigestSHA(fakeDigestLayer)
	indexBytes, err := json.Marshal(map[string]interface{}{
		"schemaVersion": 2,
		"mediaType":     "application/vnd.oci.image.index.v1+json",
		"manifests": []map[string]interface{}{{
			"mediaType": "application/vnd.docker.distribution.manifest.v2+json",
			"digest":    manifestDigest,
			"size":      len(fakeDigestManifest),
			"annotations": map[string]string{
				"org.opencontainers.image.ref.name": "kod-image",
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(file)
	write := func(name, content string) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	write("oci-layout", `{"imageLayoutVersion":"1.0.0"}`)
	write("index.json", string(indexBytes))
	write("blobs/sha256/"+strings.TrimPrefix(manifestDigest, "sha256:"), fakeDigestManifest)
	write("blobs/sha256/"+strings.TrimPrefix(configDigest, "sha256:"), fakeDigestConfig)
	write("blobs/sha256/"+strings.TrimPrefix(layerDigest, "sha256:"), fakeDigestLayer)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFinaliseContainerDigestsForOCIArchive(t *testing.T) {
	setupFakeDigestSkopeo(t)
	tempPath := t.TempDir()
	chartDir := filepath.Join(tempPath, "charts")
	hint := types.ContainerImageHint{
		ParentPath:     "image",
		RegistryPath:   "registry",
		RepositoryPath: "repository",
		TagPath:        "tag",
		DigestPath:     "digest",
		PackagedImage:  types.ContainerImage{Registry: "docker.io", Repository: "example/app", Tag: "1.0.0"},
	}
	writeFakeHints(t, filepath.Join(chartDir, "demo-1.0.0-hints.yaml"), []types.ContainerImageHint{hint})
	container := types.ContainerImage{Registry: "docker.io", Repository: "example/app", Tag: "1.0.0", ImageFormat: types.ContainerImageFormatOCIArchive}
	writeFakeDigestOCIArchive(t, containerArchivePath(tempPath, container))
	final, skipped, err := finaliseContainerDigests(tempPath, []types.ContainerImage{container}, []string{"docker.io"}, "linux", "amd64", false, chartDir, "", nil)
	if err != nil {
		t.Fatalf("finalise failed: %v", err)
	}
	if len(skipped) != 0 || len(final) != 1 {
		t.Fatalf("unexpected finalise result: final=%#v skipped=%#v", final, skipped)
	}
	want := fakeDigestSHA(fakeDigestManifest)
	if final[0].ImageFormat != types.ContainerImageFormatOCIArchive || final[0].Digest != want || final[0].Digests == nil || final[0].Digests.PackagedManifestDigest != want {
		t.Fatalf("unexpected OCI archive digest metadata: %#v", final[0])
	}
}
