/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testDockerArchiveFixture(t *testing.T, layerContent string, tamperLayer bool) (string, string, string) {
	t.Helper()
	layerDigest := "sha256:" + hex.EncodeToString(func() []byte { s := sha256.Sum256([]byte(layerContent)); return s[:] }())
	configBytes := []byte(`{"architecture":"amd64","os":"linux","rootfs":{"type":"layers","diff_ids":["` + layerDigest + `"]}}`)
	configDigest := "sha256:" + hex.EncodeToString(func() []byte { s := sha256.Sum256(configBytes); return s[:] }())
	manifestBytes := []byte(`{"schemaVersion":2,"mediaType":"application/vnd.docker.distribution.manifest.v2+json","config":{"mediaType":"application/vnd.docker.container.image.v1+json","digest":"` + configDigest + `","size":` + intToString(len(configBytes)) + `},"layers":[{"mediaType":"application/vnd.docker.image.rootfs.diff.tar.gzip","digest":"` + layerDigest + `","size":` + intToString(len(layerContent)) + `}]}`)
	archivePath := filepath.Join(t.TempDir(), "image.tar")
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewWriter(file)
	write := func(name string, data []byte) {
		if err := tr.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tr.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	_ = manifestBytes
	write("manifest.json", []byte(`[{"Config":"config.json","RepoTags":[],"Layers":["layer.tar"]}]`))
	write("config.json", configBytes)
	if tamperLayer {
		write("layer.tar", []byte("tampered-layer\n"))
	} else {
		write("layer.tar", []byte(layerContent))
	}
	if err := tr.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return archivePath, configDigest, layerDigest
}

func intToString(value int) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func TestVerifyDockerArchiveTarDetectsTamper(t *testing.T) {
	archivePath, configDigest, layerDigest := testDockerArchiveFixture(t, "layer-one\n", false)
	if err := verifyDockerArchiveTar(archivePath, configDigest, []string{layerDigest}); err != nil {
		t.Fatalf("expected valid archive to verify: %v", err)
	}
	tamperedPath, tamperedConfigDigest, tamperedLayerDigest := testDockerArchiveFixture(t, "layer-one\n", true)
	if err := verifyDockerArchiveTar(tamperedPath, tamperedConfigDigest, []string{tamperedLayerDigest}); err == nil || !strings.Contains(err.Error(), "layer member") {
		t.Fatalf("expected tampered layer to fail, got %v", err)
	}
	if err := verifyDockerArchiveTar(archivePath, configDigest, []string{"sha256:" + strings.Repeat("0", 64)}); err == nil {
		t.Fatal("expected mismatched layer diff ID to fail")
	}
}

func TestConfigsSemanticallyEqualRaw(t *testing.T) {
	source := []byte(`{"architecture":"amd64","os":"linux","config":{"OnBuild":null,"Env":["A=B"]},"rootfs":{"type":"layers","diff_ids":["sha256:aaaa"]}}`)
	target := []byte(`{"rootfs":{"diff_ids":["sha256:aaaa"],"type":"layers"},"config":{"Env":["A=B"]},"os":"linux","architecture":"amd64"}`)
	equal, err := ConfigsSemanticallyEqualRaw(source, target)
	if err != nil || !equal {
		t.Fatalf("expected key order and null optional fields to be ignored, equal=%v err=%v", equal, err)
	}
	changed := []byte(`{"architecture":"amd64","os":"linux","config":{"Env":["A=C"]},"rootfs":{"type":"layers","diff_ids":["sha256:aaaa"]}}`)
	equal, err = ConfigsSemanticallyEqualRaw(source, changed)
	if err != nil || equal {
		t.Fatalf("expected changed config semantics to differ, equal=%v err=%v", equal, err)
	}
	withHealthcheck := []byte(`{"architecture":"amd64","os":"linux","config":{"Env":["A=B"],"Healthcheck":{"Test":["CMD","/health"]}},"rootfs":{"type":"layers","diff_ids":["sha256:aaaa"]}}`)
	withoutHealthcheck := []byte(`{"architecture":"amd64","os":"linux","config":{"Env":["A=B"]},"rootfs":{"type":"layers","diff_ids":["sha256:aaaa"]}}`)
	equal, err = ConfigsSemanticallyEqualRaw(withHealthcheck, withoutHealthcheck)
	if err != nil || !equal {
		t.Fatalf("expected omitted Docker Healthcheck to be tolerated, equal=%v err=%v", equal, err)
	}
	dockerV1 := []byte(`{"architecture":"amd64","os":"linux","container":"abc","container_config":{"Hostname":"abc","Image":"sha256:parent"},"docker_version":"20.10.12","created":"2022-12-22T19:33:52Z","config":{"AttachStderr":false,"AttachStdin":false,"AttachStdout":false,"Cmd":["sh"],"Domainname":"","Entrypoint":null,"Env":["PATH=/bin"],"Hostname":"","Image":"sha256:parent","Labels":null,"OnBuild":null,"OpenStdin":false,"StdinOnce":false,"Tty":false,"User":"","Volumes":null,"WorkingDir":""},"history":[{"created":"2022-12-22T19:33:52Z","created_by":"CMD [\"sh\"]","empty_layer":true}],"rootfs":{"type":"layers","diff_ids":["sha256:aaaa"]}}`)
	ociNormalised := []byte(`{"architecture":"amd64","os":"linux","created":"2022-12-22T19:33:52Z","config":{"Cmd":["sh"],"Env":["PATH=/bin"]},"history":[{"created":"2022-12-22T19:33:52Z","created_by":"CMD [\"sh\"]","empty_layer":true}],"rootfs":{"type":"layers","diff_ids":["sha256:aaaa"]}}`)
	equal, err = ConfigsSemanticallyEqualRaw(dockerV1, ociNormalised)
	if err != nil || !equal {
		t.Fatalf("expected Docker-v1-to-OCI config normalisation to compare equal, equal=%v err=%v", equal, err)
	}
	changedUser := []byte(`{"architecture":"amd64","os":"linux","created":"2022-12-22T19:33:52Z","config":{"Cmd":["sh"],"Env":["PATH=/bin"],"User":"nobody"},"history":[{"created":"2022-12-22T19:33:52Z","created_by":"CMD [\"sh\"]","empty_layer":true}],"rootfs":{"type":"layers","diff_ids":["sha256:aaaa"]}}`)
	equal, err = ConfigsSemanticallyEqualRaw(dockerV1, changedUser)
	if err != nil || equal {
		t.Fatalf("expected changed runtime user to differ, equal=%v err=%v", equal, err)
	}
	withBuildKit := []byte(`{"architecture":"amd64","os":"linux","created":"2022-12-22T19:33:52Z","config":{"Cmd":["sh"],"Env":["PATH=/bin"]},"history":[{"created":"2022-12-22T19:33:52Z","created_by":"CMD [\"sh\"]","empty_layer":true}],"moby.buildkit.buildinfo.v1":"eyJmcm9udGVuZCI6ImRvY2tlcmZpbGUudjAifQ==","rootfs":{"type":"layers","diff_ids":["sha256:aaaa"]}}`)
	equal, err = ConfigsSemanticallyEqualRaw(withBuildKit, ociNormalised)
	if err != nil || !equal {
		t.Fatalf("expected BuildKit metadata to be ignored, equal=%v err=%v", equal, err)
	}
	withDockerShell := []byte(`{"architecture":"amd64","os":"linux","created":"2022-12-22T19:33:52Z","config":{"Cmd":["sh"],"Env":["PATH=/bin"],"Shell":["/busybox/sh","-c"]},"history":[{"created":"2022-12-22T19:33:52Z","created_by":"CMD [\"sh\"]","empty_layer":true}],"rootfs":{"type":"layers","diff_ids":["sha256:aaaa"]}}`)
	equal, err = ConfigsSemanticallyEqualRaw(withDockerShell, ociNormalised)
	if err != nil || !equal {
		t.Fatalf("expected Docker Shell field dropped by OCI conversion to be ignored, equal=%v err=%v", equal, err)
	}
	if _, err := ConfigsSemanticallyEqualRaw([]byte(`{"Digest":"sha256:bbbb"}`), source); err == nil {
		t.Fatal("expected non-config JSON to be rejected")
	}
}

func TestIsWrongArchitectureMessageRecognisesImageIndex(t *testing.T) {
	message := `time="2026-12-31T16:22:48Z" level=fatal msg="Error parsing manifest for image: choosing image instance: no image found in image index for architecture \"amd64\", variant \"\", OS \"linux\""`
	if !IsWrongArchitectureMessage(message) {
		t.Fatal("expected skopeo image-index architecture error to be recognised")
	}
}

func TestResolveSourceImageDigestsSelectsPlatformChild(t *testing.T) {
	layerDigest := "sha256:" + strings.Repeat("1", 64)
	configRaw := []byte(`{"architecture":"amd64","os":"linux","rootfs":{"type":"layers","diff_ids":["` + layerDigest + `"]}}`)
	configDigest := "sha256:" + hex.EncodeToString(func() []byte { s := sha256.Sum256(configRaw); return s[:] }())
	childRaw := []byte(`{"schemaVersion":2,"mediaType":"application/vnd.docker.distribution.manifest.v2+json","config":{"digest":"` + configDigest + `"},"layers":[{"digest":"` + layerDigest + `"}]}`)
	childDigest := "sha256:" + hex.EncodeToString(func() []byte { s := sha256.Sum256(childRaw); return s[:] }())
	indexRaw := []byte(`{"mediaType":"application/vnd.docker.distribution.manifest.list.v2+json","manifests":[{"digest":"` + childDigest + `","platform":{"os":"linux","architecture":"amd64"}},{"digest":"sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","platform":{"os":"linux","architecture":"arm64"}}]}`)
	indexDigest := "sha256:" + hex.EncodeToString(func() []byte { s := sha256.Sum256(indexRaw); return s[:] }())
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "index.json"), indexRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "child.json"), childRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "config.json"), configRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	script := `#!/bin/sh
last=""
for arg in "$@"; do last="$arg"; done
case "$*" in
  *--config*) cat "$TEST_DIGEST_DIR/config.json" ;;
  *@sha256:*) cat "$TEST_DIGEST_DIR/child.json" ;;
  *) cat "$TEST_DIGEST_DIR/index.json" ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "skopeo"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("TEST_DIGEST_DIR", workDir)
	info, err := ResolveSourceImageDigests("docker://registry.example/app", "1.0.0", "linux", "amd64")
	if err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	if info.SourceIndexDigest != indexDigest || info.SourceManifestDigest != childDigest || info.SourceConfigDigest != configDigest {
		t.Fatalf("unexpected source digest selection: %#v", info)
	}
	if len(info.SourceDiffIDs) != 1 || info.SourceDiffIDs[0] != layerDigest {
		t.Fatalf("unexpected diff IDs: %#v", info.SourceDiffIDs)
	}
	if info.SourceOS != "linux" || info.SourceArchitecture != "amd64" {
		t.Fatalf("unexpected platform: %s/%s", info.SourceOS, info.SourceArchitecture)
	}
	if _, err := ResolveSourceImageDigests("docker://registry.example/app", "1.0.0", "linux", "s390x"); err == nil || !IsWrongArchitectureMessage(err.Error()) {
		t.Fatalf("expected missing platform error to match wrong-architecture handling, got %v", err)
	}
}
