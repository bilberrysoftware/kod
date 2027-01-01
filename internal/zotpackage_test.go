/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeTestZotFixtures(t *testing.T) (string, func(string) (string, error)) {
	t.Helper()
	requireOpenSSL(t)
	dir := t.TempDir()
	zot := filepath.Join(dir, "zot")
	zli := filepath.Join(dir, "zli")
	writeTestToolsFile(t, zot, []byte("#!/bin/sh\necho v2.1.24\n"), 0o755)
	writeTestToolsFile(t, zli, []byte("#!/bin/sh\necho v2.1.24\n"), 0o755)
	lookPath := func(name string) (string, error) {
		switch name {
		case "zot":
			return zot, nil
		case "zli":
			return zli, nil
		default:
			return "", os.ErrNotExist
		}
	}
	return dir, lookPath
}

func TestPackageZotLocalModeAndLayout(t *testing.T) {
	requireOpenSSL(t)
	_, lookPath := makeTestZotFixtures(t)
	outPath := filepath.Join(t.TempDir(), "kod-zot.tar.xz")
	result, err := PackageZot(context.Background(), ZotPackageOptions{
		Local:          true,
		KodVersion:     "v0.4.0",
		Output:         outPath,
		LookPath:       lookPath,
		ValidateBinary: allowTestToolsBinary,
		Fetch: func(context.Context, string) ([]byte, error) {
			t.Fatal("local mode must not perform network downloads")
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("PackageZot local failed: %v", err)
	}
	if result.RootName != "kod-zot-v0.4.0-linux-amd64" {
		t.Fatalf("unexpected root name %q", result.RootName)
	}
	if result.Manifest.Format != "kod-zot" || result.Manifest.FormatVersion != "1" {
		t.Fatalf("unexpected manifest header: %#v", result.Manifest)
	}
	if result.Manifest.Platform.OS != "linux" || result.Manifest.Platform.Arch != "amd64" {
		t.Fatalf("unexpected platform: %#v", result.Manifest.Platform)
	}
	if result.Manifest.Zot.Version != ZotPinnedVersion {
		t.Fatalf("Zot version = %q", result.Manifest.Zot.Version)
	}
	if result.Manifest.Zot.Server.Source != "local" || result.Manifest.Zot.CLI.Source != "local" {
		t.Fatalf("expected local sources: %#v", result.Manifest.Zot)
	}
	if result.Manifest.Zot.Server.ChecksumVerified || result.Manifest.Zot.CLI.ChecksumVerified {
		t.Fatal("local binaries must record checksumVerified=false")
	}
	if format, err := DetectToolsArchive(outPath); err != nil || format != ToolsFormatTarXz {
		t.Fatalf("DetectToolsArchive = %q, %v; want tar.xz", format, err)
	}
	unpacked, err := UnpackZot(outPath, t.TempDir())
	if err != nil {
		t.Fatalf("UnpackZot failed: %v", err)
	}
	if _, err := validateZotRoot(unpacked); err != nil {
		t.Fatalf("validateZotRoot failed: %v", err)
	}
	installData, err := os.ReadFile(filepath.Join(unpacked, "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(installData), "ZOT_VERSION='v2.1.24'") {
		t.Fatal("install.sh does not record the pinned Zot version")
	}
	if !strings.Contains(string(installData), "--ci") {
		t.Fatal("generated Zot install.sh does not accept --ci")
	}
	if out, err := exec.Command("sh", "-n", filepath.Join(unpacked, "install.sh")).CombinedOutput(); err != nil {
		t.Fatalf("install.sh syntax check failed: %v %s", err, out)
	}
	templateData, err := os.ReadFile(filepath.Join(unpacked, "config", "zot-config.json.template"))
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"@ZOT_DATA_DIR@", "@ZOT_LISTEN@", "@ZOT_PORT@", "@ZOT_TLS_CERT@", "@ZOT_TLS_KEY@", "@ZOT_AUTH_BLOCK@"} {
		if !strings.Contains(string(templateData), token) {
			t.Fatalf("config template missing token %s", token)
		}
	}
	entries, err := os.ReadDir(filepath.Join(unpacked, "bin"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("unexpected bin entries: %v %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(unpacked, "licences", "zot", "LICENSE")); err != nil {
		t.Fatalf("missing Zot licence: %v", err)
	}
}

func TestPackageZotDownloadModeAndChecksums(t *testing.T) {
	requireOpenSSL(t)
	serverURL, cliURL, checksumsURL, licenceURL := zotAssetURLs()
	server := []byte("zot-binary")
	cli := []byte("zli-binary")
	checksums := []byte(testToolsSHA(server) + " *zot-linux-amd64\n" + testToolsSHA(cli) + " *zli-linux-amd64\n")
	licence := []byte("Apache License\nVersion 2.0\n")
	fetchMap := map[string][]byte{
		serverURL:    server,
		cliURL:       cli,
		checksumsURL: checksums,
		licenceURL:   licence,
	}
	outPath := filepath.Join(t.TempDir(), "kod-zot.tar.xz")
	result, err := PackageZot(context.Background(), ZotPackageOptions{
		KodVersion:     "v0.4.0",
		Output:         outPath,
		ValidateBinary: allowTestToolsBinary,
		Fetch: func(_ context.Context, url string) ([]byte, error) {
			data, ok := fetchMap[url]
			if !ok {
				return nil, os.ErrNotExist
			}
			return data, nil
		},
	})
	if err != nil {
		t.Fatalf("PackageZot download failed: %v", err)
	}
	for label, binary := range map[string]struct {
		Source           string
		ChecksumVerified bool
		SourceChecksum   string
		SourceURL        string
	}{
		"server": {result.Manifest.Zot.Server.Source, result.Manifest.Zot.Server.ChecksumVerified, result.Manifest.Zot.Server.SourceChecksum, result.Manifest.Zot.Server.SourceURL},
		"cli":    {result.Manifest.Zot.CLI.Source, result.Manifest.Zot.CLI.ChecksumVerified, result.Manifest.Zot.CLI.SourceChecksum, result.Manifest.Zot.CLI.SourceURL},
	} {
		if binary.Source != "download" || !binary.ChecksumVerified || binary.SourceChecksum == "" || binary.SourceURL == "" {
			t.Fatalf("unexpected downloaded Zot %s metadata: %#v", label, binary)
		}
	}
	if _, err := UnpackZot(outPath, t.TempDir()); err != nil {
		t.Fatalf("UnpackZot download failed: %v", err)
	}

	badFetch := func(_ context.Context, url string) ([]byte, error) {
		if url == checksumsURL {
			return []byte(strings.Repeat("0", 64) + " *zot-linux-amd64\n" + testToolsSHA(cli) + " *zli-linux-amd64\n"), nil
		}
		if data, ok := fetchMap[url]; ok {
			return data, nil
		}
		return nil, os.ErrNotExist
	}
	_, err = PackageZot(context.Background(), ZotPackageOptions{
		Output:         filepath.Join(t.TempDir(), "bad.tar.xz"),
		ValidateBinary: allowTestToolsBinary,
		Fetch:          badFetch,
	})
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}
}

func TestPackageZotExplicitLocalPathsAndRejectedFormats(t *testing.T) {
	requireOpenSSL(t)
	dir, _ := makeTestZotFixtures(t)
	zot := filepath.Join(dir, "zot")
	zli := filepath.Join(dir, "zli")
	outPath := filepath.Join(t.TempDir(), "kod-zot.tar.xz")
	result, err := PackageZot(context.Background(), ZotPackageOptions{
		ZotPath:        zot,
		ZliPath:        zli,
		KodVersion:     "v0.4.0",
		Output:         outPath,
		ValidateBinary: allowTestToolsBinary,
		Fetch: func(context.Context, string) ([]byte, error) {
			t.Fatal("explicit local paths must not perform downloads")
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("PackageZot explicit paths failed: %v", err)
	}
	if result.Manifest.Zot.Server.Source != "local" || result.Manifest.Zot.CLI.Source != "local" {
		t.Fatalf("unexpected sources: %#v", result.Manifest.Zot)
	}
	if _, err := PackageZot(context.Background(), ZotPackageOptions{
		Local: true, Format: "zip", Output: filepath.Join(t.TempDir(), "bad.zip"), LookPath: func(string) (string, error) { return zot, nil }, ValidateBinary: allowTestToolsBinary,
	}); err == nil || !strings.Contains(err.Error(), "unsupported tools archive format") {
		t.Fatalf("expected zip rejection, got %v", err)
	}
}

func TestZotArchiveSafetyRejections(t *testing.T) {
	root := "kod-zot-v0.4.0-linux-amd64/"
	base := []testTarEntry{{name: root, mode: 0o755, typeflag: 0x35}}
	cases := map[string][]testTarEntry{
		"traversal":  append(base, testTarEntry{name: root + "../evil", content: "x"}),
		"symlink":    append(base, testTarEntry{name: root + "bin/link", mode: 0o777, typeflag: 0x32, linkname: "/etc/passwd"}),
		"worldwrite": append(base, testTarEntry{name: root + "bin/zot", content: "x", mode: 0o666}),
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), "bad.tar.gz")
			if err := os.WriteFile(archivePath, makeTestTarGz(t, entries), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := UnpackZot(archivePath, t.TempDir()); err == nil {
				t.Fatalf("expected UnpackZot to reject %s", name)
			}
			if err := DeployZot(context.Background(), archivePath, ZotDeployOptions{}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
				t.Fatalf("expected DeployZot to reject %s", name)
			}
		})
	}
}

func TestZotManifestTamperAndSecretRejection(t *testing.T) {
	requireOpenSSL(t)
	_, lookPath := makeTestZotFixtures(t)
	outPath := filepath.Join(t.TempDir(), "kod-zot.tar.xz")
	if _, err := PackageZot(context.Background(), ZotPackageOptions{
		Local: true, KodVersion: "v0.4.0", Output: outPath, LookPath: lookPath, ValidateBinary: allowTestToolsBinary,
	}); err != nil {
		t.Fatal(err)
	}
	unpacked, err := UnpackZot(outPath, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeTestToolsFile(t, filepath.Join(unpacked, "bin", "zot"), []byte("tampered"), 0o755)
	if _, err := validateZotRoot(unpacked); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected tamper detection, got %v", err)
	}
	unpacked2, err := UnpackZot(outPath, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeTestToolsFile(t, filepath.Join(unpacked2, "server.key"), []byte("secret"), 0o600)
	if _, err := validateZotRoot(unpacked2); err == nil || !strings.Contains(err.Error(), "certificate, key or credential") {
		t.Fatalf("expected secret rejection, got %v", err)
	}
}

func TestZotInstallScriptCertificateLifecycle(t *testing.T) {
	requireOpenSSL(t)
	if _, err := exec.LookPath("fakeroot"); err != nil {
		t.Skip("fakeroot is not available; skipping hermetic installer lifecycle test")
	}
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("openssl is not available")
	}
	_, lookPath := makeTestZotFixtures(t)
	archivePath := filepath.Join(t.TempDir(), "kod-zot.tar.xz")
	if _, err := PackageZot(context.Background(), ZotPackageOptions{
		Local: true, KodVersion: "v0.4.0", Output: archivePath, LookPath: lookPath, ValidateBinary: allowTestToolsBinary,
	}); err != nil {
		t.Fatal(err)
	}
	unpacked, err := UnpackZot(archivePath, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(unpacked, "install.sh")
	rootDir := t.TempDir()
	fakeBin := filepath.Join(rootDir, "fakebin")
	if err := os.MkdirAll(fakeBin, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeInstallerCommand(t, fakeBin, "id", "#!/bin/sh\nif [ \"${1:-}\" = \"-u\" ] && [ \"${2:-}\" = \"zot\" ]; then echo 999; else echo 0; fi\n")
	writeFakeInstallerCommand(t, fakeBin, "getent", "#!/bin/sh\ncase \"${1:-} ${2:-}\" in \"group zot\"|\"passwd zot\") exit 0;; *) exit 1;; esac\n")
	writeFakeInstallerCommand(t, fakeBin, "chown", "#!/bin/sh\nexit 0\n")
	writeFakeInstallerCommand(t, fakeBin, "groupadd", "#!/bin/sh\nexit 0\n")
	writeFakeInstallerCommand(t, fakeBin, "useradd", "#!/bin/sh\nexit 0\n")
	writeFakeInstallerCommand(t, fakeBin, "userdel", "#!/bin/sh\nexit 0\n")
	writeFakeInstallerCommand(t, fakeBin, "groupdel", "#!/bin/sh\nexit 0\n")
	writeFakeInstallerCommand(t, fakeBin, "runuser", "#!/bin/sh\nshift 3\ntest -r \"${3:-}\"\n")
	writeFakeInstallerCommand(t, fakeBin, "hostname", "#!/bin/sh\nif [ \"${1:-}\" = \"-f\" ]; then echo zot-test.example.test; else echo zot-test; fi\n")
	systemctlLog := filepath.Join(rootDir, "systemctl.log")
	writeFakeInstallerCommand(t, fakeBin, "systemctl", "#!/bin/sh\necho \"$*\" >> \""+systemctlLog+"\"\nexit 0\n")

	prefix := filepath.Join(rootDir, "usr", "local")
	configDir := filepath.Join(rootDir, "etc", "zot")
	dataDir := filepath.Join(rootDir, "var", "lib", "zot")
	tlsDir := filepath.Join(configDir, "tls")
	unitFile := filepath.Join(rootDir, "zot.service")
	baseEnv := []string{
		"PATH=" + fakeBin + ":" + os.Getenv("PATH"),
		"KOD_ZOT_UNIT_FILE=" + unitFile,
	}
	runInstall := func(args ...string) (string, error) {
		cmdArgs := append([]string{"sh", script, "--prefix", prefix, "--config-dir", configDir, "--data-dir", dataDir, "--tls-dir", tlsDir}, args...)
		cmd := exec.Command("fakeroot", cmdArgs...)
		cmd.Env = append(os.Environ(), baseEnv...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	out, err := runInstall()
	if err != nil {
		t.Fatalf("first install failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Generated ECDSA P-521") {
		t.Fatalf("expected generated certificate message, got: %s", out)
	}
	configData, err := os.ReadFile(filepath.Join(configDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := json.Unmarshal(configData, &config); err != nil {
		t.Fatalf("rendered config is not valid JSON: %v\n%s", err, configData)
	}
	httpBlock := config["http"].(map[string]any)
	if httpBlock["address"] != "127.0.0.1" || httpBlock["port"].(float64) != 5000 {
		t.Fatalf("unexpected http config: %#v", httpBlock)
	}
	if _, ok := httpBlock["auth"]; ok {
		t.Fatalf("unexpected auth block in loopback config: %#v", httpBlock)
	}
	certData, err := os.ReadFile(filepath.Join(tlsDir, "server.crt"))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certData)
	if block == nil {
		t.Fatal("server.crt is not PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if cert.PublicKeyAlgorithm != x509.ECDSA {
		t.Fatalf("certificate algorithm = %v, want ECDSA", cert.PublicKeyAlgorithm)
	}
	if cert.Subject.CommonName != "zot-test" {
		t.Fatalf("certificate CN = %q", cert.Subject.CommonName)
	}
	if !containsTestString(cert.DNSNames, "localhost") || !containsTestString(cert.DNSNames, "zot-test") || !containsTestString(cert.DNSNames, "zot-test.example.test") {
		t.Fatalf("certificate DNS SANs = %#v", cert.DNSNames)
	}
	if len(cert.IPAddresses) != 1 || cert.IPAddresses[0].String() != "127.0.0.1" {
		t.Fatalf("certificate IP SANs = %#v", cert.IPAddresses)
	}
	if cert.NotAfter.Before(time.Now().Add(800*24*time.Hour)) || cert.NotAfter.After(time.Now().Add(850*24*time.Hour)) {
		t.Fatalf("certificate validity is not ~825 days: %v", cert.NotAfter)
	}
	if info, err := os.Stat(filepath.Join(tlsDir, "server.key")); err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("server.key mode = %v, %v; want 0640", info.Mode().Perm(), err)
	}
	if info, err := os.Stat(filepath.Join(tlsDir, "ca.key")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("ca.key mode = %v, %v; want 0600", info.Mode().Perm(), err)
	}
	if info, err := os.Stat(filepath.Join(tlsDir, "server.key")); err != nil || info.Mode().Perm()&0o004 != 0 {
		t.Fatalf("server.key is world-readable")
	}

	fingerprint := certFingerprint(t, filepath.Join(tlsDir, "server.crt"))
	out, err = runInstall()
	if err != nil {
		t.Fatalf("second install failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Reusing existing managed Zot certificate pair") {
		t.Fatalf("expected certificate reuse, got: %s", out)
	}
	if got := certFingerprint(t, filepath.Join(tlsDir, "server.crt")); got != fingerprint {
		t.Fatal("certificate changed on a valid second install")
	}

	customDir := filepath.Join(rootDir, "custom")
	if err := os.MkdirAll(customDir, 0o755); err != nil {
		t.Fatal(err)
	}
	customCert := filepath.Join(customDir, "operator.crt")
	customKey := filepath.Join(customDir, "operator.key")
	certBytes, err := os.ReadFile(filepath.Join(tlsDir, "server.crt"))
	if err != nil {
		t.Fatal(err)
	}
	keyBytes, err := os.ReadFile(filepath.Join(tlsDir, "server.key"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(customCert, certBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(customKey, keyBytes, 0o640); err != nil {
		t.Fatal(err)
	}
	out, err = runInstall("--cert", customCert, "--key", customKey, "--upgrade")
	if err != nil {
		t.Fatalf("custom certificate install failed: %v\n%s", err, out)
	}
	if strings.Contains(out, "Generated ECDSA P-521") || strings.Contains(out, "Reusing existing managed") {
		t.Fatalf("custom certificate should not be regenerated/reused: %s", out)
	}
	configData, err = os.ReadFile(filepath.Join(configDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(configData, &config); err != nil {
		t.Fatal(err)
	}
	tlsBlock := config["http"].(map[string]any)["tls"].(map[string]any)
	if tlsBlock["cert"] != customCert || tlsBlock["key"] != customKey {
		t.Fatalf("custom certificate paths not used: %#v", tlsBlock)
	}
	if err := os.Chmod(customKey, 0o644); err != nil {
		t.Fatal(err)
	}
	worldOut, worldErr := runInstall("--cert", customCert, "--key", customKey, "--upgrade")
	if worldErr == nil || !strings.Contains(worldOut, "world-readable") {
		t.Fatalf("expected world-readable custom key refusal, got %v\n%s", worldErr, worldOut)
	}
	if err := os.Chmod(customKey, 0o640); err != nil {
		t.Fatal(err)
	}
	mismatchKey := filepath.Join(customDir, "mismatch.key")
	mismatchCert := filepath.Join(customDir, "mismatch.crt")
	if out, err := exec.Command("openssl", "ecparam", "-name", "secp521r1", "-genkey", "-noout", "-out", mismatchKey).CombinedOutput(); err != nil {
		t.Fatalf("generating mismatch key failed: %v %s", err, out)
	}
	if out, err := exec.Command("openssl", "req", "-x509", "-new", "-key", mismatchKey, "-sha512", "-days", "1", "-subj", "/CN=other.example", "-addext", "subjectAltName=DNS:other.example", "-out", mismatchCert).CombinedOutput(); err != nil {
		t.Fatalf("generating mismatch cert failed: %v %s", err, out)
	}
	if err := os.Chmod(mismatchKey, 0o600); err != nil {
		t.Fatal(err)
	}
	sanOut, sanErr := runInstall("--cert", mismatchCert, "--key", mismatchKey, "--upgrade")
	if sanErr == nil || !strings.Contains(sanOut, "does not cover the required SANs") {
		t.Fatalf("expected SAN mismatch refusal, got %v\n%s", sanErr, sanOut)
	}

	if err := os.WriteFile(filepath.Join(configDir, "config.json"), []byte("{}\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if out, err := runInstall(); err == nil || !strings.Contains(out, "use --upgrade") {
		t.Fatalf("expected config overwrite refusal without --upgrade, got %v\n%s", err, out)
	}
	out, err = runInstall("--upgrade")
	if err != nil {
		t.Fatalf("upgrade install failed: %v\n%s", err, out)
	}
	backups, err := filepath.Glob(filepath.Join(configDir, "config.json.bak.*"))
	if err != nil || len(backups) == 0 {
		t.Fatalf("expected config backup after --upgrade, got %v %v", backups, err)
	}

	if err := os.WriteFile(filepath.Join(tlsDir, "server.crt"), []byte("invalid\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runInstall(); err == nil || !strings.Contains(out, "--regenerate-cert") {
		t.Fatalf("expected invalid certificate refusal, got %v\n%s", err, out)
	}
	out, err = runInstall("--regenerate-cert")
	if err != nil {
		t.Fatalf("regenerate install failed: %v\n%s", err, out)
	}
	if got := certFingerprint(t, filepath.Join(tlsDir, "server.crt")); got == fingerprint {
		t.Fatal("certificate was not regenerated")
	}

	nonLoopbackOut, nonLoopbackErr := runInstall("--listen", "192.0.2.10")
	if nonLoopbackErr == nil || !strings.Contains(nonLoopbackOut, "requires --htpasswd") {
		t.Fatalf("expected non-loopback htpasswd refusal, got %v\n%s", nonLoopbackErr, nonLoopbackOut)
	}
	emptyHtpasswd := filepath.Join(rootDir, "empty.htpasswd")
	if err := os.WriteFile(emptyHtpasswd, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	emptyOut, emptyErr := runInstall("--listen", "192.0.2.10", "--htpasswd", emptyHtpasswd, "--regenerate-cert")
	if emptyErr == nil || !strings.Contains(emptyOut, "htpasswd file is empty") {
		t.Fatalf("expected empty htpasswd refusal, got %v\n%s", emptyErr, emptyOut)
	}
	missingOut, missingErr := runInstall("--listen", "192.0.2.10", "--htpasswd", filepath.Join(rootDir, "missing.htpasswd"), "--regenerate-cert")
	if missingErr == nil || !strings.Contains(missingOut, "htpasswd file not found") {
		t.Fatalf("expected missing htpasswd refusal, got %v\n%s", missingErr, missingOut)
	}
	randomBytes := make([]byte, 16)
	if _, err := rand.Read(randomBytes); err != nil {
		t.Fatal(err)
	}
	randomValue := hex.EncodeToString(randomBytes)
	validHtpasswd := filepath.Join(rootDir, "operator.htpasswd")
	if err := os.WriteFile(validHtpasswd, []byte(randomValue+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	htpasswdOut, htpasswdErr := runInstall("--listen", "192.0.2.10", "--htpasswd", validHtpasswd, "--upgrade")
	if htpasswdErr != nil {
		t.Fatalf("valid operator htpasswd install failed: %v\n%s", htpasswdErr, htpasswdOut)
	}
	if strings.Contains(htpasswdOut, randomValue) {
		t.Fatal("install.sh output leaked htpasswd contents")
	}
	configData, err = os.ReadFile(filepath.Join(configDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(configData, &config); err != nil {
		t.Fatalf("config with htpasswd is not valid JSON: %v", err)
	}
	httpBlock = config["http"].(map[string]any)
	authBlock, ok := httpBlock["auth"].(map[string]any)
	if !ok {
		t.Fatalf("expected auth block in non-loopback config: %#v", httpBlock)
	}
	htpasswdBlock := authBlock["htpasswd"].(map[string]any)
	if htpasswdBlock["path"] != filepath.Join(configDir, "htpasswd") {
		t.Fatalf("unexpected htpasswd path: %#v", htpasswdBlock)
	}
	if info, err := os.Stat(filepath.Join(configDir, "htpasswd")); err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("installed htpasswd mode = %v, %v; want 0640", info.Mode().Perm(), err)
	}

	out, err = runInstall("--uninstall")
	if err != nil {
		t.Fatalf("uninstall failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(unitFile); !os.IsNotExist(err) {
		t.Fatalf("unit file still exists after uninstall: %v", err)
	}
	if _, err := os.Stat(configDir); err != nil {
		t.Fatalf("config dir should be preserved after uninstall: %v", err)
	}
	out, err = runInstall("--uninstall", "--purge")
	if err != nil {
		t.Fatalf("purge failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(configDir); !os.IsNotExist(err) {
		t.Fatalf("config dir still exists after purge: %v", err)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Fatalf("data dir still exists after purge: %v", err)
	}
}

func writeFakeInstallerCommand(t *testing.T, dir, name, content string) {
	t.Helper()
	writeTestToolsFile(t, filepath.Join(dir, name), []byte(content), 0o755)
}

func certFingerprint(t *testing.T, certPath string) string {
	t.Helper()
	out, err := exec.Command("openssl", "x509", "-in", certPath, "-noout", "-fingerprint", "-sha256").CombinedOutput()
	if err != nil {
		t.Fatalf("openssl fingerprint failed: %v %s", err, out)
	}
	return strings.TrimSpace(string(out))
}
