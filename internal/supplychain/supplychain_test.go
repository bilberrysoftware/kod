/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package supplychain

import (
	"archive/tar"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type testMaterial struct {
	dir    string
	keys   *SigningKeys
	anchor *TrustAnchor
}

func testPublicKey(t *testing.T, publicKey any) (string, string) {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	return "sha256:" + hex.EncodeToString(sum[:]), string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func writeTestPrivateKey(t *testing.T, path string, key any) {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newTestMaterial(t *testing.T, scheme string) *testMaterial {
	t.Helper()
	dir := t.TempDir()
	p521, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ml, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	p521Path := filepath.Join(dir, "p521.key")
	p384Path := filepath.Join(dir, "p384.key")
	mlPath := filepath.Join(dir, "mldsa87.key")
	writeTestPrivateKey(t, p521Path, p521)
	writeTestPrivateKey(t, p384Path, p384)
	writeTestPrivateKey(t, mlPath, ml)
	p521ID, p521PEM := testPublicKey(t, &p521.PublicKey)
	p384ID, p384PEM := testPublicKey(t, &p384.PublicKey)
	mlID, mlPEM := testPublicKey(t, ml.PublicKey())
	keys := &SigningKeys{
		Identity: "Test Signer", Scheme: scheme,
		P521: p521, P384: p384, MLDSA87: ml,
		KeyIDP521: p521ID, KeyIDP384: p384ID, KeyIDMLDSA87: mlID,
		P521Path: p521Path, P384Path: p384Path, MLDSA87Path: mlPath,
	}
	algorithms, err := requiredAlgorithmsForTier(scheme)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	anchor := &TrustAnchor{
		Format:        TrustAnchorFormat,
		FormatVersion: TrustAnchorFormatVer,
		Signers: []TrustSigner{{
			Identity:   "Test Signer",
			ValidFrom:  now.Add(-time.Hour).Format(time.RFC3339),
			ValidUntil: now.Add(24 * time.Hour).Format(time.RFC3339),
			Roles: []TrustRole{
				{Name: PurposeArchive, AcceptedAlgorithms: algorithms},
				{Name: PurposeSBOM, AcceptedAlgorithms: algorithms},
			},
			KeyIDP521: p521ID, PublicKeyP521: p521PEM,
			KeyIDP384: p384ID, PublicKeyP384: p384PEM,
			KeyIDMLDSA87: mlID, PublicKeyMLDSA: mlPEM,
		}},
	}
	if err := validateTrustAnchor(anchor); err != nil {
		t.Fatalf("test anchor invalid: %v", err)
	}
	return &testMaterial{dir: dir, keys: keys, anchor: anchor}
}

func TestNormalizeSignatureAlgorithms(t *testing.T) {
	for _, scheme := range []string{TierBoth, TierP521, TierP384, TierP384MLDSA87} {
		got, err := NormalizeSignatureAlgorithm(scheme)
		if err != nil || got != scheme {
			t.Fatalf("NormalizeSignatureAlgorithm(%q) = %q, %v", scheme, got, err)
		}
	}
	if got, err := NormalizeSignatureAlgorithm(""); err != nil || got != TierBoth {
		t.Fatalf("empty scheme = %q, %v; want %q", got, err, TierBoth)
	}
	for _, bad := range []string{"p256", "p256+ml-dsa87", "rsa", "ed25519", "p521+rsa"} {
		_, err := NormalizeSignatureAlgorithm(bad)
		if err == nil || !strings.Contains(err.Error(), "p521+ml-dsa87") || !strings.Contains(err.Error(), "p384+ml-dsa87") {
			t.Fatalf("disallowed scheme %q error = %v; expected allowed list", bad, err)
		}
	}
}

func TestJCSStrictJSONAndEnvelopeParsing(t *testing.T) {
	canonical, err := Canonicalize(map[string]any{"b": json.Number("1"), "a": "x"})
	if err != nil || string(canonical) != `{"a":"x","b":1}` {
		t.Fatalf("canonical = %q, %v", canonical, err)
	}
	if _, err := DecodeStrictJSON([]byte(`{"a":1,"a":2}`)); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate JSON key not rejected: %v", err)
	}
	if _, err := DecodeStrictJSON([]byte(`{"a":1} trailing`)); err == nil {
		t.Fatal("trailing JSON data not rejected")
	}
	m := newTestMaterial(t, TierBoth)
	created := time.Now().UTC().Truncate(time.Second)
	envelope, err := SignSubject("sbom/kod-demo-1.0.0.spdx.json", SubjectTypeSBOM, []byte("sbom-bytes"), m.keys, created)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseEnvelope(envelope); err != nil {
		t.Fatalf("valid envelope rejected: %v", err)
	}
	duplicate := strings.Replace(string(envelope), `"format": "kod-signature"`, `"format": "kod-signature", "format": "kod-signature"`, 1)
	if _, err := ParseEnvelope([]byte(duplicate)); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate envelope key not rejected: %v", err)
	}
	unknown := strings.Replace(string(envelope), `"format": "kod-signature"`, `"format": "kod-signature", "extra": true`, 1)
	if _, err := ParseEnvelope([]byte(unknown)); err == nil || !strings.Contains(err.Error(), "unknown JSON field") {
		t.Fatalf("unknown envelope field not rejected: %v", err)
	}
	// Strict base64 and signature algorithm binding.
	var parsed map[string]any
	if err := json.Unmarshal(envelope, &parsed); err != nil {
		t.Fatal(err)
	}
	sigs := parsed["signatures"].([]any)
	sigs[0].(map[string]any)["signature"] = "not base64!!"
	bad, _ := json.Marshal(parsed)
	if _, err := ParseEnvelope(bad); err == nil {
		t.Fatal("invalid base64 signature accepted")
	}
}

func TestSignAndVerifyAllSupportedAlgorithms(t *testing.T) {
	for _, scheme := range SupportedSignatureAlgorithms {
		t.Run(scheme, func(t *testing.T) {
			m := newTestMaterial(t, scheme)
			created := time.Now().UTC().Truncate(time.Second)
			payload := []byte("subject-" + scheme)
			envelope, err := SignSubject("sbom/kod-demo-1.0.0.spdx.json", SubjectTypeSBOM, payload, m.keys, created)
			if err != nil {
				t.Fatalf("signing failed: %v", err)
			}
			signer, err := VerifyEnvelopeWithSubjectForTier(envelope, sha256HexBytes(payload), uint64(len(payload)), "sbom/kod-demo-1.0.0.spdx.json", SubjectTypeSBOM, m.anchor, created.Add(time.Minute), scheme)
			if err != nil {
				t.Fatalf("verification failed: %v", err)
			}
			if signer.Tier != scheme {
				t.Fatalf("verified tier = %q, want %q", signer.Tier, scheme)
			}
			// The recorded algorithm must match the signed statement; no downgrade.
			other := TierP384
			if scheme == TierP384 {
				other = TierBoth
			}
			if _, err := VerifyEnvelopeWithSubjectForTier(envelope, sha256HexBytes(payload), uint64(len(payload)), "sbom/kod-demo-1.0.0.spdx.json", SubjectTypeSBOM, m.anchor, created.Add(time.Minute), other); err == nil {
				t.Fatal("recorded algorithm mismatch was accepted")
			}
			// Tampered subject must fail.
			if _, err := VerifyEnvelopeWithSubjectForTier(envelope, sha256HexBytes([]byte("tampered")), uint64(len("tampered")), "sbom/kod-demo-1.0.0.spdx.json", SubjectTypeSBOM, m.anchor, created.Add(time.Minute), scheme); err == nil {
				t.Fatal("tampered subject accepted")
			}
		})
	}
}

func TestAnchorValidationExpiryRoleAndRotation(t *testing.T) {
	m := newTestMaterial(t, TierBoth)
	created := time.Now().UTC().Truncate(time.Second)
	payload := []byte("sbom")
	envelope, err := SignSubject("sbom/kod-demo-1.0.0.spdx.json", SubjectTypeSBOM, payload, m.keys, created)
	if err != nil {
		t.Fatal(err)
	}
	// Expired anchor fails closed at verification time.
	if _, err := VerifyEnvelopeWithSubjectForTier(envelope, sha256HexBytes(payload), uint64(len(payload)), "sbom/kod-demo-1.0.0.spdx.json", SubjectTypeSBOM, m.anchor, time.Now().Add(48*time.Hour), TierBoth); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("expired anchor not rejected: %v", err)
	}
	// Not-yet-valid anchor fails closed.
	if _, err := VerifyEnvelopeWithSubjectForTier(envelope, sha256HexBytes(payload), uint64(len(payload)), "sbom/kod-demo-1.0.0.spdx.json", SubjectTypeSBOM, m.anchor, time.Now().Add(-2*time.Hour), TierBoth); err == nil {
		t.Fatal("not-yet-valid anchor accepted")
	}
	// Role removal fails closed.
	noRole := *m.anchor
	noRole.Signers = append([]TrustSigner(nil), m.anchor.Signers...)
	noRole.Signers[0].Roles = []TrustRole{{Name: PurposeArchive, AcceptedAlgorithms: []string{AlgorithmP521, AlgorithmMLDSA87}}}
	if _, err := VerifyEnvelopeWithSubjectForTier(envelope, sha256HexBytes(payload), uint64(len(payload)), "sbom/kod-demo-1.0.0.spdx.json", SubjectTypeSBOM, &noRole, created.Add(time.Minute), TierBoth); err == nil {
		t.Fatal("anchor role not permitting purpose accepted")
	}
	// Key-ID mismatch is rejected during anchor loading.
	tampered := *m.anchor
	tampered.Signers = append([]TrustSigner(nil), m.anchor.Signers...)
	tampered.Signers[0].KeyIDP521 = "sha256:" + strings.Repeat("0", 64)
	if err := validateTrustAnchor(&tampered); err == nil {
		t.Fatal("tampered anchor key ID accepted")
	}
	// Rotation: an anchor containing a second signer still verifies the first.
	second := newTestMaterial(t, TierBoth)
	rotated := *m.anchor
	rotated.Signers = append(append([]TrustSigner(nil), m.anchor.Signers...), second.anchor.Signers[0])
	if _, err := VerifyEnvelopeWithSubjectForTier(envelope, sha256HexBytes(payload), uint64(len(payload)), "sbom/kod-demo-1.0.0.spdx.json", SubjectTypeSBOM, &rotated, created.Add(time.Minute), TierBoth); err != nil {
		t.Fatalf("rotation anchor rejected valid signer: %v", err)
	}
}

func TestOpenSSLProbeFailsWhenMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	err := ProbeOpenSSL(TierBoth)
	if err == nil {
		t.Fatal("ProbeOpenSSL succeeded without OpenSSL on PATH")
	}
	for _, want := range []string{"p521+ml-dsa87", "p384+ml-dsa87", "--signature-algorithm"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("probe error %q does not mention %q", err, want)
		}
	}
}

func TestSBOMGenerationAndRootChecksum(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "payload.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("payload.txt", filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	input := SBOMInput{
		Name: "demo", Version: "1.0.0", Platform: "linux-amd64", PackageType: "helm",
		GenerationContext: "package", ToolVersion: "test", SignatureAlgorithm: TierP384MLDSA87,
		Components: []SBOMComponent{{Kind: "chart", Name: "demo", Version: "1.0.0"}},
	}
	path, data, err := WriteSPDXSBOM(dir, input)
	if err != nil {
		t.Fatal(err)
	}
	if path != "sbom/kod-demo-1.0.0.spdx.json" {
		t.Fatalf("SBOM path = %q", path)
	}
	if err := ValidateSPDXSBOM(data); err != nil {
		t.Fatalf("generated SBOM invalid: %v", err)
	}
	var doc spdxDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.CreationInfo.Comment, "signatureAlgorithm=p384+ml-dsa87") {
		t.Fatalf("SBOM missing recorded signatureAlgorithm: %q", doc.CreationInfo.Comment)
	}
	rootHash := doc.Packages[0].Checksums[0].ChecksumValue
	if rootHash == "" {
		t.Fatal("SBOM root package checksum missing")
	}
	for _, file := range doc.Files {
		if file.FileName == path || file.FileName == SumfileName || strings.HasSuffix(file.FileName, ".sig.json") {
			t.Fatalf("SBOM file list includes excluded metadata %q", file.FileName)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "payload.txt"), []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, data2, err := WriteSPDXSBOM(dir, input)
	if err != nil {
		t.Fatal(err)
	}
	var doc2 spdxDocument
	if err := json.Unmarshal(data2, &doc2); err != nil {
		t.Fatal(err)
	}
	if doc2.Packages[0].Checksums[0].ChecksumValue == rootHash {
		t.Fatal("SBOM payload-tree root checksum did not change after payload change")
	}
}

func TestSumfileTamperMissingExtraAndSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a.txt", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteSumfile(dir); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifySumfileDir(dir, false); err != nil {
		t.Fatalf("valid sumfile rejected: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifySumfileDir(dir, false); err == nil {
		t.Fatal("tampered file accepted by sumfile verification")
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifySumfileDir(dir, false); err == nil {
		t.Fatal("missing file accepted by sumfile verification")
	}
	if err := os.Symlink("a.txt", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "extra.txt"), []byte("extra"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifySumfileDir(dir, false); err == nil || !strings.Contains(err.Error(), "unlisted extra file") {
		t.Fatalf("extra file not rejected: %v", err)
	}
}

func TestRepairMissingFilesOnly(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "kod-demo-1.0.0")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a.txt", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteSumfile(root); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(parent, "demo.tar")
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(file)
	for _, rel := range []string{"a.txt", "b.txt", "link", SumfileName} {
		full := filepath.Join(root, rel)
		info, err := os.Lstat(full)
		if err != nil {
			t.Fatal(err)
		}
		header := &tar.Header{Name: "kod-demo-1.0.0/" + rel, Mode: 0o644}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(full)
			if err != nil {
				t.Fatal(err)
			}
			header.Typeflag = tar.TypeSymlink
			header.Linkname = target
			if err := tw.WriteHeader(header); err != nil {
				t.Fatal(err)
			}
			continue
		}
		data, err := os.ReadFile(full)
		if err != nil {
			t.Fatal(err)
		}
		header.Size = int64(len(data))
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	_, missing, err := VerifySumfileDir(root, true)
	if err != nil || len(missing) != 2 {
		t.Fatalf("expected two missing files, got %v, %v", missing, err)
	}
	if err := RepairMissingFiles(archivePath, root, missing); err != nil {
		t.Fatalf("repair failed: %v", err)
	}
	if _, _, err := VerifySumfileDir(root, false); err != nil {
		t.Fatalf("repaired folder did not verify: %v", err)
	}
}

func TestOpenSSLProbeFailsWhenInstalledOpenSSLIsUnsupported(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "openssl"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	err := ProbeOpenSSL(TierP384MLDSA87)
	if err == nil {
		t.Fatal("ProbeOpenSSL accepted an OpenSSL CLI that cannot sign or verify")
	}
	if !strings.Contains(err.Error(), "p384+ml-dsa87") || !strings.Contains(err.Error(), "p384+ml-dsa87") || !strings.Contains(err.Error(), "--signature-algorithm") {
		t.Fatalf("unsupported OpenSSL error lacks scheme/list guidance: %v", err)
	}
}
