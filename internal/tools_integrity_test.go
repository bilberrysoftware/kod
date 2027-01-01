/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kod/internal/supplychain"
)

func makeS10ToolsArchive(t *testing.T) string {
	t.Helper()
	requireOpenSSL(t)
	_, lookPath, probe, self := makeTestToolsLocalFixtures(t, false)
	outPath := filepath.Join(t.TempDir(), "kod-tools.tar.xz")
	if _, err := PackageTools(context.Background(), ToolsPackageOptions{
		OS: "linux", Arch: "amd64", Local: true, KodVersion: "v0.4.0", Output: outPath,
		LookPath: lookPath, ValidateBinary: allowTestToolsBinary,
		SelfExecutable: func() (string, error) { return self, nil },
		VersionProbe:   probe,
		Fetch:          func(context.Context, string) ([]byte, error) { t.Fatal("unexpected network fetch"); return nil, nil },
	}); err != nil {
		t.Fatalf("PackageTools failed: %v", err)
	}
	return outPath
}

func makeS10ZotArchive(t *testing.T) string {
	t.Helper()
	requireOpenSSL(t)
	_, lookPath := makeTestZotFixtures(t)
	outPath := filepath.Join(t.TempDir(), "kod-zot.tar.xz")
	if _, err := PackageZot(context.Background(), ZotPackageOptions{
		Local: true, KodVersion: "v0.4.0", Output: outPath,
		LookPath: lookPath, ValidateBinary: allowTestToolsBinary,
		Fetch: func(context.Context, string) ([]byte, error) { t.Fatal("unexpected network fetch"); return nil, nil },
	}); err != nil {
		t.Fatalf("PackageZot failed: %v", err)
	}
	return outPath
}

func TestS10KodToolsAndZotVerifyAndUnpack(t *testing.T) {
	anchor := os.Getenv(supplychain.EnvTrustAnchorFile)
	toolsPath := makeS10ToolsArchive(t)
	result, err := VerifyToolsArchive(toolsPath, anchor)
	if err != nil || !result.KodSigned || result.Kind != "tools" {
		t.Fatalf("VerifyToolsArchive valid = %#v, %v", result, err)
	}
	unpacked, err := UnpackTools(toolsPath, t.TempDir())
	if err != nil {
		t.Fatalf("UnpackTools valid failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(unpacked, "install.sh")); err != nil {
		t.Fatalf("unpacked tools missing install.sh: %v", err)
	}
	zotPath := makeS10ZotArchive(t)
	zresult, err := VerifyZotArchive(zotPath, anchor)
	if err != nil || !zresult.KodSigned || zresult.Kind != "zot" {
		t.Fatalf("VerifyZotArchive valid = %#v, %v", zresult, err)
	}
	zunpacked, err := UnpackZot(zotPath, t.TempDir())
	if err != nil {
		t.Fatalf("UnpackZot valid failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(zunpacked, "kod-zot.yaml")); err != nil {
		t.Fatalf("unpacked Zot missing manifest: %v", err)
	}
}

func copyS10ArchiveWithSidecars(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".sha256", ".sig.json", ".sbom.sig.json"} {
		sidecar, err := os.ReadFile(src + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst+suffix, sidecar, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestS10ToolsTamperFailsBeforeExtractionOrInstall(t *testing.T) {
	anchor := os.Getenv(supplychain.EnvTrustAnchorFile)
	validPath := makeS10ToolsArchive(t)
	dir := t.TempDir()
	tampered := filepath.Join(dir, "kod-tools-v0.4.0-linux-amd64.tar.xz")
	copyS10ArchiveWithSidecars(t, validPath, tampered)
	file, err := os.OpenFile(tampered, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.Write([]byte{0})
	_ = file.Close()
	if _, err := VerifyToolsArchive(tampered, anchor); err == nil {
		t.Fatal("tampered tools archive verified")
	}
	outDir := filepath.Join(dir, "out")
	if _, err := UnpackTools(tampered, outDir); err == nil {
		t.Fatal("tampered tools archive unpacked")
	}
	if _, err := os.Stat(outDir); !os.IsNotExist(err) {
		t.Fatalf("UnpackTools created output directory before verification: %v", err)
	}
	prefix := filepath.Join(dir, "prefix")
	var stdout, stderr bytes.Buffer
	if err := DeployTools(context.Background(), tampered, prefix, &stdout, &stderr); err == nil {
		t.Fatal("tampered tools archive deployed")
	}
	if _, err := os.Stat(filepath.Join(prefix, "bin")); !os.IsNotExist(err) {
		t.Fatalf("DeployTools installed files from tampered archive: %v", err)
	}
	// Tamper each outer sidecar independently and confirm failure before extraction.
	for _, suffix := range []string{".sha256", ".sig.json", ".sbom.sig.json"} {
		copyPath := filepath.Join(dir, "sidecar-"+suffix+".tar.xz")
		copyS10ArchiveWithSidecars(t, validPath, copyPath)
		if err := os.WriteFile(copyPath+suffix, []byte("tampered"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := VerifyToolsArchive(copyPath, anchor); err == nil {
			t.Fatalf("tampered sidecar %s accepted", suffix)
		}
	}
}

func TestS10GenericExternalToolsWarnAndContinue(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nset -eu\nPREFIX=\"${PREFIX:-/usr/local}\"\nif [ \"$#\" -gt 0 ] && [ \"$1\" = \"--prefix\" ]; then PREFIX=\"$2\"; fi\nmkdir -p \"$PREFIX/bin\"\nprintf 'generic-tool\\n' > \"$PREFIX/bin/generic-tool\"\nchmod 0755 \"$PREFIX/bin/generic-tool\"\n"
	archivePath := filepath.Join(dir, "my-tools.tgz")
	data := makeTestTarGz(t, []testTarEntry{
		{name: "install.sh", content: script, mode: 0o755},
		{name: "bin/generic-tool", content: "binary", mode: 0o755},
	})
	if err := os.WriteFile(archivePath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := VerifyToolsArchive(archivePath, "")
	if err != nil || !result.GenericExternal || len(result.Warnings) == 0 {
		t.Fatalf("generic external tools archive result = %#v, %v", result, err)
	}
	if _, err := UnpackTools(archivePath, t.TempDir()); err != nil {
		t.Fatalf("generic UnpackTools failed: %v", err)
	}
	prefix := filepath.Join(dir, "prefix")
	var stdout, stderr bytes.Buffer
	if err := DeployTools(context.Background(), archivePath, prefix, &stdout, &stderr); err != nil {
		t.Fatalf("generic DeployTools failed: %v", err)
	}
	if !strings.Contains(stderr.String(), "not Kod-signed") {
		t.Fatalf("generic deploy warning missing: %q", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(prefix, "bin", "generic-tool")); err != nil {
		t.Fatalf("generic install did not run: %v", err)
	}
}

func TestS10KodLookingArchiveMissingMetadataFailsClosed(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nexit 0\n"
	archivePath := filepath.Join(dir, "kod-tools-v0.4.0-linux-amd64.tar.xz")
	// Build a valid tar.xz with a Kod-looking root but no Kod metadata.
	root := filepath.Join(dir, "stage", "kod-tools-v0.4.0-linux-amd64")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "install.sh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("tar", "-cJf", archivePath, "-C", filepath.Join(dir, "stage"), "kod-tools-v0.4.0-linux-amd64").CombinedOutput(); err != nil {
		t.Fatalf("create Kod-looking archive: %v: %s", err, output)
	}
	if _, err := VerifyToolsArchive(archivePath, os.Getenv(supplychain.EnvTrustAnchorFile)); err == nil {
		t.Fatal("Kod-looking archive without metadata verified")
	}
	if _, err := UnpackTools(archivePath, t.TempDir()); err == nil {
		t.Fatal("Kod-looking archive without metadata unpacked")
	}
	// A truly unmarked archive (no Kod root prefix, manifest, sumfile, SBOM or
	// sidecars) is only warned about under the approved S02 compatibility policy.
	genericName := filepath.Join(dir, "renamed-tools.tar.xz")
	makeS10TarXzWithEntries(t, genericName, map[string]string{
		"my-tools/install.sh": "#!/bin/sh\nexit 0\n",
	})
	result, err := VerifyToolsArchive(genericName, "")
	if err != nil || !result.GenericExternal {
		t.Fatalf("unmarked generic archive policy changed: %#v, %v", result, err)
	}
}

func TestS10ZotMissingMetadataFailsClosed(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "stage", "kod-zot-v0.4.0-linux-amd64")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "install.sh"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(dir, "zot-missing.tar.xz")
	if output, err := exec.Command("tar", "-cJf", archivePath, "-C", filepath.Join(dir, "stage"), "kod-zot-v0.4.0-linux-amd64").CombinedOutput(); err != nil {
		t.Fatalf("create Zot fixture: %v: %s", err, output)
	}
	if _, err := VerifyZotArchive(archivePath, os.Getenv(supplychain.EnvTrustAnchorFile)); err == nil {
		t.Fatal("Zot archive without metadata verified")
	}
	if _, err := UnpackZot(archivePath, t.TempDir()); err == nil {
		t.Fatal("Zot archive without metadata unpacked")
	}
}

func TestS10VerifyToolArchiveAutoKinds(t *testing.T) {
	anchor := os.Getenv(supplychain.EnvTrustAnchorFile)
	toolsPath := makeS10ToolsArchive(t)
	result, err := VerifyToolArchiveAuto(toolsPath, anchor)
	if err != nil || !result.KodSigned || result.Kind != "tools" {
		t.Fatalf("auto tools result = %#v, %v", result, err)
	}
	zotPath := makeS10ZotArchive(t)
	result, err = VerifyToolArchiveAuto(zotPath, anchor)
	if err != nil || !result.KodSigned || result.Kind != "zot" {
		t.Fatalf("auto Zot result = %#v, %v", result, err)
	}
	dir := t.TempDir()
	generic := filepath.Join(dir, "generic-tools.tgz")
	if err := os.WriteFile(generic, makeTestTarGz(t, []testTarEntry{{name: "install.sh", content: "#!/bin/sh\nexit 0\n", mode: 0o755}}), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err = VerifyToolArchiveAuto(generic, "")
	if err != nil || !result.GenericExternal || len(result.Warnings) == 0 {
		t.Fatalf("auto generic result = %#v, %v", result, err)
	}
}

func TestS10LargeArchivePerformance(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping large archive performance test in short mode")
	}
	requireOpenSSL(t)
	_, lookPath, probe, self := makeTestToolsLocalFixtures(t, false)
	largePath := filepath.Join(t.TempDir(), "large-extra.bin")
	large, err := os.Create(largePath)
	if err != nil {
		t.Fatal(err)
	}
	const largeSize = 16 * 1024 * 1024
	if err := large.Truncate(largeSize); err != nil {
		large.Close()
		t.Fatal(err)
	}
	// Use random data so xz does not reduce the archive to almost nothing.
	chunk := make([]byte, 1024*1024)
	if _, err := large.Seek(0, 0); err != nil {
		large.Close()
		t.Fatal(err)
	}
	for written := 0; written < largeSize; written += len(chunk) {
		if _, err := rand.Read(chunk); err != nil {
			large.Close()
			t.Fatal(err)
		}
		if _, err := large.Write(chunk); err != nil {
			large.Close()
			t.Fatal(err)
		}
	}
	if err := large.Close(); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(t.TempDir(), "kod-tools-large.tar.xz")
	start := time.Now()
	if _, err := PackageTools(context.Background(), ToolsPackageOptions{
		OS: "linux", Arch: "amd64", Local: true, KodVersion: "v0.4.0", Output: outPath,
		Extras: []string{largePath}, LookPath: lookPath, ValidateBinary: allowTestToolsBinary,
		SelfExecutable: func() (string, error) { return self, nil }, VersionProbe: probe,
		Fetch: func(context.Context, string) ([]byte, error) { t.Fatal("unexpected network fetch"); return nil, nil },
	}); err != nil {
		t.Fatalf("PackageTools large failed: %v", err)
	}
	packageDuration := time.Since(start)
	info, err := os.Stat(outPath)
	if err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	if _, err := VerifyToolsArchive(outPath, os.Getenv(supplychain.EnvTrustAnchorFile)); err != nil {
		t.Fatalf("VerifyToolsArchive large failed: %v", err)
	}
	verifyDuration := time.Since(start)
	start = time.Now()
	if _, err := UnpackTools(outPath, t.TempDir()); err != nil {
		t.Fatalf("UnpackTools large failed: %v", err)
	}
	unpackDuration := time.Since(start)
	t.Logf("S10_PERF large archive bytes=%d package=%s verify=%s unpack=%s", info.Size(), packageDuration, verifyDuration, unpackDuration)
}

func TestS10KodGeneratedAlternateFormatsAndSHA256Sum(t *testing.T) {
	requireOpenSSL(t)
	anchor := os.Getenv(supplychain.EnvTrustAnchorFile)
	_, lookPath, probe, self := makeTestToolsLocalFixtures(t, false)
	for _, format := range []string{"tar.gz", "tgz"} {
		outPath := filepath.Join(t.TempDir(), "kod-tools-format."+format)
		if _, err := PackageTools(context.Background(), ToolsPackageOptions{
			OS: "linux", Arch: "amd64", Local: true, KodVersion: "v0.4.0", Format: format, Output: outPath,
			LookPath: lookPath, ValidateBinary: allowTestToolsBinary,
			SelfExecutable: func() (string, error) { return self, nil }, VersionProbe: probe,
			Fetch: func(context.Context, string) ([]byte, error) { t.Fatal("unexpected network fetch"); return nil, nil },
		}); err != nil {
			t.Fatalf("PackageTools(%s) failed: %v", format, err)
		}
		if _, err := VerifyToolsArchive(outPath, anchor); err != nil {
			t.Fatalf("VerifyToolsArchive(%s) failed: %v", format, err)
		}
		cmd := exec.Command("sha256sum", "-c", filepath.Base(outPath)+".sha256")
		cmd.Dir = filepath.Dir(outPath)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("sha256sum -c (%s) failed: %v: %s", format, err, output)
		}
	}
	_, zotLookPath := makeTestZotFixtures(t)
	for _, format := range []string{"tar.gz", "tgz"} {
		outPath := filepath.Join(t.TempDir(), "kod-zot-format."+format)
		if _, err := PackageZot(context.Background(), ZotPackageOptions{
			Local: true, KodVersion: "v0.4.0", Format: format, Output: outPath,
			LookPath: zotLookPath, ValidateBinary: allowTestToolsBinary,
			Fetch: func(context.Context, string) ([]byte, error) { t.Fatal("unexpected network fetch"); return nil, nil },
		}); err != nil {
			t.Fatalf("PackageZot(%s) failed: %v", format, err)
		}
		if _, err := VerifyZotArchive(outPath, anchor); err != nil {
			t.Fatalf("VerifyZotArchive(%s) failed: %v", format, err)
		}
	}
}

func makeS10TarXzWithEntries(t *testing.T, archivePath string, entries map[string]string) {
	t.Helper()
	stage := t.TempDir()
	for name, content := range entries {
		full := filepath.Join(stage, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(name, "install.sh") {
			mode = 0o755
		}
		if err := os.WriteFile(full, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("tar", "-cJf", archivePath, "-C", stage, ".")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create tar.xz fixture: %v: %s", err, output)
	}
}

func TestS10RootPrefixDetectionStrictUnderCustomFilename(t *testing.T) {
	dir := t.TempDir()
	toolsArchive := filepath.Join(dir, "custom.tar.xz")
	makeS10TarXzWithEntries(t, toolsArchive, map[string]string{
		"kod-tools-v0.4.0-linux-amd64/install.sh": "#!/bin/sh\nexit 0\n",
	})
	if result, err := VerifyToolsArchive(toolsArchive, ""); err == nil || result != nil {
		t.Fatalf("internally Kod-prefixed stripped tools archive treated as generic: %#v, %v", result, err)
	}
	if result, err := VerifyToolArchiveAuto(toolsArchive, ""); err == nil || result != nil {
		t.Fatalf("auto detection treated internally Kod-prefixed stripped tools archive as generic: %#v, %v", result, err)
	}
	zotArchive := filepath.Join(dir, "custom-zot.tar.xz")
	makeS10TarXzWithEntries(t, zotArchive, map[string]string{
		"kod-zot-v0.4.0-linux-amd64/install.sh": "#!/bin/sh\nexit 0\n",
	})
	if result, err := VerifyZotArchive(zotArchive, ""); err == nil || result != nil {
		t.Fatalf("internally Kod-prefixed stripped Zot archive accepted: %#v, %v", result, err)
	}
	mixedArchive := filepath.Join(dir, "mixed.tar.xz")
	makeS10TarXzWithEntries(t, mixedArchive, map[string]string{
		"kod-tools-v0.4.0-linux-amd64/install.sh": "#!/bin/sh\nexit 0\n",
		"other/file.txt": "other",
	})
	if _, err := supplychain.ScanToolArchiveMarkers(mixedArchive); err == nil || !strings.Contains(err.Error(), "multiple top-level directories") {
		t.Fatalf("mixed-root archive marker scan error = %v; expected rejection", err)
	}
	if _, err := VerifyToolsArchive(mixedArchive, ""); err == nil {
		t.Fatal("mixed-root archive verified")
	}
}

func TestS10KodRootWithExtraRootFileStillStrict(t *testing.T) {
	dir := t.TempDir()
	toolsArchive := filepath.Join(dir, "custom-with-rootfile.tar.xz")
	makeS10TarXzWithEntries(t, toolsArchive, map[string]string{
		"kod-tools-v0.4.0-linux-amd64/install.sh": "#!/bin/sh\nexit 0\n",
		".DS_Store": "metadata",
	})
	if result, err := VerifyToolsArchive(toolsArchive, ""); err == nil || result != nil {
		t.Fatalf("Kod root with extra root-level file treated as generic: %#v, %v", result, err)
	}
	if result, err := VerifyToolArchiveAuto(toolsArchive, ""); err == nil || result != nil {
		t.Fatalf("auto detection treated Kod root with extra root-level file as generic: %#v, %v", result, err)
	}
	zotArchive := filepath.Join(dir, "custom-zot-with-rootfile.tar.xz")
	makeS10TarXzWithEntries(t, zotArchive, map[string]string{
		"kod-zot-v0.4.0-linux-amd64/install.sh": "#!/bin/sh\nexit 0\n",
		"install.sh":                            "#!/bin/sh\nexit 0\n",
	})
	if result, err := VerifyZotArchive(zotArchive, ""); err == nil || result != nil {
		t.Fatalf("Kod Zot root with extra root-level file accepted: %#v, %v", result, err)
	}
}
