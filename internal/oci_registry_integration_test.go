//go:build integration

/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func startTestZot(t *testing.T) (string, func()) {
	t.Helper()
	zotPath, err := exec.LookPath("zot")
	if err != nil {
		t.Skip("zot registry binary not available in PATH; skipping Zot integration test")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	rootDir := t.TempDir()
	configPath := filepath.Join(rootDir, "zot-config.json")
	config := map[string]interface{}{
		"storage": map[string]interface{}{"rootDirectory": filepath.Join(rootDir, "zotroot")},
		"http":    map[string]interface{}{"address": "127.0.0.1", "port": strconv.Itoa(port)},
		"log":     map[string]interface{}{"level": "error"},
	}
	configBytes, _ := json.Marshal(config)
	if err := os.WriteFile(configPath, configBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(zotPath, "serve", configPath)
	var stderr bytes.Buffer
	cmd.Stdout = &stderr
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start zot: %v", err)
	}
	cleanup := func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	ready := false
	for i := 0; i < 50; i++ {
		resp, err := http.Get(baseURL + "/v2/")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		cleanup()
		t.Fatalf("zot did not become ready: %s", stderr.String())
	}
	return fmt.Sprintf("127.0.0.1:%d", port), cleanup
}

func TestOCIPushPullZotRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("oras"); err != nil {
		t.Skip("oras CLI not available in PATH; skipping Zot integration test")
	}
	address, cleanup := startTestZot(t)
	defer cleanup()

	pkg := makeTestKodpkg(t, "demo", "1.0.0", []testContainer{{arch: "amd64", name: "one"}})
	layoutDir := buildTestOCILayoutDir(t, pkg, nil)
	kodociPath := filepath.Join(t.TempDir(), "kod-demo-1.0.0.kodoci")
	tarOCILayoutDir(t, layoutDir, kodociPath)
	summary, err := ValidateOCIKodoci(kodociPath)
	if err != nil {
		t.Fatal(err)
	}
	ref := address + "/kod/demo:1.0.0"
	pushResult, err := PushOCIKodoci(kodociPath, ref, OCIRegistryOptions{PlainHTTP: true})
	if err != nil {
		t.Fatalf("push failed: %v", err)
	}
	if pushResult.ManifestDigest != summary.ManifestDigest {
		t.Fatalf("push manifest digest changed: got %s want %s", pushResult.ManifestDigest, summary.ManifestDigest)
	}
	// Verify the registry manifest and annotations via ORAS.
	fetchCmd := exec.Command("oras", "manifest", "fetch", "--plain-http", ref)
	fetchOutput, fetchErr := fetchCmd.CombinedOutput()
	if fetchErr != nil {
		t.Fatalf("oras manifest fetch failed: %v: %s", fetchErr, fetchOutput)
	}
	manifest := OCIManifest{}
	if err := json.Unmarshal(fetchOutput, &manifest); err != nil {
		t.Fatalf("invalid fetched manifest: %v", err)
	}
	if manifest.ArtifactType != OCIArtifactTypeKodPackage || manifest.Annotations["com.bilberrysoftware.kod.package.architecture"] != "amd64" {
		t.Fatalf("unexpected fetched manifest: %#v", manifest)
	}
	if manifest.Annotations["com.bilberrysoftware.kod.package.name"] != "demo" {
		t.Fatalf("missing package name annotation in fetched manifest: %#v", manifest.Annotations)
	}

	pullPath := filepath.Join(t.TempDir(), "pulled.kodoci")
	pullResult, err := PullOCIKodoci(ref, pullPath, OCIRegistryOptions{PlainHTTP: true})
	if err != nil {
		t.Fatalf("pull failed: %v", err)
	}
	if pullResult.ManifestDigest != summary.ManifestDigest || pullResult.KodpkgDigest != summary.Info.LayerDigest {
		t.Fatalf("pull digest mismatch: %#v vs %#v", pullResult, summary)
	}
	restoredDir := t.TempDir()
	restoredPath, err := UnpackOCIKodoci(pullPath, restoredDir)
	if err != nil {
		t.Fatalf("unpack pulled .kodoci failed: %v", err)
	}
	originalBytes, _ := os.ReadFile(pkg)
	restoredBytes, _ := os.ReadFile(restoredPath)
	if !bytes.Equal(originalBytes, restoredBytes) {
		t.Fatal("pulled wrapper did not restore byte-identical .kodpkg")
	}

	digestRef := address + "/kod/demo@" + summary.ManifestDigest
	digestPullPath := filepath.Join(t.TempDir(), "pulled-by-digest.kodoci")
	digestResult, err := PullOCIKodoci(digestRef, digestPullPath, OCIRegistryOptions{PlainHTTP: true})
	if err != nil {
		t.Fatalf("digest pull failed: %v", err)
	}
	if digestResult.ManifestDigest != summary.ManifestDigest {
		t.Fatalf("digest pull manifest mismatch: %s vs %s", digestResult.ManifestDigest, summary.ManifestDigest)
	}

	// Failed pull must leave no partial output.
	missingOutput := filepath.Join(t.TempDir(), "should-not-exist.kodoci")
	if _, err := PullOCIKodoci(address+"/kod/missing:1.0.0", missingOutput, OCIRegistryOptions{PlainHTTP: true}); err == nil {
		t.Fatal("expected missing repository pull to fail")
	}
	if _, statErr := os.Stat(missingOutput); statErr == nil {
		t.Fatal("failed pull left a partial output file")
	}
}
