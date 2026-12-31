/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"encoding/binary"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"kod/types"

	"gopkg.in/yaml.v3"
)

type testTarEntry struct {
	name     string
	content  string
	mode     int64
	typeflag byte
	linkname string
}

func testToolsSHA(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func allowTestToolsBinary([]byte, string, string) error {
	return nil
}

func pinnedTestToolsVersion(_ context.Context, name string) (string, error) {
	return toolsKnownVersions[name], nil
}

func writeTestToolsFile(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func makeTestTarGz(t *testing.T, entries []testTarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		mode := entry.mode
		if mode == 0 {
			mode = 0o644
		}
		typeflag := entry.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     entry.name,
			Mode:     mode,
			Typeflag: typeflag,
			Linkname: entry.linkname,
			ModTime:  time.Unix(0, 0),
		}
		if typeflag == tar.TypeReg {
			hdr.Size = int64(len(entry.content))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(entry.content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeTestToolsArchiveBytes(t *testing.T, files map[string]string, modes map[string]int64) []byte {
	t.Helper()
	var names []string
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var entries []testTarEntry
	for _, name := range names {
		mode := modes[name]
		if mode == 0 {
			mode = 0o644
		}
		entries = append(entries, testTarEntry{name: name, content: files[name], mode: mode})
	}
	return makeTestTarGz(t, entries)
}

func makeTestToolsLocalFixtures(t *testing.T, includeKod bool) (map[string]string, func(string) (string, error), func(string, string) string, string) {
	t.Helper()
	dir := t.TempDir()
	paths := map[string]string{}
	for _, name := range []string{"skopeo", "helm", "helmfile", "kubectl", "oras"} {
		p := filepath.Join(dir, name)
		writeTestToolsFile(t, p, []byte("#!/bin/sh\necho "+name+"\n"), 0o755)
		paths[name] = p
	}
	if includeKod {
		p := filepath.Join(dir, "kod")
		writeTestToolsFile(t, p, []byte("#!/bin/sh\necho kod\n"), 0o755)
		paths["kod"] = p
	}
	self := filepath.Join(dir, "self-kod")
	writeTestToolsFile(t, self, []byte("#!/bin/sh\necho self-kod\n"), 0o755)
	lookPath := func(name string) (string, error) {
		if p, ok := paths[name]; ok {
			return p, nil
		}
		return "", os.ErrNotExist
	}
	probe := func(_ string, name string) string {
		return name + "-local-version"
	}
	return paths, lookPath, probe, self
}

func TestPackageToolsLocalModeAndLayout(t *testing.T) {
	_, lookPath, probe, self := makeTestToolsLocalFixtures(t, false)
	outDir := t.TempDir()
	outPath := filepath.Join(outDir, "kod-tools.tar.xz")
	result, err := PackageTools(context.Background(), ToolsPackageOptions{
		OS:             "linux",
		Arch:           "amd64",
		Local:          true,
		KodVersion:     "v0.4.0",
		Output:         outPath,
		LookPath:       lookPath,
		ValidateBinary: allowTestToolsBinary,
		SelfExecutable: func() (string, error) {
			return self, nil
		},
		VersionProbe: probe,
		Fetch: func(context.Context, string) ([]byte, error) {
			t.Fatal("local mode must not perform network downloads")
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("PackageTools local failed: %v", err)
	}
	if result.OutputPath != outPath || result.RootName != "kod-tools-v0.4.0-linux-amd64" {
		t.Fatalf("unexpected result: %#v", result)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("output archive missing: %v", err)
	}
	if format, err := DetectToolsArchive(outPath); err != nil || format != ToolsFormatTarXz {
		t.Fatalf("DetectToolsArchive = %q, %v; want tar.xz", format, err)
	}
	if result.Manifest.Format != types.KodToolsFormat || result.Manifest.FormatVersion != "1" {
		t.Fatalf("unexpected manifest format: %#v", result.Manifest)
	}
	if result.Manifest.Platform.OS != "linux" || result.Manifest.Platform.Arch != "amd64" {
		t.Fatalf("unexpected platform: %#v", result.Manifest.Platform)
	}
	if len(result.Manifest.Tools) != 6 {
		t.Fatalf("expected 6 required tools, got %d", len(result.Manifest.Tools))
	}
	byName := map[string]types.ToolsManifestTool{}
	for _, tool := range result.Manifest.Tools {
		byName[tool.Name] = tool
		if tool.Path != "bin/"+tool.Name || !tool.Required {
			t.Fatalf("unexpected tool entry: %#v", tool)
		}
		if tool.SHA256 == "" || tool.Licence == "" || len(tool.LicenceFiles) == 0 {
			t.Fatalf("tool metadata incomplete: %#v", tool)
		}
	}
	if byName["helmfile"].Licence != "MIT" || byName["helm"].Licence != "Apache-2.0" {
		t.Fatalf("unexpected licences: helm=%q helmfile=%q", byName["helm"].Licence, byName["helmfile"].Licence)
	}
	if !containsTestString(result.Manifest.Licences.Detected, "Apache-2.0") || !containsTestString(result.Manifest.Licences.Detected, "MIT") {
		t.Fatalf("expected detected licences Apache-2.0 and MIT, got %#v", result.Manifest.Licences.Detected)
	}
	if len(result.Manifest.Licences.Warnings) == 0 || !strings.Contains(result.Manifest.Licences.Warnings[0], "mixed licences") {
		t.Fatalf("expected mixed licence warning, got %#v", result.Manifest.Licences.Warnings)
	}
	if byName["skopeo"].Source != "local" {
		t.Fatalf("skopeo source = %q, want local", byName["skopeo"].Source)
	}
	if byName["helm"].Version != "helm-local-version" {
		t.Fatalf("helm version = %q", byName["helm"].Version)
	}
	if byName["kod"].Source != "self" && byName["kod"].Source != "local" {
		t.Fatalf("unexpected kod source %q", byName["kod"].Source)
	}

	unpackDir := t.TempDir()
	unpacked, err := UnpackTools(outPath, unpackDir)
	if err != nil {
		t.Fatalf("UnpackTools failed: %v", err)
	}
	if filepath.Base(unpacked) != result.RootName {
		t.Fatalf("unpacked root = %q", unpacked)
	}
	manifestData, err := os.ReadFile(filepath.Join(unpacked, toolsManifestName))
	if err != nil {
		t.Fatal(err)
	}
	var manifest types.ToolsManifest
	if err := yaml.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatalf("manifest YAML invalid: %v", err)
	}
	if manifest.Format != types.KodToolsFormat || len(manifest.Tools) != 6 {
		t.Fatalf("unexpected unpacked manifest: %#v", manifest)
	}
	installInfo, err := os.Stat(filepath.Join(unpacked, toolsInstallName))
	if err != nil || installInfo.Mode().Perm()&0o111 == 0 {
		t.Fatalf("install.sh missing or not executable: %v %v", installInfo, err)
	}
	if out, err := exec.Command("sh", "-n", filepath.Join(unpacked, toolsInstallName)).CombinedOutput(); err != nil {
		t.Fatalf("install.sh syntax check failed: %v %s", err, out)
	}
}

func TestPackageToolsDownloadModeAndChecksums(t *testing.T) {
	_, lookPath, _, self := makeTestToolsLocalFixtures(t, false)
	helmArchive := makeTestToolsArchiveBytes(t, map[string]string{
		"linux-amd64/helm":    "helm-binary",
		"linux-amd64/LICENSE": "Apache License\nVersion 2.0\n",
	}, map[string]int64{"linux-amd64/helm": 0o755})
	helmfileArchive := makeTestToolsArchiveBytes(t, map[string]string{
		"helmfile": "helmfile-binary",
		"LICENSE":  "MIT License\n",
	}, map[string]int64{"helmfile": 0o755})
	orasArchive := makeTestToolsArchiveBytes(t, map[string]string{
		"oras":    "oras-binary",
		"LICENSE": "Apache License\nVersion 2.0\n",
	}, map[string]int64{"oras": 0o755})
	kubectlBinary := []byte("kubectl-binary")
	kubectlLicence := []byte("Apache License\nVersion 2.0\n")

	helmURL := "https://get.helm.sh/helm-v3.22.2-linux-amd64.tar.gz"
	helmfileURL := "https://github.com/helmfile/helmfile/releases/download/v1.10.0/helmfile_1.10.0_linux_amd64.tar.gz"
	orasURL := "https://github.com/oras-project/oras/releases/download/v1.5.0/oras_1.5.0_linux_amd64.tar.gz"
	kubectlURL := "https://dl.k8s.io/release/v1.38.0/bin/linux/amd64/kubectl"
	fetchMap := map[string][]byte{
		helmURL:                helmArchive,
		helmURL + ".sha256sum": []byte(testToolsSHA(helmArchive) + "  helm-v3.22.2-linux-amd64.tar.gz\n"),
		helmfileURL:            helmfileArchive,
		"https://github.com/helmfile/helmfile/releases/download/v1.10.0/helmfile_1.10.0_checksums.txt": []byte(testToolsSHA(helmfileArchive) + "  helmfile_1.10.0_linux_amd64.tar.gz\n"),
		orasURL: orasArchive,
		"https://github.com/oras-project/oras/releases/download/v1.5.0/oras_1.5.0_checksums.txt": []byte(testToolsSHA(orasArchive) + "  oras_1.5.0_linux_amd64.tar.gz\n"),
		kubectlURL:             kubectlBinary,
		kubectlURL + ".sha256": []byte(testToolsSHA(kubectlBinary) + "\n"),
		"https://raw.githubusercontent.com/kubernetes/kubernetes/v1.38.0/LICENSE": kubectlLicence,
	}
	outPath := filepath.Join(t.TempDir(), "tools.tar.xz")
	result, err := PackageTools(context.Background(), ToolsPackageOptions{
		OS:             "linux",
		Arch:           "amd64",
		KodVersion:     "v0.4.0",
		Output:         outPath,
		LookPath:       lookPath,
		ResolveLatest:  pinnedTestToolsVersion,
		ValidateBinary: allowTestToolsBinary,
		SelfExecutable: func() (string, error) {
			return self, nil
		},
		VersionProbe: func(_ string, name string) string { return name + "-version" },
		Fetch: func(_ context.Context, url string) ([]byte, error) {
			data, ok := fetchMap[url]
			if !ok {
				return nil, os.ErrNotExist
			}
			return data, nil
		},
	})
	if err != nil {
		t.Fatalf("PackageTools download failed: %v", err)
	}
	for _, tool := range result.Manifest.Tools {
		switch tool.Name {
		case "helm", "helmfile", "kubectl", "oras":
			if tool.Source != "download" || !tool.ChecksumVerified || tool.SourceChecksum == "" || tool.SourceURL == "" {
				t.Fatalf("unexpected downloaded tool metadata: %#v", tool)
			}
		case "skopeo":
			if tool.Source != "local" || len(tool.Warnings) == 0 || !strings.Contains(tool.Warnings[0], "no upstream binary release assets") {
				t.Fatalf("unexpected skopeo metadata: %#v", tool)
			}
		}
	}
	if _, err := UnpackTools(outPath, t.TempDir()); err != nil {
		t.Fatalf("unpack downloaded package failed: %v", err)
	}

	badFetch := func(_ context.Context, url string) ([]byte, error) {
		if url == helmURL+".sha256sum" {
			return []byte(strings.Repeat("0", 64) + "  helm-v3.22.2-linux-amd64.tar.gz\n"), nil
		}
		if data, ok := fetchMap[url]; ok {
			return data, nil
		}
		return nil, os.ErrNotExist
	}
	_, err = PackageTools(context.Background(), ToolsPackageOptions{
		OS: "linux", Arch: "amd64", Output: filepath.Join(t.TempDir(), "bad.tar.gz"),
		LookPath: lookPath, SelfExecutable: func() (string, error) { return self, nil },
		ResolveLatest: pinnedTestToolsVersion, ValidateBinary: allowTestToolsBinary,
		Fetch: badFetch,
	})
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}
}

func TestPackageToolsExtrasAndValidation(t *testing.T) {
	_, lookPath, probe, self := makeTestToolsLocalFixtures(t, false)
	extraDir := t.TempDir()
	extraPath := filepath.Join(extraDir, "mytool")
	writeTestToolsFile(t, extraPath, []byte("mytool-binary"), 0o755)
	writeTestToolsFile(t, extraPath+".LICENSE", []byte("MIT License\nPermission is hereby granted, free of charge\n"), 0o644)
	unknownPath := filepath.Join(extraDir, "unknown-extra")
	writeTestToolsFile(t, unknownPath, []byte("unknown-binary"), 0o755)
	outPath := filepath.Join(t.TempDir(), "tools.tar.xz")
	result, err := PackageTools(context.Background(), ToolsPackageOptions{
		OS: "linux", Arch: "amd64", Local: true, KodVersion: "v0.4.0",
		Extras: []string{extraPath, unknownPath}, Output: outPath,
		LookPath: lookPath, SelfExecutable: func() (string, error) { return self, nil }, VersionProbe: probe,
		ValidateBinary: allowTestToolsBinary,
	})
	if err != nil {
		t.Fatalf("PackageTools with extras failed: %v", err)
	}
	byName := map[string]types.ToolsManifestTool{}
	for _, tool := range result.Manifest.Tools {
		byName[tool.Name] = tool
	}
	mytool := byName["mytool"]
	if mytool.Source != "extras" || mytool.Required || mytool.Licence != "MIT" || len(mytool.LicenceFiles) == 0 {
		t.Fatalf("unexpected extra metadata: %#v", mytool)
	}
	unknown := byName["unknown-extra"]
	if unknown.Licence != "Unknown" || len(unknown.Warnings) == 0 {
		t.Fatalf("expected unknown extra warning: %#v", unknown)
	}
	if !containsTestString(result.Manifest.Licences.Warnings, "one or more tools have unknown licences: unknown-extra") {
		t.Fatalf("expected unknown licence warning, got %#v", result.Manifest.Licences.Warnings)
	}

	_, err = PackageTools(context.Background(), ToolsPackageOptions{
		OS: "linux", Arch: "amd64", Local: true, Extras: []string{"https://example.test/tool"},
		Output:   filepath.Join(t.TempDir(), "remote.tar.gz"),
		LookPath: lookPath, SelfExecutable: func() (string, error) { return self, nil }, VersionProbe: probe,
		ValidateBinary: allowTestToolsBinary,
	})
	if err == nil || !strings.Contains(err.Error(), "remote URLs are not supported") {
		t.Fatalf("expected remote extra rejection, got %v", err)
	}

	dupPath := filepath.Join(extraDir, "helm")
	writeTestToolsFile(t, dupPath, []byte("duplicate"), 0o755)
	_, err = PackageTools(context.Background(), ToolsPackageOptions{
		OS: "linux", Arch: "amd64", Local: true, Extras: []string{dupPath},
		Output:   filepath.Join(t.TempDir(), "dup.tar.gz"),
		LookPath: lookPath, SelfExecutable: func() (string, error) { return self, nil }, VersionProbe: probe,
		ValidateBinary: allowTestToolsBinary,
	})
	if err == nil || !strings.Contains(err.Error(), "duplicates an existing tool") {
		t.Fatalf("expected duplicate extra rejection, got %v", err)
	}

	_, err = PackageTools(context.Background(), ToolsPackageOptions{OS: "windows", Arch: "amd64", Output: filepath.Join(t.TempDir(), "bad.tar.gz")})
	if err == nil || !strings.Contains(err.Error(), "unsupported tools platform") {
		t.Fatalf("expected unsupported platform error, got %v", err)
	}
	_, err = PackageTools(context.Background(), ToolsPackageOptions{OS: "linux", Arch: "amd64", Format: "rar", Output: filepath.Join(t.TempDir(), "bad.tar.gz")})
	if err == nil || !strings.Contains(err.Error(), "unsupported tools archive format") {
		t.Fatalf("expected unsupported format error, got %v", err)
	}
}

func TestPackageToolsFormatsRoundTrip(t *testing.T) {
	_, lookPath, probe, self := makeTestToolsLocalFixtures(t, false)
	formats := []string{ToolsFormatTarGz, ToolsFormatTgz, ToolsFormatTarXz, ToolsFormatZip}
	for _, format := range formats {
		t.Run(format, func(t *testing.T) {
			outPath := filepath.Join(t.TempDir(), "tools."+format)
			result, err := PackageTools(context.Background(), ToolsPackageOptions{
				OS: "linux", Arch: "amd64", Local: true, KodVersion: "v0.4.0", Format: format, Output: outPath,
				LookPath: lookPath, SelfExecutable: func() (string, error) { return self, nil }, VersionProbe: probe,
				ValidateBinary: allowTestToolsBinary,
			})
			if err != nil {
				t.Fatalf("PackageTools(%s) failed: %v", format, err)
			}
			detected, err := DetectToolsArchive(outPath)
			if err != nil {
				t.Fatalf("DetectToolsArchive(%s) failed: %v", format, err)
			}
			if format == ToolsFormatTgz && detected != ToolsFormatTarGz {
				t.Fatalf("tgz detected as %q, want tar.gz", detected)
			}
			if format != ToolsFormatTgz && detected != format {
				t.Fatalf("detected %q, want %q", detected, format)
			}
			unpacked, err := UnpackTools(outPath, t.TempDir())
			if err != nil {
				t.Fatalf("UnpackTools(%s) failed: %v", format, err)
			}
			if filepath.Base(unpacked) != result.RootName {
				t.Fatalf("unpacked root = %q", unpacked)
			}
			if _, err := os.Stat(filepath.Join(unpacked, toolsBinDir, "helm")); err != nil {
				t.Fatalf("helm missing after unpack: %v", err)
			}
		})
	}
}

func TestPackageToolsDefaultOutputNameAndFormat(t *testing.T) {
	if format, err := NormalizeToolsFormat(""); err != nil || format != ToolsFormatTarXz {
		t.Fatalf("default format = %q, %v; want tar.xz", format, err)
	}
	_, lookPath, probe, self := makeTestToolsLocalFixtures(t, false)
	t.Chdir(t.TempDir())
	result, err := PackageTools(context.Background(), ToolsPackageOptions{
		OS: "linux", Arch: "amd64", Local: true, KodVersion: "v0.4.0",
		LookPath: lookPath, SelfExecutable: func() (string, error) { return self, nil }, VersionProbe: probe,
		ValidateBinary: allowTestToolsBinary,
	})
	if err != nil {
		t.Fatalf("PackageTools default output failed: %v", err)
	}
	if filepath.Base(result.OutputPath) != "kod-tools-v0.4.0-linux-amd64.tar.xz" {
		t.Fatalf("default output = %q", result.OutputPath)
	}
	if format, err := DetectToolsArchive(result.OutputPath); err != nil || format != ToolsFormatTarXz {
		t.Fatalf("default output format = %q, %v; want tar.xz", format, err)
	}
}

func TestToolsArchiveSafetyRejections(t *testing.T) {
	root := "kod-tools-v0.4.0-linux-amd64/"
	base := []testTarEntry{{name: root, mode: 0o755, typeflag: tar.TypeDir}}
	cases := map[string][]testTarEntry{
		"traversal":   append(base, testTarEntry{name: root + "../evil", content: "x"}),
		"absolute":    append(base, testTarEntry{name: "/tmp/evil", content: "x"}),
		"symlink":     append(base, testTarEntry{name: root + "bin/link", mode: 0o777, typeflag: tar.TypeSymlink, linkname: "/etc/passwd"}),
		"hardlink":    append(base, testTarEntry{name: root + "bin/link", mode: 0o777, typeflag: tar.TypeLink, linkname: "bin/helm"}),
		"duplicate":   append(base, testTarEntry{name: root + "bin/helm", content: "a"}, testTarEntry{name: root + "bin/helm", content: "b"}),
		"worldwrite":  append(base, testTarEntry{name: root + "bin/helm", content: "a", mode: 0o666}),
		"setuid":      append(base, testTarEntry{name: root + "bin/helm", content: "a", mode: 0o4755}),
		"sticky":      append(base, testTarEntry{name: root + "bin/helm", content: "a", mode: 0o1755}),
		"char-device": append(base, testTarEntry{name: root + "bin/dev", mode: 0o600, typeflag: tar.TypeChar}),
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), "bad.tar.gz")
			if err := os.WriteFile(archivePath, makeTestTarGz(t, entries), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := UnpackTools(archivePath, t.TempDir()); err == nil {
				t.Fatalf("expected UnpackTools to reject %s", name)
			}
			if err := DeployTools(context.Background(), archivePath, t.TempDir(), &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
				t.Fatalf("expected DeployTools to reject %s", name)
			}
		})
	}

	t.Run("zip-traversal", func(t *testing.T) {
		archivePath := filepath.Join(t.TempDir(), "bad.zip")
		f, err := os.Create(archivePath)
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		w, err := zw.Create("../evil")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := UnpackTools(archivePath, t.TempDir()); err == nil {
			t.Fatal("expected zip traversal to be rejected")
		}
	})
}

func TestToolsManifestValidationAndTamperDetection(t *testing.T) {
	_, lookPath, probe, self := makeTestToolsLocalFixtures(t, false)
	archivePath := filepath.Join(t.TempDir(), "tools.tar.xz")
	if _, err := PackageTools(context.Background(), ToolsPackageOptions{
		OS: "linux", Arch: "amd64", Local: true, KodVersion: "v0.4.0", Output: archivePath,
		LookPath: lookPath, SelfExecutable: func() (string, error) { return self, nil }, VersionProbe: probe,
		ValidateBinary: allowTestToolsBinary,
	}); err != nil {
		t.Fatal(err)
	}
	unpacked, err := UnpackTools(archivePath, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validateToolsRoot(unpacked); err != nil {
		t.Fatalf("valid unpacked root rejected: %v", err)
	}
	writeTestToolsFile(t, filepath.Join(unpacked, toolsBinDir, "helm"), []byte("tampered"), 0o755)
	if _, err := validateToolsRoot(unpacked); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected tamper detection, got %v", err)
	}

	root2 := filepath.Join(t.TempDir(), "kod-tools-v0.4.0-linux-amd64")
	writeTestToolsFile(t, filepath.Join(root2, toolsInstallName), []byte("#!/bin/sh\n"), 0o644)
	writeTestToolsFile(t, filepath.Join(root2, toolsManifestName), []byte("format: kod-tools\nformatVersion: \"1\"\nplatform:\n  os: linux\n  arch: amd64\ntools:\n  - name: helm\n    path: bin/helm\n    sha256: abc\n"), 0o644)
	if _, err := validateToolsRoot(root2); err == nil || !strings.Contains(err.Error(), "regular executable") {
		t.Fatalf("expected non-executable install.sh rejection, got %v", err)
	}
}

func TestGenericToolsArchiveWithRootInstallScript(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("generic install.sh execution test requires a Linux host")
	}
	script := "#!/bin/sh\nset -eu\nPREFIX=\"${PREFIX:-/usr/local}\"\nif [ \"$#\" -gt 0 ] && [ \"$1\" = \"--prefix\" ]; then PREFIX=\"$2\"; fi\nmkdir -p \"$PREFIX/bin\"\nprintf 'generic-tool\\n' > \"$PREFIX/bin/generic-tool\"\nchmod 0755 \"$PREFIX/bin/generic-tool\"\n"
	archivePath := filepath.Join(t.TempDir(), "my-tools.tgz")
	entries := []testTarEntry{
		{name: "install.sh", content: script, mode: 0o755},
		{name: "bin/generic-tool", content: "binary", mode: 0o755},
	}
	if err := os.WriteFile(archivePath, makeTestTarGz(t, entries), 0o644); err != nil {
		t.Fatal(err)
	}
	unpackDir := t.TempDir()
	unpacked, err := UnpackTools(archivePath, unpackDir)
	if err != nil {
		t.Fatalf("generic UnpackTools failed: %v", err)
	}
	if filepath.Base(unpacked) != "my-tools" {
		t.Fatalf("generic unpacked root = %q, want my-tools", unpacked)
	}
	if _, err := os.Stat(filepath.Join(unpacked, "install.sh")); err != nil {
		t.Fatalf("generic install.sh missing: %v", err)
	}
	prefix := t.TempDir()
	if err := DeployTools(context.Background(), archivePath, prefix, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("generic DeployTools failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(prefix, "bin", "generic-tool"))
	if err != nil || strings.TrimSpace(string(data)) != "generic-tool" {
		t.Fatalf("generic install output unexpected: %q %v", data, err)
	}

	noInstallPath := filepath.Join(t.TempDir(), "missing.tgz")
	if err := os.WriteFile(noInstallPath, makeTestTarGz(t, []testTarEntry{{name: "bin/tool", content: "x", mode: 0o755}}), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := UnpackTools(noInstallPath, t.TempDir()); err == nil || !strings.Contains(err.Error(), "install.sh") {
		t.Fatalf("expected missing install.sh rejection, got %v", err)
	}
}

func TestDeployToolsInstallScript(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("install.sh execution test requires a linux-amd64 host")
	}
	_, lookPath, probe, self := makeTestToolsLocalFixtures(t, false)
	archivePath := filepath.Join(t.TempDir(), "tools.tar.xz")
	if _, err := PackageTools(context.Background(), ToolsPackageOptions{
		OS: "linux", Arch: "amd64", Local: true, KodVersion: "v0.4.0", Output: archivePath,
		LookPath: lookPath, SelfExecutable: func() (string, error) { return self, nil }, VersionProbe: probe,
		ValidateBinary: allowTestToolsBinary,
	}); err != nil {
		t.Fatal(err)
	}
	prefix := t.TempDir()
	var stdout, stderr bytes.Buffer
	if err := DeployTools(context.Background(), archivePath, prefix, &stdout, &stderr); err != nil {
		t.Fatalf("DeployTools failed: %v (%s)", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Installed kod tools into "+prefix) {
		t.Fatalf("unexpected install output: %s", stdout.String())
	}
	for _, name := range []string{"helm", "helmfile", "kubectl", "oras", "skopeo", "kod"} {
		info, err := os.Stat(filepath.Join(prefix, "bin", name))
		if err != nil {
			t.Fatalf("installed binary %s missing: %v", name, err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Fatalf("installed binary %s is not executable", name)
		}
		licenceInfo, err := os.Stat(filepath.Join(prefix, "share", "doc", "kod-tools", name, "LICENSE"))
		if err != nil {
			t.Fatalf("installed licence for %s missing: %v", name, err)
		}
		if licenceInfo.Size() == 0 {
			t.Fatalf("installed licence for %s is empty", name)
		}
	}

	unpacked, err := UnpackTools(archivePath, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(unpacked, toolsInstallName)
	if out, err := exec.Command(script, "--bogus").CombinedOutput(); err == nil {
		t.Fatalf("expected unknown argument failure, got %s", out)
	}
	envPrefix := t.TempDir()
	cmd := exec.Command(script)
	cmd.Env = append(os.Environ(), "PREFIX="+envPrefix)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("install.sh with PREFIX env failed: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(envPrefix, "bin", "helm")); err != nil {
		t.Fatalf("PREFIX env install missing helm: %v", err)
	}
}

func TestParseToolsChecksum(t *testing.T) {
	hash := strings.Repeat("a", 64)
	cases := []struct {
		name string
		data string
		want string
	}{
		{"bare", hash + "\n", hash},
		{"double-space", hash + "  asset.tar.gz\n", hash},
		{"binary-star", hash + " *asset.tar.gz\n", hash},
		{"multiple", strings.Repeat("b", 64) + "  other.tar.gz\n" + hash + "  asset.tar.gz\n", hash},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseToolsChecksum([]byte(tc.data), "asset.tar.gz")
			if err != nil || got != tc.want {
				t.Fatalf("parseToolsChecksum = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
	if _, err := parseToolsChecksum([]byte("not-a-hash  asset.tar.gz\n"), "asset.tar.gz"); err == nil {
		t.Fatal("expected malformed checksum to fail")
	}
}

func minimalTestELF(machine uint16) []byte {
	header := make([]byte, 64)
	copy(header, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0})
	binary.LittleEndian.PutUint16(header[16:], 2)
	binary.LittleEndian.PutUint16(header[18:], machine)
	binary.LittleEndian.PutUint32(header[20:], 1)
	binary.LittleEndian.PutUint16(header[52:], 64)
	return header
}

func minimalTestMachO(cpu uint32) []byte {
	header := make([]byte, 32)
	binary.LittleEndian.PutUint32(header[0:], 0xfeedfacf)
	binary.LittleEndian.PutUint32(header[4:], cpu)
	binary.LittleEndian.PutUint32(header[12:], 2)
	return header
}

func TestValidateToolsBinaryPlatform(t *testing.T) {
	elfAMD64 := minimalTestELF(uint16(elf.EM_X86_64))
	elfARM64 := minimalTestELF(uint16(elf.EM_AARCH64))
	if err := validateToolsBinaryPlatform(elfAMD64, "linux", "amd64"); err != nil {
		t.Fatalf("linux-amd64 ELF rejected: %v", err)
	}
	if err := validateToolsBinaryPlatform(elfARM64, "linux", "arm64"); err != nil {
		t.Fatalf("linux-arm64 ELF rejected: %v", err)
	}
	if err := validateToolsBinaryPlatform(elfAMD64, "linux", "arm64"); err == nil {
		t.Fatal("expected amd64 ELF to be rejected for arm64")
	}
	if err := validateToolsBinaryPlatform(elfAMD64, "darwin", "arm64"); err == nil {
		t.Fatal("expected ELF to be rejected for darwin")
	}
	machoARM64 := minimalTestMachO(uint32(macho.CpuArm64))
	if err := validateToolsBinaryPlatform(machoARM64, "darwin", "arm64"); err != nil {
		t.Fatalf("darwin-arm64 Mach-O rejected: %v", err)
	}
	if err := validateToolsBinaryPlatform(machoARM64, "linux", "arm64"); err == nil {
		t.Fatal("expected Mach-O to be rejected for linux")
	}
	if err := validateToolsBinaryPlatform([]byte("#!/bin/sh\n"), "linux", "amd64"); err == nil {
		t.Fatal("expected unrecognised executable format to be rejected")
	}
}

func TestResolveLatestToolsVersionParsing(t *testing.T) {
	helmFeed := []byte(`<feed><entry><title>Helm v4.3.3</title></entry><entry><title>Helm v3.22.2</title></entry><entry><title>Helm v3.22.1</title></entry></feed>`)
	got, err := parseToolsAtomVersion(helmFeed, "Helm ", "v3.")
	if err != nil || got != "v3.22.2" {
		t.Fatalf("helm atom version = %q, %v; want v3.22.2", got, err)
	}
	helmfileFeed := []byte(`<feed><entry><title>v1.11.0-rc.1</title></entry><entry><title>v1.10.0</title></entry></feed>`)
	got, err = parseToolsAtomVersion(helmfileFeed, "", "")
	if err != nil || got != "v1.10.0" {
		t.Fatalf("helmfile atom version = %q, %v; want v1.10.0", got, err)
	}
	fetch := func(_ context.Context, url string) ([]byte, error) {
		switch url {
		case "https://dl.k8s.io/release/stable.txt":
			return []byte("v1.38.0\n"), nil
		case "https://github.com/oras-project/oras/releases.atom":
			return []byte(`<feed><entry><title>v1.5.0</title></entry></feed>`), nil
		case "https://github.com/helmfile/helmfile/releases.atom":
			return helmfileFeed, nil
		case "https://github.com/helm/helm/releases.atom":
			return helmFeed, nil
		default:
			return nil, os.ErrNotExist
		}
	}
	for name, want := range map[string]string{"helm": "v3.22.2", "helmfile": "v1.10.0", "oras": "v1.5.0", "kubectl": "v1.38.0"} {
		got, err := defaultResolveLatestToolsVersion(context.Background(), name, fetch)
		if err != nil || got != want {
			t.Fatalf("latest %s = %q, %v; want %q", name, got, err, want)
		}
	}
}

func TestPackageToolsRejectsWrongArchitectureLocalBinary(t *testing.T) {
	_, lookPath, probe, self := makeTestToolsLocalFixtures(t, false)
	_, err := PackageTools(context.Background(), ToolsPackageOptions{
		OS: "linux", Arch: "amd64", Local: true, KodVersion: "v0.4.0",
		Output:   filepath.Join(t.TempDir(), "bad.tar.xz"),
		LookPath: lookPath, SelfExecutable: func() (string, error) { return self, nil }, VersionProbe: probe,
	})
	if err == nil || !strings.Contains(err.Error(), "not a valid linux-amd64 binary") {
		t.Fatalf("expected local architecture validation error, got %v", err)
	}
}

func containsTestString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
