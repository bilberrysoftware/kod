//go:build integration

/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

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
	if !names["oci-layout"] || !names["index.json"] || !names["kod-sumfile.json"] {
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

func TestOCIKodociSumfileCompatibleWithSkopeoAndORAS(t *testing.T) {
	if _, err := exec.LookPath("oras"); err != nil {
		t.Skip("oras CLI not available in PATH; skipping OCI compatibility test")
	}
	pkg := makeTestKodpkg(t, "demo", "1.0.0", []testContainer{{arch: "amd64", name: "one"}})
	outPath := filepath.Join(t.TempDir(), "demo.kodoci")
	result, err := PackOCIFromKodpkg(pkg, outPath, OCIPackOptions{Architecture: "amd64", ArchitectureSource: "flag", CreatorVersion: "test"})
	if err != nil {
		t.Fatalf("pack failed: %v", err)
	}
	if skopeo, err := exec.LookPath("skopeo"); err == nil {
		cmd := exec.Command(skopeo, "inspect", "oci-archive:"+outPath+":"+result.LayoutTag)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("skopeo could not inspect .kodoci with additive sumfile: %v: %s", err, output)
		}
	}
	layoutDir := t.TempDir()
	extract := exec.Command("tar", "-xf", outPath, "-C", layoutDir)
	if output, err := extract.CombinedOutput(); err != nil {
		t.Fatalf("extract .kodoci layout failed: %v: %s", err, output)
	}
	cmd := exec.Command("oras", "manifest", "fetch", "--oci-layout", layoutDir+":"+result.LayoutTag)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("oras could not fetch .kodoci layout with additive sumfile: %v: %s", err, output)
	}
}
