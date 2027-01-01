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
	"testing"

	"kod/internal"
)

func TestKodociWrapperPreservesNamespacesFile(t *testing.T) {
	if _, err := exec.LookPath("oras"); err != nil {
		t.Skip("oras CLI not available in PATH; skipping .kodoci namespaces test")
	}
	work := t.TempDir()
	pkgPath := makeS04TestKodpkgWithNamespaces(t, work, []byte(s04NamespacesContent))
	ociPath := filepath.Join(work, "kod-demo-1.0.0.kodoci")
	if _, err := internal.PackOCIFromKodpkg(pkgPath, ociPath, internal.OCIPackOptions{Architecture: "amd64", ArchitectureSource: "flag", CreatorVersion: "test"}); err != nil {
		t.Fatalf("create .kodoci wrapper failed: %v", err)
	}
	restoredPath, err := internal.UnpackOCIKodoci(ociPath, t.TempDir())
	if err != nil {
		t.Fatalf("unpack .kodoci wrapper failed: %v", err)
	}
	root := extractPackageRoot(t, restoredPath)
	embedded, err := os.ReadFile(filepath.Join(root, "kod-namespaces.yaml"))
	if err != nil {
		t.Fatalf("inner .kodpkg in .kodoci missing kod-namespaces.yaml: %v", err)
	}
	if string(embedded) != s04NamespacesContent {
		t.Fatalf("inner .kodpkg namespaces bytes changed through .kodoci: got %q want %q", embedded, s04NamespacesContent)
	}

	// Keep the remaining integration coverage tied to the wrapper path to confirm
	// populate still copies the inner namespace file into the generated .kodapp.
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
	populateAllowLatestTag = false
	populateCmd.Run(populateCmd, nil)
	extracted, err := internal.ExtractKodApp(appPath, t.TempDir())
	if err != nil {
		t.Fatalf("extract .kodapp created from .kodoci failed: %v", err)
	}
	appNamespaces, err := os.ReadFile(filepath.Join(extracted.RootFolder, "kod-namespaces.yaml"))
	if err != nil || string(appNamespaces) != s04NamespacesContent {
		t.Fatalf(".kodapp from .kodoci namespaces file mismatch: err=%v got=%q", err, appNamespaces)
	}
}
