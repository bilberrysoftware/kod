/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateRegistryReference(t *testing.T) {
	validPush := []string{
		"registry.example.com/kod/demo:1.0.0",
		"127.0.0.1:5000/kod/demo:latest",
		"localhost:5000/team/kod/demo:1.0.0-rc1",
	}
	for _, ref := range validPush {
		if err := validateRegistryReference(ref, true); err != nil {
			t.Fatalf("valid push reference %q rejected: %v", ref, err)
		}
	}
	validPull := []string{
		"registry.example.com/kod/demo:1.0.0",
		"127.0.0.1:5000/kod/demo@sha256:" + strings.Repeat("a", 64),
		"registry.example.com/kod/demo:1.0.0@sha256:" + strings.Repeat("b", 64),
	}
	for _, ref := range validPull {
		if err := validateRegistryReference(ref, false); err != nil {
			t.Fatalf("valid pull reference %q rejected: %v", ref, err)
		}
	}
	badRefs := []string{
		"",
		"https://user:pass@registry.example.com/kod/demo:1.0.0",
		"user:pass@registry.example.com/kod/demo:1.0.0",
		"registry.example.com/kod/demo",
		"registry.example.com/kod/demo:",
		"registry.example.com/kod/demo:bad tag",
		"registry.example.com/kod/demo@sha256:abc",
		"registry.example.com",
	}
	for _, ref := range badRefs {
		if err := validateRegistryReference(ref, false); err == nil {
			t.Fatalf("expected bad reference %q to be rejected", ref)
		}
	}
	if err := validateRegistryReference("registry.example.com/kod/demo@sha256:"+strings.Repeat("a", 64), true); err == nil {
		t.Fatal("expected digest destination to be rejected for push")
	}
}

func TestOCIRegistryArgumentConstruction(t *testing.T) {
	pushArgs := buildOrasPushArgs("/tmp/demo.kodoci", "kod-demo-1.0.0", "127.0.0.1:5000/kod/demo:1.0.0", OCIRegistryOptions{
		RegistryConfig: "/tmp/config.json",
		Insecure:       true,
		PlainHTTP:      true,
	})
	pushJoined := strings.Join(pushArgs, " ")
	for _, want := range []string{"cp", "--from-oci-layout /tmp/demo.kodoci:kod-demo-1.0.0", "--to-registry-config /tmp/config.json", "--to-insecure", "--to-plain-http", "127.0.0.1:5000/kod/demo:1.0.0"} {
		if !strings.Contains(pushJoined, want) {
			t.Fatalf("push args missing %q: %v", want, pushArgs)
		}
	}
	pullArgs := buildOrasPullArgs("127.0.0.1:5000/kod/demo:1.0.0", "/tmp/layout", "pulled", OCIRegistryOptions{
		RegistryConfig: "/tmp/config.json",
		Insecure:       true,
		PlainHTTP:      true,
	})
	pullJoined := strings.Join(pullArgs, " ")
	for _, want := range []string{"cp", "--to-oci-layout", "--from-registry-config /tmp/config.json", "--from-insecure", "--from-plain-http", "127.0.0.1:5000/kod/demo:1.0.0", "/tmp/layout:pulled"} {
		if !strings.Contains(pullJoined, want) {
			t.Fatalf("pull args missing %q: %v", want, pullArgs)
		}
	}
}

func TestValidateOCIKodociSummary(t *testing.T) {
	pkg := makeTestKodpkg(t, "demo", "1.0.0", nil)
	layoutDir := buildTestOCILayoutDir(t, pkg, nil)
	kodociPath := filepath.Join(t.TempDir(), "kod-demo-1.0.0.kodoci")
	tarOCILayoutDir(t, layoutDir, kodociPath)
	summary, err := ValidateOCIKodoci(kodociPath)
	if err != nil {
		t.Fatalf("validate failed: %v", err)
	}
	if summary.LayoutTag != "kod-demo-1.0.0" || summary.ManifestDigest == "" || summary.Info.PackageName != "demo" {
		t.Fatalf("unexpected summary: %#v", summary)
	}
}

func TestPushRejectsTamperedBeforeOras(t *testing.T) {
	pkg := makeTestKodpkg(t, "demo", "1.0.0", nil)
	badLayout := buildTestOCILayoutDir(t, pkg, func(layoutDir string, manifest *OCIManifest, index *OCIIndex) {
		layerPath := filepath.Join(layoutDir, "blobs", "sha256", strings.TrimPrefix(manifest.Layers[0].Digest, "sha256:"))
		data, _ := os.ReadFile(layerPath)
		_ = os.WriteFile(layerPath, append(data, 'x'), 0o644)
	})
	badKodoci := filepath.Join(t.TempDir(), "bad.kodoci")
	tarOCILayoutDir(t, badLayout, badKodoci)
	t.Setenv("PATH", "")
	_, err := PushOCIKodoci(badKodoci, "registry.example.com/kod/demo:1.0.0", OCIRegistryOptions{})
	if err == nil {
		t.Fatal("expected tampered wrapper rejection")
	}
	if strings.Contains(strings.ToLower(err.Error()), "oras") {
		t.Fatalf("tampered validation should fail before ORAS check, got: %v", err)
	}
}

func TestPushRejectsTrailingDataBeforeOras(t *testing.T) {
	pkg := makeTestKodpkg(t, "demo", "1.0.0", nil)
	layoutDir := buildTestOCILayoutDir(t, pkg, nil)
	goodKodoci := filepath.Join(t.TempDir(), "good.kodoci")
	tarOCILayoutDir(t, layoutDir, goodKodoci)
	data, err := os.ReadFile(goodKodoci)
	if err != nil {
		t.Fatal(err)
	}
	tampered := filepath.Join(t.TempDir(), "tampered.kodoci")
	if err := os.WriteFile(tampered, append(data, []byte("junk")...), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
	_, err = PushOCIKodoci(tampered, "registry.example.com/kod/demo:1.0.0", OCIRegistryOptions{})
	if err == nil || !strings.Contains(err.Error(), "trailing data") {
		t.Fatalf("expected trailing data rejection, got %v", err)
	}
}

func TestRegistryConfigMissingFile(t *testing.T) {
	pkg := makeTestKodpkg(t, "demo", "1.0.0", nil)
	layoutDir := buildTestOCILayoutDir(t, pkg, nil)
	goodKodoci := filepath.Join(t.TempDir(), "kod-demo-1.0.0.kodoci")
	tarOCILayoutDir(t, layoutDir, goodKodoci)
	_, err := PushOCIKodoci(goodKodoci, "registry.example.com/kod/demo:1.0.0", OCIRegistryOptions{RegistryConfig: filepath.Join(t.TempDir(), "missing.json")})
	if err == nil || !strings.Contains(err.Error(), "registry config") {
		t.Fatalf("expected missing registry config error, got %v", err)
	}
}

func TestInspectOCIKodoci(t *testing.T) {
	pkg := makeTestKodpkg(t, "demo", "1.0.0", nil)
	layoutDir := buildTestOCILayoutDir(t, pkg, nil)
	kodociPath := filepath.Join(t.TempDir(), "kod-demo-1.0.0.kodoci")
	tarOCILayoutDir(t, layoutDir, kodociPath)
	result, err := InspectOCIKodoci(kodociPath)
	if err != nil {
		t.Fatalf("inspect failed: %v", err)
	}
	if !result.Valid || result.Package.Name != "demo" || result.Package.Version != "1.0.0" || result.Package.Architecture != "amd64" {
		t.Fatalf("unexpected inspect result: %#v", result)
	}
	if result.Format.WrapperVersion != OCIWrapperVersion || result.Format.Kodpkg != "kodpkg" || result.Format.KodpkgFormatVersion != "0.2.0" {
		t.Fatalf("unexpected format details: %#v", result.Format)
	}
	if result.Layer.Title != "kod-demo-1.0.0.kodpkg" || result.Layer.Digest == "" || result.Manifest.Digest == "" {
		t.Fatalf("unexpected layer/manifest details: %#v", result)
	}
	badLayout := buildTestOCILayoutDir(t, pkg, func(layoutDir string, manifest *OCIManifest, index *OCIIndex) {
		layerPath := filepath.Join(layoutDir, "blobs", "sha256", strings.TrimPrefix(manifest.Layers[0].Digest, "sha256:"))
		data, _ := os.ReadFile(layerPath)
		_ = os.WriteFile(layerPath, append(data, 'x'), 0o644)
	})
	badPath := filepath.Join(t.TempDir(), "bad.kodoci")
	tarOCILayoutDir(t, badLayout, badPath)
	if _, err := InspectOCIKodoci(badPath); err == nil {
		t.Fatal("expected tampered wrapper inspect failure")
	}
	traversal := filepath.Join(t.TempDir(), "traversal.kodoci")
	writeTarWithTraversal(t, traversal)
	if _, err := InspectOCIKodoci(traversal); err == nil {
		t.Fatal("expected traversal wrapper inspect failure")
	}
}
