/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kod/internal"
	"kod/types"

	"gopkg.in/yaml.v3"
)

const fakeDigestManifest = `{"schemaVersion":2,"mediaType":"application/vnd.docker.distribution.manifest.v2+json","config":{"mediaType":"application/vnd.docker.container.image.v1+json","digest":"sha256:7b35a6ea978161109e1d2b654f5d5eef86e5b6d94be1fc6c5f21646b3ff45965","size":151},"layers":[{"mediaType":"application/vnd.docker.image.rootfs.diff.tar.gzip","digest":"sha256:b01c6cc3b2605d40bfc669efd4bd6a26e04300e838cdb1c0c9a2e6835a91fff2","size":11}]}`
const fakeDigestConfig = `{"architecture":"amd64","os":"linux","rootfs":{"type":"layers","diff_ids":["sha256:b01c6cc3b2605d40bfc669efd4bd6a26e04300e838cdb1c0c9a2e6835a91fff2"]}}`
const fakeDigestLayer = `fake-layer` + "\n"

func fakeDigestSHA(data string) string {
	sum := sha256.Sum256([]byte(data))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func writeFakeDigestArchive(t *testing.T, archivePath string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(archivePath), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewWriter(file)
	write := func(name, content string) {
		if err := tr.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tr.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	write("manifest.json", `[{"Config":"config.json","RepoTags":[],"Layers":["layer.tar"]}]`)
	write("config.json", fakeDigestConfig)
	write("layer.tar", fakeDigestLayer)
	if err := tr.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeFakeHints(t *testing.T, path string, images []types.ContainerImageHint) {
	t.Helper()
	hints := types.HintsFile{
		Format:        types.KodHintsFormat,
		FormatVersion: types.KodHintsFormatVersion,
		ChartRef:      types.HelmChartReference{Name: "demo", Version: "1.0.0"},
		Images:        images,
	}
	data, err := yaml.Marshal(hints)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func setupFakeDigestSkopeo(t *testing.T) {
	t.Helper()
	binDir := filepath.Join(t.TempDir(), "bin")
	installFakeCommand(t, binDir, "skopeo", fakeHelmfileSkopeo)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	t.Setenv("SKOPEO_LOG", filepath.Join(t.TempDir(), "skopeo.log"))
}

func TestFinaliseContainerDigestsRecordsMetadataAndArchiveRoot(t *testing.T) {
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
	writeFakeDigestArchive(t, filepath.Join(tempPath, "containers", "docker.io", "example", "app", "1.0.0.tar"))
	containers := []types.ContainerImage{{Registry: "docker.io", Repository: "example/app", Tag: "1.0.0"}}
	final, skipped, err := finaliseContainerDigests(tempPath, containers, []string{"docker.io"}, "linux", "amd64", false, chartDir, "", nil)
	if err != nil {
		t.Fatalf("finalise failed: %v", err)
	}
	if len(skipped) != 0 || len(final) != 1 {
		t.Fatalf("unexpected finalise result: final=%#v skipped=%#v", final, skipped)
	}
	wantManifest := fakeDigestSHA(fakeDigestManifest)
	if final[0].Digest != wantManifest || final[0].Digests == nil || final[0].Digests.SourceManifestDigest != wantManifest || final[0].Digests.PackagedManifestDigest != wantManifest {
		t.Fatalf("unexpected digest metadata: %#v", final[0])
	}
	if final[0].Digests.SourceIndexDigest != "" || final[0].Digests.SourceConfigDigest != fakeDigestSHA(fakeDigestConfig) || len(final[0].Digests.SourceDiffIDs) != 1 {
		t.Fatalf("unexpected source digest fields: %#v", final[0].Digests)
	}
	if err := internal.SynchroniseHintsWithContainers(chartDir, final); err != nil {
		t.Fatalf("hints sync failed: %v", err)
	}
	hintsData, err := os.ReadFile(filepath.Join(chartDir, "demo-1.0.0-hints.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(hintsData), "digests:") || !strings.Contains(string(hintsData), "sourceManifestDigest: "+wantManifest) {
		t.Fatalf("hints missing digest metadata:\n%s", hintsData)
	}
}

func TestFinaliseContainerDigestsSkipsWrongArchOnlyWhenRequested(t *testing.T) {
	binDir := filepath.Join(t.TempDir(), "bin")
	script := `#!/bin/sh
case "$*" in
  *windows-exporter*) echo 'no image found in image index for architecture "amd64", OS "linux"' >&2; exit 1 ;;
esac
` + fakeSkopeoDigestPrelude + `
exit 0
`
	installFakeCommand(t, binDir, "skopeo", script)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	tempPath := t.TempDir()
	chartDir := filepath.Join(tempPath, "charts")
	validHint := types.ContainerImageHint{ParentPath: "image", RegistryPath: "registry", RepositoryPath: "repository", TagPath: "tag", PackagedImage: types.ContainerImage{Registry: "docker.io", Repository: "example/app", Tag: "1.0.0"}}
	skippedHint := types.ContainerImageHint{ParentPath: "windows", RegistryPath: "registry", RepositoryPath: "repository", TagPath: "tag", PackagedImage: types.ContainerImage{Registry: "ghcr.io", Repository: "prometheus-community/windows-exporter", Tag: "0.31.6"}}
	writeFakeHints(t, filepath.Join(chartDir, "demo-1.0.0-hints.yaml"), []types.ContainerImageHint{validHint, skippedHint})
	writeFakeDigestArchive(t, filepath.Join(tempPath, "containers", "docker.io", "example", "app", "1.0.0.tar"))
	containers := []types.ContainerImage{
		{Registry: "docker.io", Repository: "example/app", Tag: "1.0.0"},
		{Registry: "ghcr.io", Repository: "prometheus-community/windows-exporter", Tag: "0.31.6"},
	}
	if _, _, err := finaliseContainerDigests(tempPath, containers, []string{"docker.io", "ghcr.io"}, "linux", "amd64", false, chartDir, "", nil); err == nil {
		t.Fatal("expected wrong architecture image to fail without --wrong-arch-warn-only")
	}
	final, skipped, err := finaliseContainerDigests(tempPath, containers, []string{"docker.io", "ghcr.io"}, "linux", "amd64", true, chartDir, "", nil)
	if err != nil {
		t.Fatalf("expected wrong architecture image to be skipped: %v", err)
	}
	if len(final) != 1 || final[0].Repository != "example/app" || len(skipped) != 1 || skipped[0].Repository != "prometheus-community/windows-exporter" || !strings.Contains(skipped[0].Reason, "no image found in image index") {
		t.Fatalf("unexpected skipped result: final=%#v skipped=%#v", final, skipped)
	}
	hintsData, err := os.ReadFile(filepath.Join(chartDir, "demo-1.0.0-hints.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	hints := types.HintsFile{}
	if err := yaml.Unmarshal(hintsData, &hints); err != nil {
		t.Fatal(err)
	}
	if len(hints.Images) != 2 || hints.Images[0].Skipped || !hints.Images[1].Skipped {
		t.Fatalf("expected only windows hint to be marked skipped: %#v", hints.Images)
	}
	values := generateDeploymentValues(hints, nil, nil, nil, false)
	if _, exists := values["windows"]; exists {
		t.Fatalf("skipped image should not render a local override: %#v", values)
	}
}

func TestPopulateContainersVerifiesNewPackageTargetDigests(t *testing.T) {
	setupFakeDigestSkopeo(t)
	tempPath := t.TempDir()
	writeFakeDigestArchive(t, filepath.Join(tempPath, "containers", "docker.io", "example", "app", "1.0.0.tar"))
	manifestDigest := fakeDigestSHA(fakeDigestManifest)
	configDigest := fakeDigestSHA(fakeDigestConfig)
	layerDigest := fakeDigestSHA(fakeDigestLayer)
	ctr := types.ContainerImage{
		Registry:   "docker.io",
		Repository: "example/app",
		Tag:        "1.0.0",
		Digest:     manifestDigest,
		Digests: &types.ContainerImageDigests{
			SourceManifestDigest:   manifestDigest,
			SourceConfigDigest:     configDigest,
			SourceLayerDigests:     []string{layerDigest},
			SourceDiffIDs:          []string{layerDigest},
			PackagedManifestDigest: manifestDigest,
		},
	}
	hints := types.HintsFile{
		Format:        types.KodHintsFormat,
		FormatVersion: types.KodHintsFormatVersion,
		ChartRef:      types.HelmChartReference{Name: "demo", Version: "1.0.0"},
		Images: []types.ContainerImageHint{{
			ParentPath:     "image",
			RegistryPath:   "registry",
			RepositoryPath: "repository",
			TagPath:        "tag",
			DigestPath:     "digest",
			PackagedImage:  ctr,
		}},
	}
	pkg := types.Package{Type: "helm", Name: "demo", Version: "1.0.0", Arch: "amd64", Containers: []types.ContainerImage{ctr}}
	result, err := populateContainersIntoRegistryDetailed(tempPath, pkg, &hints, "https://registry.example", "kod/containers", true)
	if err != nil {
		t.Fatalf("populate verification failed: %v", err)
	}
	key := populatedContainerKey(ctr)
	target, ok := result.TargetDigests[key]
	if !ok || target.TargetManifestDigest != manifestDigest || target.TargetConfigDigest != configDigest || len(target.TargetDiffIDs) != 1 || target.TargetDiffIDs[0] != layerDigest {
		t.Fatalf("unexpected target digest metadata: %#v", target)
	}
	if hints.Images[0].PackagedImage.Digest != manifestDigest || hints.Images[0].PackagedImage.Digests == nil || hints.Images[0].PackagedImage.Digests.TargetManifestDigest != manifestDigest {
		t.Fatalf("hints not updated with target metadata: %#v", hints.Images[0].PackagedImage)
	}
	if err := verifyPopulatedTargets(result, pkg); err != nil {
		t.Fatalf("pre-install target verification failed: %v", err)
	}
	result.TargetDigests[key] = types.ContainerImageDigests{TargetManifestDigest: "sha256:" + strings.Repeat("0", 64), TargetConfigDigest: configDigest, TargetDiffIDs: []string{layerDigest}}
	if err := verifyPopulatedTargets(result, pkg); err == nil {
		t.Fatal("expected mismatched target digest to fail pre-install verification")
	}
}

func TestVerifyKodappTargetDigests(t *testing.T) {
	setupFakeDigestSkopeo(t)
	manifestDigest := fakeDigestSHA(fakeDigestManifest)
	configDigest := fakeDigestSHA(fakeDigestConfig)
	layerDigest := fakeDigestSHA(fakeDigestLayer)
	local := types.KodPackageLocal{
		Format:        types.KodPackageLocalFormat,
		FormatVersion: types.KodPackageLocalFormatVersion,
		Arch:          "amd64",
		Type:          "helm",
		Name:          "demo",
		Version:       "1.0.0",
		Containers: []types.KodPackageLocalContainer{{
			Registry:   "docker.io",
			Repository: "example/app",
			Tag:        "1.0.0",
			Digest:     manifestDigest,
			Local: types.ContainerImage{
				Registry:   "registry.example",
				Repository: "kod/containers/docker.io/example/app",
				Tag:        "1.0.0",
				Digest:     manifestDigest,
				Digests: &types.ContainerImageDigests{
					TargetManifestDigest: manifestDigest,
					TargetConfigDigest:   configDigest,
					TargetDiffIDs:        []string{layerDigest},
				},
			},
		}},
	}
	if err := verifyKodappTargetDigests(local); err != nil {
		t.Fatalf("expected new .kodapp target verification to pass: %v", err)
	}
	local.Containers[0].Local.Digests.TargetManifestDigest = "sha256:" + strings.Repeat("0", 64)
	if err := verifyKodappTargetDigests(local); err == nil {
		t.Fatal("expected mismatched .kodapp target digest to fail")
	}
	legacy := types.KodPackageLocal{Containers: []types.KodPackageLocalContainer{{Local: types.ContainerImage{Registry: "registry.example", Repository: "repo", Tag: "1.0.0", Digest: "sha256:abc"}}}}
	if err := verifyKodappTargetDigests(legacy); err != nil {
		t.Fatalf("legacy .kodapp without target metadata should be exempt: %v", err)
	}
}

func TestVerifyKodappTargetDigestsRequiresSkopeo(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	local := types.KodPackageLocal{Containers: []types.KodPackageLocalContainer{{
		Local: types.ContainerImage{
			Registry:   "registry.example",
			Repository: "kod/containers/example/app",
			Tag:        "1.0.0",
			Digest:     fakeDigestSHA(fakeDigestManifest),
			Digests: &types.ContainerImageDigests{
				TargetManifestDigest: fakeDigestSHA(fakeDigestManifest),
				TargetConfigDigest:   fakeDigestSHA(fakeDigestConfig),
				TargetDiffIDs:        []string{fakeDigestSHA(fakeDigestLayer)},
			},
		},
	}}}
	if err := verifyKodappTargetDigests(local); err == nil {
		t.Fatal("expected new .kodapp verification to require skopeo")
	}
}

func TestFinaliseContainerDigestsSkipsSchedulingConstrainedImageWithoutFlag(t *testing.T) {
	binDir := filepath.Join(t.TempDir(), "bin")
	skopeoScript := `#!/bin/sh
case "$*" in
  *windows-exporter*) echo 'no image found in image index for architecture "amd64", OS "linux"' >&2; exit 1 ;;
esac
` + fakeSkopeoDigestPrelude + `
exit 0
`
	helmScript := `#!/bin/sh
cat <<'EOF'
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: windows-exporter
spec:
  template:
    spec:
      nodeSelector:
        kubernetes.io/os: windows
      containers:
        - name: exporter
          image: ghcr.io/prometheus-community/windows-exporter:0.31.6
EOF
`
	installFakeCommand(t, binDir, "skopeo", skopeoScript)
	installFakeCommand(t, binDir, "helm", helmScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	tempPath := t.TempDir()
	chartDir := filepath.Join(tempPath, "charts")
	rootChartDir := filepath.Join(chartDir, "demo-1.0.0")
	if err := os.MkdirAll(rootChartDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootChartDir, "Chart.yaml"), []byte("apiVersion: v2\nname: demo\nversion: 1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	validHint := types.ContainerImageHint{ParentPath: "image", RegistryPath: "registry", RepositoryPath: "repository", TagPath: "tag", PackagedImage: types.ContainerImage{Registry: "docker.io", Repository: "example/app", Tag: "1.0.0"}}
	windowsHint := types.ContainerImageHint{ParentPath: "windows", RegistryPath: "registry", RepositoryPath: "repository", TagPath: "tag", PackagedImage: types.ContainerImage{Registry: "ghcr.io", Repository: "prometheus-community/windows-exporter", Tag: "0.31.6"}}
	writeFakeHints(t, filepath.Join(chartDir, "demo-1.0.0-hints.yaml"), []types.ContainerImageHint{validHint, windowsHint})
	writeFakeDigestArchive(t, filepath.Join(tempPath, "containers", "docker.io", "example", "app", "1.0.0.tar"))
	containers := []types.ContainerImage{
		{Registry: "docker.io", Repository: "example/app", Tag: "1.0.0"},
		{Registry: "ghcr.io", Repository: "prometheus-community/windows-exporter", Tag: "0.31.6"},
	}
	final, skipped, err := finaliseContainerDigests(tempPath, containers, []string{"docker.io", "ghcr.io"}, "linux", "amd64", false, chartDir, rootChartDir, nil)
	if err != nil {
		t.Fatalf("expected scheduling-constrained image to be skipped without --wrong-arch-warn-only: %v", err)
	}
	if len(final) != 1 || len(skipped) != 1 || !strings.Contains(skipped[0].Reason, "scheduled to another OS") {
		t.Fatalf("unexpected scheduling skip result: final=%#v skipped=%#v", final, skipped)
	}
}
