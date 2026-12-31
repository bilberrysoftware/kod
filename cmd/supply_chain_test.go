/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	result, err := packageHelmfileWithSigning(helmfilePath, nil, nil, "linux", "amd64", nil, false, supplychain.TierP384, nil)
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
