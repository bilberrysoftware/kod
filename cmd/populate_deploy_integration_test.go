//go:build integration

/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kod/internal"
)

func TestPopulateFromKodociInput(t *testing.T) {
	if _, err := exec.LookPath("oras"); err != nil {
		t.Skip("oras CLI not available in PATH; skipping .kodoci populate test")
	}
	work := t.TempDir()
	pkgPath := makeCmdTestKodpkg(t, work)
	ociPath := filepath.Join(work, "kod-demo-1.0.0.kodoci")
	if _, err := internal.PackOCIFromKodpkg(pkgPath, ociPath, internal.OCIPackOptions{Architecture: "amd64", ArchitectureSource: "flag", CreatorVersion: "test"}); err != nil {
		t.Fatalf("create .kodoci fixture failed: %v", err)
	}
	binDir := filepath.Join(t.TempDir(), "bin")
	installFakeCommand(t, binDir, "skopeo", fakeSkopeoScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin:"+filepath.Dir(mustLookPath(t, "oras")))
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("SKOPEO_LOG", filepath.Join(t.TempDir(), "skopeo.log"))
	rawAppPath := filepath.Join(work, "from-kodoci.kodapp")
	appPath := internal.ArchiveFilenameForPlatform(rawAppPath, runtime.GOOS, "amd64")
	restorePopulate := savePopulateGlobals()
	defer restorePopulate()
	populatePackagePath = ociPath
	populateRegistryUrl = "https://registry.example"
	populateProjectFolder = "kod/containers"
	populateOutputPath = rawAppPath
	populateNoDigests = false
	populateCmd.Run(populateCmd, nil)
	beforeBytes, err := os.ReadFile(ociPath)
	if err != nil {
		t.Fatal(err)
	}
	inspect, err := internal.InspectOCIKodoci(ociPath)
	if err != nil {
		t.Fatalf("inspect fixture .kodoci failed: %v", err)
	}
	extracted, err := internal.ExtractKodApp(appPath, t.TempDir())
	if err != nil {
		t.Fatalf("extract .kodapp from .kodoci input failed: %v", err)
	}
	manifest := extracted.Metadata
	if extracted.Package.Name != "demo" || extracted.Package.Version != "1.0.0" || manifest.Package.SHA256 == "" {
		t.Fatalf("unexpected manifest from .kodoci populate: %#v", extracted)
	}
	if manifest.Wrapper == nil || manifest.Wrapper.Filename != filepath.Base(ociPath) || manifest.Wrapper.ManifestDigest != inspect.Manifest.Digest || manifest.Wrapper.KodpkgLayerDigest != inspect.Layer.Digest || manifest.Wrapper.KodpkgLayerDigest != manifest.Package.SHA256 {
		t.Fatalf("unexpected wrapper metadata: %#v (inspect %#v)", manifest.Wrapper, inspect)
	}
	if inspect.Package.Architecture != manifest.Arch || manifest.Arch != extracted.Package.Arch || extracted.Local.Arch != extracted.Package.Arch {
		t.Fatalf("wrapper/package/app/local arch mismatch: inspect=%#v manifest=%#v package=%#v local=%#v", inspect.Package, manifest, extracted.Package, extracted.Local)
	}
	if strings.Contains(string(mustReadFile(t, filepath.Join(extracted.RootFolder, "kod-app.yaml"))), "architecture:") {
		t.Fatal("kod-app.yaml wrapper metadata must not duplicate architecture")
	}
	afterBytes, err := os.ReadFile(ociPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(beforeBytes) != string(afterBytes) {
		t.Fatal("populate modified the source .kodoci bytes")
	}
	reInspect, err := internal.InspectOCIKodoci(ociPath)
	if err != nil || reInspect.Manifest.Digest != inspect.Manifest.Digest || reInspect.Layer.Digest != inspect.Layer.Digest {
		t.Fatalf("source .kodoci wrapper digests changed after populate: %v %#v", err, reInspect)
	}
}

func TestDeployKodociAutoDetectStillWorks(t *testing.T) {
	if _, err := exec.LookPath("oras"); err != nil {
		t.Skip("oras CLI not available in PATH; skipping .kodoci deploy test")
	}
	work := t.TempDir()
	pkgPath := makeCmdTestKodpkg(t, work)
	ociPath := filepath.Join(work, "kod-demo-1.0.0.kodoci")
	if _, err := internal.PackOCIFromKodpkg(pkgPath, ociPath, internal.OCIPackOptions{Architecture: "amd64", ArchitectureSource: "flag", CreatorVersion: "test"}); err != nil {
		t.Fatalf("create .kodoci fixture failed: %v", err)
	}
	binDir := filepath.Join(t.TempDir(), "bin")
	helmLog := filepath.Join(t.TempDir(), "helm.log")
	helmCapture := filepath.Join(t.TempDir(), "helm-capture")
	skopeoLog := filepath.Join(t.TempDir(), "skopeo.log")
	if err := os.MkdirAll(helmCapture, 0o755); err != nil {
		t.Fatal(err)
	}
	installFakeCommand(t, binDir, "helm", fakeHelmScript)
	installFakeCommand(t, binDir, "kubectl", fakeKubectlScript)
	installFakeCommand(t, binDir, "skopeo", fakeSkopeoScript)
	t.Setenv("PATH", binDir+":/usr/bin:/bin:"+filepath.Dir(mustLookPath(t, "oras")))
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("HELM_LOG", helmLog)
	t.Setenv("HELM_CAPTURE_DIR", helmCapture)
	t.Setenv("SKOPEO_LOG", skopeoLog)

	restoreDeploy := saveDeployGlobals()
	defer restoreDeploy()
	resetDeployFlagChanged()
	packagePath = ociPath
	deploymentName = "demo"
	targetNamespace = "default"
	registryUrl = "https://registry.example"
	projectFolder = "kod/containers"
	additionalImagePullSecrets = nil
	valuesFiles = nil
	skipInstall = false
	cleanup = false
	createSecret = false
	noDigests = false
	helmWait = false
	deployCmd.Run(deployCmd, nil)
	skopeoArgs, _ := os.ReadFile(skopeoLog)
	if !strings.Contains(string(skopeoArgs), "copy") {
		t.Fatalf("expected skopeo copy for .kodoci deploy: %s", skopeoArgs)
	}
	helmArgs, _ := os.ReadFile(helmLog)
	if !strings.Contains(string(helmArgs), "upgrade") {
		t.Fatalf("expected helm install for .kodoci deploy: %s", helmArgs)
	}
}

func mustLookPath(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}
	return path
}
