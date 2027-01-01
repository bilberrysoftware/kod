/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kod/internal/supplychain"
)

func verifyArchiveSBOMSidecar(t *testing.T, archivePath, manifestName string) {
	t.Helper()
	extractDir := t.TempDir()
	cmd := exec.Command("tar", "-xJf", archivePath, "-C", extractDir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("extract archive failed: %v: %s", err, output)
	}
	entries, err := os.ReadDir(extractDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected extracted root: %v %v", entries, err)
	}
	root := filepath.Join(extractDir, entries[0].Name())
	var sbomRel, sbomFull string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "sbom/") && strings.HasSuffix(rel, ".spdx.json") {
			sbomRel, sbomFull = rel, path
		}
		return nil
	})
	if sbomRel == "" {
		t.Fatalf("archive is missing SBOM")
	}
	manifest, err := os.ReadFile(filepath.Join(root, manifestName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "signatureAlgorithm: "+supplychain.DefaultSignatureAlgorithm) {
		t.Fatalf("manifest does not record signature algorithm:\n%s", manifest)
	}
	sbomBytes, err := os.ReadFile(sbomFull)
	if err != nil {
		t.Fatal(err)
	}
	if err := supplychain.ValidateSPDXSBOM(sbomBytes); err != nil {
		t.Fatalf("SBOM invalid: %v", err)
	}
	sidecar, err := os.ReadFile(archivePath + ".sbom.sig.json")
	if err != nil {
		t.Fatalf("missing SBOM signature sidecar: %v", err)
	}
	anchor, err := supplychain.LoadTrustAnchor(os.Getenv(supplychain.EnvTrustAnchorFile))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(sbomBytes)
	signer, err := supplychain.VerifyEnvelopeWithSubjectForTier(sidecar, hex.EncodeToString(sum[:]), uint64(len(sbomBytes)), sbomRel, supplychain.SubjectTypeSBOM, anchor, time.Now().UTC(), supplychain.DefaultSignatureAlgorithm)
	if err != nil {
		t.Fatalf("SBOM sidecar verification failed: %v", err)
	}
	if signer.Tier != supplychain.DefaultSignatureAlgorithm {
		t.Fatalf("SBOM sidecar tier = %q", signer.Tier)
	}
	if present, err := supplychain.VerifySHA256Sidecar(archivePath); err != nil || !present {
		t.Fatalf("outer .sha256 sidecar missing or invalid: present=%v err=%v", present, err)
	}
	if _, _, err := supplychain.VerifySumfileDir(root, false); err != nil {
		t.Fatalf("sumfile verification failed: %v", err)
	}
	archiveSig, err := os.ReadFile(archivePath + ".sig.json")
	if err != nil {
		t.Fatalf("missing archive signature sidecar: %v", err)
	}
	archiveHash, archiveSize, err := supplychain.HashFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	archiveSigner, err := supplychain.VerifyEnvelopeWithSubject(archiveSig, archiveHash, uint64(archiveSize), filepath.Base(archivePath), supplychain.SubjectTypeArchive, anchor, time.Now().UTC())
	if err != nil {
		t.Fatalf("archive signature verification failed: %v", err)
	}
	if archiveSigner.Tier != supplychain.DefaultSignatureAlgorithm {
		t.Fatalf("archive signature tier = %q", archiveSigner.Tier)
	}
	var integrityErr error
	if manifestName == "kod-tools.yaml" {
		_, integrityErr = VerifyToolsArchive(archivePath, os.Getenv(supplychain.EnvTrustAnchorFile))
	} else {
		_, integrityErr = VerifyZotArchive(archivePath, os.Getenv(supplychain.EnvTrustAnchorFile))
	}
	if integrityErr != nil {
		t.Fatalf("shared integrity verification failed: %v", integrityErr)
	}
}

func TestPackageToolsSBOMAndSignedSidecar(t *testing.T) {
	requireOpenSSL(t)
	_, lookPath, probe, self := makeTestToolsLocalFixtures(t, false)
	outPath := filepath.Join(t.TempDir(), "kod-tools.tar.xz")
	result, err := PackageTools(context.Background(), ToolsPackageOptions{
		OS: "linux", Arch: "amd64", Local: true, KodVersion: "v0.4.0", Output: outPath,
		LookPath: lookPath, ValidateBinary: allowTestToolsBinary,
		SelfExecutable: func() (string, error) { return self, nil },
		VersionProbe:   probe,
		Fetch:          func(context.Context, string) ([]byte, error) { t.Fatal("unexpected network fetch"); return nil, nil },
	})
	if err != nil {
		t.Fatalf("PackageTools failed: %v", err)
	}
	if result.Manifest.SignatureAlgorithm != supplychain.DefaultSignatureAlgorithm {
		t.Fatalf("tools manifest signatureAlgorithm = %q", result.Manifest.SignatureAlgorithm)
	}
	verifyArchiveSBOMSidecar(t, outPath, "kod-tools.yaml")
}

func TestPackageZotSBOMAndSignedSidecar(t *testing.T) {
	requireOpenSSL(t)
	_, lookPath := makeTestZotFixtures(t)
	outPath := filepath.Join(t.TempDir(), "kod-zot.tar.xz")
	result, err := PackageZot(context.Background(), ZotPackageOptions{
		Local: true, KodVersion: "v0.4.0", Output: outPath,
		LookPath: lookPath, ValidateBinary: allowTestToolsBinary,
		Fetch: func(context.Context, string) ([]byte, error) { t.Fatal("unexpected network fetch"); return nil, nil },
	})
	if err != nil {
		t.Fatalf("PackageZot failed: %v", err)
	}
	if result.Manifest.SignatureAlgorithm != supplychain.DefaultSignatureAlgorithm {
		t.Fatalf("Zot manifest signatureAlgorithm = %q", result.Manifest.SignatureAlgorithm)
	}
	verifyArchiveSBOMSidecar(t, outPath, "kod-zot.yaml")
}
