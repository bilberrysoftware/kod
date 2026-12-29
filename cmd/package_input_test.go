package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kod/internal"
)

func TestResolveKodpkgInputPassthrough(t *testing.T) {
	resolved, cleanup, err := resolveKodpkgInput("/tmp/example.kodpkg")
	if err != nil || resolved != "/tmp/example.kodpkg" {
		t.Fatalf("unexpected passthrough result: %q %v", resolved, err)
	}
	cleanup()
}

func TestResolveKodpkgInputRejectsBadKodoci(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.kodoci")
	if err := os.WriteFile(bad, []byte("not a tar"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveKodpkgInput(bad); err == nil {
		t.Fatal("expected invalid .kodoci rejection")
	}
}

func TestResolveKodpkgInputValidKodoci(t *testing.T) {
	if _, err := exec.LookPath("oras"); err != nil {
		t.Skip("oras CLI not available in PATH; skipping .kodoci input test")
	}
	root := t.TempDir()
	top := "kod-demo-1.0.0"
	chartDir := filepath.Join(root, top, "charts", "demo-1.0.0")
	if err := os.MkdirAll(chartDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartDir, "Chart.yaml"), []byte("apiVersion: v2\nname: demo\nversion: 1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chartDir, "values.yaml"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, top, "kod-package.yaml"), []byte("type: helm\nname: demo\nversion: 1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgPath := filepath.Join(root, top+".kodpkg")
	tarCmd := exec.Command("tar", "-C", root, "-cJf", pkgPath, top)
	if output, err := tarCmd.CombinedOutput(); err != nil {
		t.Fatalf("create fixture kodpkg: %v: %s", err, output)
	}
	ociPath := filepath.Join(root, top+".kodoci")
	if _, err := internal.PackOCIFromKodpkg(pkgPath, ociPath, internal.OCIPackOptions{Architecture: "amd64", ArchitectureSource: "flag", CreatorVersion: "test"}); err != nil {
		t.Fatalf("pack fixture: %v", err)
	}
	resolved, cleanup, err := resolveKodpkgInput(ociPath)
	if err != nil {
		t.Fatalf("resolve valid .kodoci failed: %v", err)
	}
	if !strings.HasSuffix(resolved, "kod-demo-1.0.0.kodpkg") {
		t.Fatalf("unexpected restored path: %q", resolved)
	}
	original, _ := os.ReadFile(pkgPath)
	restored, _ := os.ReadFile(resolved)
	if string(original) != string(restored) {
		t.Fatal("resolved .kodpkg was not byte-identical")
	}
	cleanup()
	if _, err := os.Stat(filepath.Dir(resolved)); err == nil {
		t.Fatal("expected temporary directory to be cleaned up")
	}
}
