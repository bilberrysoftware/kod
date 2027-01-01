//go:build integration

/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageZotRealDownloads(t *testing.T) {
	requireOpenSSL(t)
	outPath := filepath.Join(t.TempDir(), "kod-zot-linux-amd64.tar.xz")
	result, err := PackageZot(context.Background(), ZotPackageOptions{
		KodVersion: "v0.4.0",
		Output:     outPath,
	})
	if err != nil {
		t.Fatalf("real PackageZot failed: %v", err)
	}
	t.Logf("root=%s output=%s zot=%s", result.RootName, filepath.Base(result.OutputPath), result.Manifest.Zot.Version)
	for label, binary := range map[string]struct {
		Source           string
		ChecksumVerified bool
		SourceChecksum   string
		SourceURL        string
		SHA256           string
	}{
		"server": {result.Manifest.Zot.Server.Source, result.Manifest.Zot.Server.ChecksumVerified, result.Manifest.Zot.Server.SourceChecksum, result.Manifest.Zot.Server.SourceURL, result.Manifest.Zot.Server.SHA256},
		"cli":    {result.Manifest.Zot.CLI.Source, result.Manifest.Zot.CLI.ChecksumVerified, result.Manifest.Zot.CLI.SourceChecksum, result.Manifest.Zot.CLI.SourceURL, result.Manifest.Zot.CLI.SHA256},
	} {
		t.Logf("%s source=%s checksumVerified=%v sourceChecksum=%s sha256=%s", label, binary.Source, binary.ChecksumVerified, binary.SourceChecksum, binary.SHA256)
		if binary.Source != "download" || !binary.ChecksumVerified || binary.SourceChecksum == "" || binary.SourceURL == "" || binary.SHA256 == "" {
			t.Fatalf("unexpected downloaded Zot %s metadata: %#v", label, binary)
		}
	}
	if result.Manifest.Zot.Version != ZotPinnedVersion {
		t.Fatalf("Zot version = %q, want %q", result.Manifest.Zot.Version, ZotPinnedVersion)
	}
	if _, err := VerifyZotArchive(outPath, os.Getenv("KOD_TRUST_ANCHOR_FILE")); err != nil {
		t.Fatalf("real PackageZot integrity verification failed: %v", err)
	}
	if _, err := os.Stat(outPath + ".sha256"); err != nil {
		t.Fatalf("real Zot outer .sha256 missing: %v", err)
	}
	unpacked, err := UnpackZot(outPath, t.TempDir())
	if err != nil {
		t.Fatalf("real UnpackZot failed: %v", err)
	}
	manifest, err := validateZotRoot(unpacked)
	if err != nil || manifest == nil {
		t.Fatalf("real unpacked Zot manifest invalid: %v", err)
	}
	if out, err := exec.Command("sh", "-n", filepath.Join(unpacked, zotInstallName)).CombinedOutput(); err != nil {
		t.Fatalf("real Zot install.sh syntax check failed: %v %s", err, out)
	}
	out, err := exec.Command(filepath.Join(unpacked, "bin", "zot"), "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("real extracted zot --version failed: %v %s", err, out)
	}
	if !strings.Contains(string(out), strings.TrimPrefix(ZotPinnedVersion, "v")) {
		t.Fatalf("real zot --version output %q does not contain %q", out, ZotPinnedVersion)
	}
	if _, err := os.Stat(filepath.Join(unpacked, "bin", "zli")); err != nil {
		t.Fatalf("real zli missing: %v", err)
	}
}
