/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kod/internal"
	"kod/internal/supplychain"
	"kod/internal/testkeys"
)

func TestSignatureAlgorithmFlagsRegistered(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string
	}{
		{"package", packageCmd.Flags().Lookup("signature-algorithm").DefValue},
		{"package-tools", packageToolsCmd.Flags().Lookup("signature-algorithm").DefValue},
		{"package-zot", packageZotCmd.Flags().Lookup("signature-algorithm").DefValue},
		{"populate", populateCmd.Flags().Lookup("signature-algorithm").DefValue},
	} {
		if tc.value != supplychain.DefaultSignatureAlgorithm {
			t.Fatalf("%s --signature-algorithm default = %q, want %q", tc.name, tc.value, supplychain.DefaultSignatureAlgorithm)
		}
	}
	for _, cmd := range []struct {
		name string
		find func(string) bool
	}{
		{"package", func(n string) bool { return packageCmd.Flags().Lookup(n) != nil }},
		{"package-tools", func(n string) bool { return packageToolsCmd.Flags().Lookup(n) != nil }},
		{"package-zot", func(n string) bool { return packageZotCmd.Flags().Lookup(n) != nil }},
		{"populate", func(n string) bool { return populateCmd.Flags().Lookup(n) != nil }},
	} {
		if !cmd.find("signature-algorithm") {
			t.Fatalf("%s missing --signature-algorithm flag", cmd.name)
		}
	}
	if rootCmd.PersistentFlags().Lookup("trust-anchor") == nil {
		t.Fatal("root missing persistent --trust-anchor flag")
	}
	if rootCmd.PersistentFlags().Lookup("allow-legacy") != nil {
		t.Fatal("--allow-legacy must not be registered")
	}
	if rootCmd.PersistentFlags().Lookup("require-signatures") != nil {
		t.Fatal("--require-signatures must not be registered")
	}
}

func TestVerifyCommandReadOnlyAndReports(t *testing.T) {
	work := t.TempDir()
	pkgPath := makeCmdTestKodpkg(t, work)
	before, err := os.ReadFile(pkgPath)
	if err != nil {
		t.Fatal(err)
	}
	oldPath := verifyPackagePath
	verifyPackagePath = pkgPath
	defer func() { verifyPackagePath = oldPath }()
	out, errOut, runErr := captureEmit(t, func() error { verifyCmd.Run(verifyCmd, nil); return nil })
	if runErr != nil {
		t.Fatalf("verify command failed: %v %s", runErr, errOut)
	}
	for _, want := range []string{"Verified package:", "Signature algorithm: p521+ml-dsa87", "Archive signature: verified", "SBOM signature: verified"} {
		if !strings.Contains(out, want) {
			t.Fatalf("verify output missing %q:\n%s", want, out)
		}
	}
	after, err := os.ReadFile(pkgPath)
	if err != nil || string(before) != string(after) {
		t.Fatalf("verify modified input package: %v", err)
	}
}

func TestPackageHelmfileP384RecordsAlgorithmAndVerifies(t *testing.T) {
	requireOpenSSL(t)
	setupHelmfileTestTools(t)
	oldAllow, oldWrong := packageAllowLatestTag, packageWrongArchWarnOnly
	packageAllowLatestTag, packageWrongArchWarnOnly = false, false
	t.Cleanup(func() { packageAllowLatestTag, packageWrongArchWarnOnly = oldAllow, oldWrong })
	fixture, err := testkeys.Generate(t.TempDir(), supplychain.TierP384)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(supplychain.EnvSigningIdentity, fixture.Identity)
	t.Setenv(supplychain.EnvSigningKeyP521File, fixture.P521Path)
	t.Setenv(supplychain.EnvSigningKeyP384File, fixture.P384Path)
	t.Setenv(supplychain.EnvSigningKeyMLDSAFile, fixture.MLDSA87Path)
	t.Setenv(supplychain.EnvTrustAnchorFile, fixture.TrustAnchorPath)
	_, helmfilePath := writeHelmfileTestInput(t)
	result, err := packageHelmfileWithSigning(helmfilePath, nil, nil, "linux", "amd64", nil, false, supplychain.TierP384, nil, nil)
	if err != nil {
		t.Fatalf("packageHelmfileWithSigning p384 failed: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Remove(result.PackagePath)
		_ = os.Remove(result.PackagePath + ".sha256")
		_ = os.Remove(result.PackagePath + ".sig.json")
		_ = os.Remove(result.PackagePath + ".sbom.sig.json")
	})
	if got, err := supplychain.RecordedSignatureAlgorithm(result.PackagePath); err != nil || got != supplychain.TierP384 {
		t.Fatalf("recorded algorithm = %q, %v; want p384", got, err)
	}
	verification, err := supplychain.VerifyArchive(result.PackagePath, supplychain.VerifyOptions{TrustAnchorPath: fixture.TrustAnchorPath})
	if err != nil {
		t.Fatalf("p384 package verification failed: %v", err)
	}
	if verification.SignatureAlgorithm != supplychain.TierP384 || verification.Signer == nil || verification.Signer.Tier != supplychain.TierP384 {
		t.Fatalf("unexpected verification result: %#v", verification)
	}
	envelopeBytes, err := os.ReadFile(result.PackagePath + ".sig.json")
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := supplychain.ParseEnvelope(envelopeBytes)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Statement.Tier != supplychain.TierP384 {
		t.Fatalf("signed statement tier = %q, want p384", envelope.Statement.Tier)
	}
	sbomPath, sbomBytes, err := supplychain.ReadPackageSBOM(result.PackagePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sbomBytes), "signatureAlgorithm=p384") {
		t.Fatalf("SBOM does not record p384: %s", sbomPath)
	}
	// The recorded algorithm must not be downgraded or replaced.
	if _, err := supplychain.VerifyArchive(result.PackagePath, supplychain.VerifyOptions{TrustAnchorPath: fixture.TrustAnchorPath}); err != nil {
		t.Fatalf("re-verification failed: %v", err)
	}
}

func TestEmitVerificationFailsClosedWithoutToolsOrOutput(t *testing.T) {
	t.Chdir(t.TempDir())
	work := t.TempDir()
	pkgPath := makeCmdTestKodpkg(t, work)
	tamperedPath := filepath.Join(work, "tampered.kodpkg")
	data, err := os.ReadFile(pkgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tamperedPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".sha256", ".sig.json", ".sbom.sig.json"} {
		sidecar, err := os.ReadFile(pkgPath + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tamperedPath+suffix, sidecar, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Append a byte after the valid archive bytes so the sidecar and signature fail.
	file, err := os.OpenFile(tamperedPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.Write([]byte{0})
	_ = file.Close()
	logPath := setEmitNoToolPath(t)
	out, _, emitErr := captureEmit(t, func() error {
		return runPopulateEmit(populateInputs{
			PackagePath:   tamperedPath,
			RegistryURL:   "https://registry.example",
			ProjectFolder: "kod/containers",
			OutputPath:    filepath.Join(work, "should-not-exist.kodapp"),
		}, false, false)
	})
	if emitErr == nil {
		t.Fatal("emit accepted tampered package")
	}
	if out != "" {
		t.Fatalf("emit printed commands for tampered package: %q", out)
	}
	requireEmptyFile(t, logPath, "tampered populate emit")
}

func TestVerifyCommandToolsAndZotArchives(t *testing.T) {
	requireOpenSSL(t)
	ctx := context.Background()
	dir := t.TempDir()
	toolsBin := filepath.Join(dir, "toolsbin")
	if err := os.MkdirAll(toolsBin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"skopeo", "helm", "helmfile", "kubectl", "oras"} {
		if err := os.WriteFile(filepath.Join(toolsBin, name), []byte("#!/bin/sh\necho "+name+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	self := filepath.Join(toolsBin, "kod")
	if err := os.WriteFile(self, []byte("#!/bin/sh\necho kod\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lookPath := func(name string) (string, error) { return filepath.Join(toolsBin, name), nil }
	toolsPath := filepath.Join(dir, "kod-tools.tar.xz")
	if _, err := internal.PackageTools(ctx, internal.ToolsPackageOptions{
		OS: "linux", Arch: "amd64", Local: true, KodVersion: "v0.4.0", Output: toolsPath,
		LookPath: lookPath, ValidateBinary: func([]byte, string, string) error { return nil },
		SelfExecutable: func() (string, error) { return self, nil },
		VersionProbe:   func(_ string, name string) string { return name + "-test" },
		Fetch:          func(context.Context, string) ([]byte, error) { return nil, os.ErrNotExist },
	}); err != nil {
		t.Fatalf("PackageTools failed: %v", err)
	}
	oldPath := verifyPackagePath
	defer func() { verifyPackagePath = oldPath }()
	verifyPackagePath = toolsPath
	out, errOut, runErr := captureEmit(t, func() error { verifyCmd.Run(verifyCmd, nil); return nil })
	if runErr != nil || !strings.Contains(out, "Verified Kod tools archive:") || !strings.Contains(out, "Signature algorithm: p521+ml-dsa87") {
		t.Fatalf("verify tools output = %q err=%v stderr=%s", out, runErr, errOut)
	}
	zotDir := filepath.Join(dir, "zotbin")
	if err := os.MkdirAll(zotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"zot", "zli"} {
		if err := os.WriteFile(filepath.Join(zotDir, name), []byte("#!/bin/sh\necho v2.1.24\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	zotLookPath := func(name string) (string, error) { return filepath.Join(zotDir, name), nil }
	zotPath := filepath.Join(dir, "kod-zot.tar.xz")
	if _, err := internal.PackageZot(ctx, internal.ZotPackageOptions{
		Local: true, KodVersion: "v0.4.0", Output: zotPath,
		LookPath: zotLookPath, ValidateBinary: func([]byte, string, string) error { return nil },
		Fetch: func(context.Context, string) ([]byte, error) { return nil, os.ErrNotExist },
	}); err != nil {
		t.Fatalf("PackageZot failed: %v", err)
	}
	verifyPackagePath = zotPath
	out, errOut, runErr = captureEmit(t, func() error { verifyCmd.Run(verifyCmd, nil); return nil })
	if runErr != nil || !strings.Contains(out, "Verified Kod zot archive:") || !strings.Contains(out, "Signature algorithm: p521+ml-dsa87") {
		t.Fatalf("verify Zot output = %q err=%v stderr=%s", out, runErr, errOut)
	}
}

func TestVerifyCommandGenericExternalExitsNonZero(t *testing.T) {
	if os.Getenv("KOD_VERIFY_GENERIC_CHILD") == "1" {
		verifyPackagePath = os.Getenv("KOD_VERIFY_GENERIC_PACKAGE")
		verifyCmd.Run(verifyCmd, nil)
		return
	}
	dir := t.TempDir()
	stage := filepath.Join(dir, "stage")
	if err := os.MkdirAll(stage, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "install.sh"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(dir, "generic-tools.tgz")
	if output, err := exec.Command("tar", "-czf", archivePath, "-C", stage, "install.sh").CombinedOutput(); err != nil {
		t.Fatalf("create generic archive: %v: %s", err, output)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestVerifyCommandGenericExternalExitsNonZero$")
	cmd.Env = append(os.Environ(), "KOD_VERIFY_GENERIC_CHILD=1", "KOD_VERIFY_GENERIC_PACKAGE="+archivePath)
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("verify command accepted generic external archive: %s", output)
	}
	if !strings.Contains(string(output), "Not a Kod-signed archive") {
		t.Fatalf("verify generic output missing not-signed message: %s", output)
	}
}
