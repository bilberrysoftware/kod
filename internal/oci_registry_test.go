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
	"strings"
	"testing"
	"time"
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
