/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package supplychain

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ulikunitz/xz"
	"gopkg.in/yaml.v3"
)

const OCIAnnotationSignatureAlgorithm = "com.bilberrysoftware.kod.signature.algorithm"

type VerifyOptions struct {
	TrustAnchorPath string
	Now             time.Time
}

type VerificationResult struct {
	SumfileVerified    bool
	SidecarVerified    bool
	SBOMVerified       bool
	Signer             *VerifiedSigner
	SBOMSubjectPath    string
	SignatureAlgorithm string
	Warnings           []string
}

type archiveInspection struct {
	Root            string
	Records         map[string]FileRecord
	Sumfile         []byte
	SBOMPath        string
	SBOM            []byte
	PackageMetadata []byte
	AppMetadata     []byte
}

func hashReader(r io.Reader) (string, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func cleanArchivePath(raw string) (string, error) {
	if raw == "" || strings.ContainsRune(raw, '\x00') || strings.Contains(raw, `\`) || strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("unsafe archive entry %q", raw)
	}
	clean := filepath.ToSlash(filepath.Clean(raw))
	if clean == "." {
		return "", nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("archive entry %q escapes the archive root", raw)
	}
	return clean, nil
}

func streamTar(archivePath string, fn func(name string, header *tar.Header, reader io.Reader) error) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	magic := make([]byte, 6)
	n, _ := file.Read(magic)
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	var reader io.Reader = file
	var gz *gzip.Reader
	switch {
	case n >= 6 && string(magic[:6]) == "\xfd7zXZ\x00":
		xr, err := xz.NewReader(file)
		if err != nil {
			return fmt.Errorf("opening xz stream: %w", err)
		}
		reader = xr
	case n >= 2 && magic[0] == 0x1f && magic[1] == 0x8b:
		gz, err = gzip.NewReader(file)
		if err != nil {
			return fmt.Errorf("opening gzip stream: %w", err)
		}
		defer gz.Close()
		reader = gz
	}
	tr := tar.NewReader(reader)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading tar archive: %w", err)
		}
		if header.Typeflag == tar.TypeXHeader || header.Typeflag == tar.TypeXGlobalHeader || header.Typeflag == tar.TypeGNULongName || header.Typeflag == tar.TypeGNULongLink {
			continue
		}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA && header.Typeflag != tar.TypeSymlink {
			return fmt.Errorf("unsupported archive entry type for %q", header.Name)
		}
		if err := fn(header.Name, header, tr); err != nil {
			return err
		}
	}
}

func inspectPackageArchive(archivePath string) (*archiveInspection, error) {
	inspection := &archiveInspection{Records: map[string]FileRecord{}}
	err := streamTar(archivePath, func(name string, header *tar.Header, reader io.Reader) error {
		clean, err := cleanArchivePath(name)
		if err != nil {
			return err
		}
		if clean == "" {
			return nil
		}
		parts := strings.SplitN(clean, "/", 2)
		if len(parts) != 2 || parts[1] == "" {
			return fmt.Errorf("package archive entry %q is not inside a top-level directory", name)
		}
		if inspection.Root == "" {
			inspection.Root = parts[0]
		} else if parts[0] != inspection.Root {
			return fmt.Errorf("package archive contains multiple top-level directories")
		}
		rel := parts[1]
		if _, exists := inspection.Records[rel]; exists {
			return fmt.Errorf("duplicate archive entry %q", rel)
		}
		if rel == SumfileName || rel == "kod-package.yaml" || rel == "kod-app.yaml" || (strings.HasPrefix(rel, SBOMDir+"/") && strings.HasSuffix(rel, ".spdx.json")) {
			data, err := io.ReadAll(io.LimitReader(reader, 16*1024*1024+1))
			if err != nil {
				return err
			}
			if len(data) > 16*1024*1024 {
				return fmt.Errorf("metadata entry %q is too large", rel)
			}
			hash := sha256HexBytes(data)
			inspection.Records[rel] = FileRecord{Path: rel, SHA256: hash, Size: int64(len(data)), Type: "file"}
			switch {
			case rel == SumfileName:
				inspection.Sumfile = data
			case rel == "kod-package.yaml":
				inspection.PackageMetadata = data
			case rel == "kod-app.yaml":
				inspection.AppMetadata = data
			default:
				if inspection.SBOMPath == "" {
					inspection.SBOMPath = rel
					inspection.SBOM = data
				}
			}
			return nil
		}
		if header.Typeflag == tar.TypeSymlink {
			if strings.HasPrefix(header.Linkname, "/") || strings.ContainsRune(header.Linkname, '\x00') || strings.Contains(header.Linkname, `\`) {
				return fmt.Errorf("unsafe symlink target %q for %q", header.Linkname, rel)
			}
			inspection.Records[rel] = FileRecord{Path: rel, SHA256: sha256HexBytes([]byte(header.Linkname)), Size: int64(len(header.Linkname)), Type: "symlink"}
			return nil
		}
		hash, size, err := hashReader(reader)
		if err != nil {
			return err
		}
		inspection.Records[rel] = FileRecord{Path: rel, SHA256: hash, Size: size, Type: "file"}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if inspection.Root == "" {
		return nil, fmt.Errorf("package archive has no top-level directory")
	}
	return inspection, nil
}

func inspectFlatTar(archivePath string) (*archiveInspection, error) {
	inspection := &archiveInspection{Records: map[string]FileRecord{}}
	err := streamTar(archivePath, func(name string, header *tar.Header, reader io.Reader) error {
		rel, err := cleanArchivePath(name)
		if err != nil {
			return err
		}
		if rel == "" {
			return nil
		}
		if _, exists := inspection.Records[rel]; exists {
			return fmt.Errorf("duplicate archive entry %q", rel)
		}
		if rel == SumfileName {
			data, err := io.ReadAll(io.LimitReader(reader, 16*1024*1024+1))
			if err != nil {
				return err
			}
			if len(data) > 16*1024*1024 {
				return fmt.Errorf("sumfile is too large")
			}
			inspection.Records[rel] = FileRecord{Path: rel, SHA256: sha256HexBytes(data), Size: int64(len(data)), Type: "file"}
			inspection.Sumfile = data
			return nil
		}
		if header.Typeflag == tar.TypeSymlink {
			if strings.HasPrefix(header.Linkname, "/") || strings.ContainsRune(header.Linkname, '\x00') || strings.Contains(header.Linkname, `\`) {
				return fmt.Errorf("unsafe symlink target %q for %q", header.Linkname, rel)
			}
			inspection.Records[rel] = FileRecord{Path: rel, SHA256: sha256HexBytes([]byte(header.Linkname)), Size: int64(len(header.Linkname)), Type: "symlink"}
			return nil
		}
		hash, size, err := hashReader(reader)
		if err != nil {
			return err
		}
		inspection.Records[rel] = FileRecord{Path: rel, SHA256: hash, Size: size, Type: "file"}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return inspection, nil
}

func readTarEntryBytes(archivePath, target string, limit int64) ([]byte, error) {
	var data []byte
	found := false
	err := streamTar(archivePath, func(name string, header *tar.Header, reader io.Reader) error {
		clean, err := cleanArchivePath(name)
		if err != nil || clean != target {
			return nil
		}
		if found {
			return fmt.Errorf("duplicate archive entry %q", target)
		}
		found = true
		data, err = io.ReadAll(io.LimitReader(reader, limit+1))
		if err != nil {
			return err
		}
		if int64(len(data)) > limit {
			return fmt.Errorf("archive entry %q is too large", target)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("archive entry %q is missing", target)
	}
	return data, nil
}

func readTarEntryToFile(archivePath, target, destPath string) (string, int64, error) {
	var hash string
	var size int64
	found := false
	err := streamTar(archivePath, func(name string, header *tar.Header, reader io.Reader) error {
		clean, err := cleanArchivePath(name)
		if err != nil || clean != target {
			return nil
		}
		if found {
			return fmt.Errorf("duplicate archive entry %q", target)
		}
		found = true
		out, err := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		h := sha256.New()
		size, err = io.Copy(io.MultiWriter(out, h), reader)
		closeErr := out.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		hash = hex.EncodeToString(h.Sum(nil))
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	if !found {
		return "", 0, fmt.Errorf("archive entry %q is missing", target)
	}
	return hash, size, nil
}

func extractKodociInner(kodociPath, tempDir string) (string, map[string]string, error) {
	indexData, err := readTarEntryBytes(kodociPath, "index.json", 4*1024*1024)
	if err != nil {
		return "", nil, err
	}
	var index struct {
		SchemaVersion int `json:"schemaVersion"`
		Manifests     []struct {
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
		} `json:"manifests"`
	}
	if err := json.Unmarshal(indexData, &index); err != nil {
		return "", nil, fmt.Errorf("parsing OCI index: %w", err)
	}
	if index.SchemaVersion != 2 || len(index.Manifests) != 1 {
		return "", nil, fmt.Errorf("unsupported OCI index")
	}
	manifestDigest := strings.TrimPrefix(index.Manifests[0].Digest, "sha256:")
	if !isLowerSHA256Hex(manifestDigest) {
		return "", nil, fmt.Errorf("invalid OCI manifest digest")
	}
	manifestData, err := readTarEntryBytes(kodociPath, "blobs/sha256/"+manifestDigest, 4*1024*1024)
	if err != nil {
		return "", nil, err
	}
	if int64(len(manifestData)) != index.Manifests[0].Size || sha256HexBytes(manifestData) != manifestDigest {
		return "", nil, fmt.Errorf("OCI manifest digest/size mismatch")
	}
	var manifest struct {
		Layers []struct {
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
		} `json:"layers"`
		Annotations map[string]string `json:"annotations"`
	}
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return "", nil, fmt.Errorf("parsing OCI manifest: %w", err)
	}
	if len(manifest.Layers) != 1 {
		return "", nil, fmt.Errorf("OCI wrapper must have one layer")
	}
	layerDigest := strings.TrimPrefix(manifest.Layers[0].Digest, "sha256:")
	if !isLowerSHA256Hex(layerDigest) {
		return "", nil, fmt.Errorf("invalid OCI layer digest")
	}
	innerPath := filepath.Join(tempDir, "inner.kodpkg")
	hash, size, err := readTarEntryToFile(kodociPath, "blobs/sha256/"+layerDigest, innerPath)
	if err != nil {
		return "", nil, err
	}
	if size != manifest.Layers[0].Size || hash != layerDigest {
		return "", nil, fmt.Errorf("OCI layer digest/size mismatch")
	}
	return innerPath, manifest.Annotations, nil
}

func resolveTrustAnchorPath(opts VerifyOptions) string {
	if strings.TrimSpace(opts.TrustAnchorPath) != "" {
		return strings.TrimSpace(opts.TrustAnchorPath)
	}
	return strings.TrimSpace(os.Getenv(EnvTrustAnchorFile))
}

func recordedAlgorithmFromPackageMetadata(data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("package is missing kod-package.yaml metadata")
	}
	var meta struct {
		SignatureAlgorithm string `yaml:"signatureAlgorithm"`
	}
	if err := yaml.Unmarshal(data, &meta); err != nil {
		return "", fmt.Errorf("parsing kod-package.yaml metadata: %w", err)
	}
	if strings.TrimSpace(meta.SignatureAlgorithm) == "" {
		return "", fmt.Errorf("package metadata is missing recorded signatureAlgorithm; fail-closed policy requires a recorded signature algorithm")
	}
	return NormalizeSignatureAlgorithm(meta.SignatureAlgorithm)
}

func recordedAlgorithmFromAppMetadata(data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("package is missing kod-app.yaml metadata")
	}
	var meta struct {
		SignatureAlgorithm string `yaml:"signatureAlgorithm"`
	}
	if err := yaml.Unmarshal(data, &meta); err != nil {
		return "", fmt.Errorf("parsing kod-app.yaml metadata: %w", err)
	}
	if strings.TrimSpace(meta.SignatureAlgorithm) == "" {
		return "", fmt.Errorf("kod-app.yaml is missing recorded signatureAlgorithm; fail-closed policy requires a recorded signature algorithm")
	}
	return NormalizeSignatureAlgorithm(meta.SignatureAlgorithm)
}

func VerifyArchive(archivePath string, opts VerifyOptions) (*VerificationResult, error) {
	lower := strings.ToLower(archivePath)
	isKodoci := strings.HasSuffix(lower, ".kodoci")
	if !isKodoci && !strings.HasSuffix(lower, ".kodpkg") && !strings.HasSuffix(lower, ".kodapp") {
		return nil, fmt.Errorf("unsupported package type for verification: %s (supported: .kodpkg, .kodoci, .kodapp; tools/Zot verification is S10)", archivePath)
	}
	result := &VerificationResult{}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	var recordedAlgorithm string
	var innerSBOMBytes []byte
	var innerSBOMPath string
	if isKodoci {
		outer, err := inspectFlatTar(archivePath)
		if err != nil {
			return nil, err
		}
		if _, ok := outer.Records["oci-layout"]; !ok {
			return nil, fmt.Errorf(".kodoci archive is missing oci-layout")
		}
		if _, ok := outer.Records["index.json"]; !ok {
			return nil, fmt.Errorf(".kodoci archive is missing index.json")
		}
		if len(outer.Sumfile) == 0 {
			return nil, fmt.Errorf(".kodoci archive is missing %s; fail-closed policy does not accept legacy or unsigned wrappers", SumfileName)
		}
		outerSumfile, err := ParseSumfile(outer.Sumfile)
		if err != nil {
			return nil, err
		}
		if _, err := VerifySumfileAgainstRecords(outerSumfile, outer.Records, false); err != nil {
			return nil, err
		}
		result.SumfileVerified = true
		tempDir, err := os.MkdirTemp("", "kod-verify-kodoci-*")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(tempDir)
		innerPath, annotations, err := extractKodociInner(archivePath, tempDir)
		if err != nil {
			return nil, err
		}
		inner, err := inspectPackageArchive(innerPath)
		if err != nil {
			return nil, err
		}
		if len(inner.Sumfile) == 0 {
			return nil, fmt.Errorf("inner .kodpkg in .kodoci is missing %s", SumfileName)
		}
		innerSumfile, err := ParseSumfile(inner.Sumfile)
		if err != nil {
			return nil, err
		}
		if _, err := VerifySumfileAgainstRecords(innerSumfile, inner.Records, false); err != nil {
			return nil, err
		}
		if inner.SBOMPath == "" || len(inner.SBOM) == 0 {
			return nil, fmt.Errorf("inner .kodpkg in .kodoci is missing an SBOM")
		}
		recordedAlgorithm, err = recordedAlgorithmFromPackageMetadata(inner.PackageMetadata)
		if err != nil {
			return nil, fmt.Errorf("inner .kodpkg in .kodoci: %w", err)
		}
		annotationAlgorithm := strings.TrimSpace(annotations[OCIAnnotationSignatureAlgorithm])
		if annotationAlgorithm == "" {
			return nil, fmt.Errorf(".kodoci OCI manifest is missing %s annotation", OCIAnnotationSignatureAlgorithm)
		}
		normalizedAnnotation, err := NormalizeSignatureAlgorithm(annotationAlgorithm)
		if err != nil {
			return nil, err
		}
		if normalizedAnnotation != recordedAlgorithm {
			return nil, fmt.Errorf(".kodoci OCI manifest records signature algorithm %q but inner package records %q", normalizedAnnotation, recordedAlgorithm)
		}
		innerSBOMPath = inner.SBOMPath
		innerSBOMBytes = inner.SBOM
	} else {
		inspected, err := inspectPackageArchive(archivePath)
		if err != nil {
			return nil, err
		}
		if len(inspected.Sumfile) == 0 {
			return nil, fmt.Errorf("package is missing %s; fail-closed policy does not accept legacy or unsigned packages", SumfileName)
		}
		sumfile, err := ParseSumfile(inspected.Sumfile)
		if err != nil {
			return nil, err
		}
		if _, err := VerifySumfileAgainstRecords(sumfile, inspected.Records, false); err != nil {
			return nil, err
		}
		result.SumfileVerified = true
		if strings.HasSuffix(lower, ".kodapp") {
			recordedAlgorithm, err = recordedAlgorithmFromAppMetadata(inspected.AppMetadata)
			if err != nil {
				return nil, err
			}
			packageAlgorithm, packageErr := recordedAlgorithmFromPackageMetadata(inspected.PackageMetadata)
			if packageErr != nil {
				return nil, fmt.Errorf(".kodapp inner package: %w", packageErr)
			}
			if packageAlgorithm != recordedAlgorithm {
				return nil, fmt.Errorf(".kodapp records signature algorithm %q but its inner package records %q", recordedAlgorithm, packageAlgorithm)
			}
		} else {
			recordedAlgorithm, err = recordedAlgorithmFromPackageMetadata(inspected.PackageMetadata)
			if err != nil {
				return nil, err
			}
		}
		if inspected.SBOMPath == "" || len(inspected.SBOM) == 0 {
			return nil, fmt.Errorf("package is missing an SBOM")
		}
		innerSBOMPath = inspected.SBOMPath
		innerSBOMBytes = inspected.SBOM
	}
	result.SignatureAlgorithm = recordedAlgorithm
	result.SBOMSubjectPath = innerSBOMPath
	sidecarPresent, err := VerifySHA256Sidecar(archivePath)
	if err != nil {
		return nil, err
	}
	if !sidecarPresent {
		return nil, fmt.Errorf("missing %s.sha256 sidecar for package", archivePath)
	}
	result.SidecarVerified = true
	anchorPath := resolveTrustAnchorPath(opts)
	if anchorPath == "" {
		return nil, fmt.Errorf("verification is unconfigured: provide --trust-anchor FILE or %s; unsigned or unanchored packages are not accepted", EnvTrustAnchorFile)
	}
	anchor, err := LoadTrustAnchor(anchorPath)
	if err != nil {
		return nil, err
	}
	archiveSigPath := archivePath + ".sig.json"
	archiveSigData, err := os.ReadFile(archiveSigPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("missing required archive signature sidecar %s", archiveSigPath)
		}
		return nil, err
	}
	archiveHash, archiveSize, err := hashFileStreaming(archivePath)
	if err != nil {
		return nil, err
	}
	signer, err := VerifyEnvelopeWithSubjectForTier(archiveSigData, archiveHash, uint64(archiveSize), filepath.Base(archivePath), SubjectTypeArchive, anchor, now, recordedAlgorithm)
	if err != nil {
		return nil, fmt.Errorf("archive signature verification failed: %w", err)
	}
	result.Signer = signer
	sbomSigPath := archivePath + ".sbom.sig.json"
	sbomSigData, err := os.ReadFile(sbomSigPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("missing required SBOM signature sidecar %s", sbomSigPath)
		}
		return nil, err
	}
	sbomSigner, err := VerifyEnvelopeWithSubjectForTier(sbomSigData, sha256HexBytes(innerSBOMBytes), uint64(len(innerSBOMBytes)), innerSBOMPath, SubjectTypeSBOM, anchor, now, recordedAlgorithm)
	if err != nil {
		return nil, fmt.Errorf("SBOM signature verification failed: %w", err)
	}
	if sbomSigner.Identity != signer.Identity || sbomSigner.Tier != signer.Tier || sbomSigner.KeyIDP521 != signer.KeyIDP521 || sbomSigner.KeyIDP384 != signer.KeyIDP384 || sbomSigner.KeyIDMLDSA87 != signer.KeyIDMLDSA87 {
		return nil, fmt.Errorf("SBOM and archive signatures do not use the same signer identity/key set and algorithm")
	}
	if err := ValidateSPDXSBOM(innerSBOMBytes); err != nil {
		return nil, fmt.Errorf("SBOM validation failed: %w", err)
	}
	result.SBOMVerified = true
	return result, nil
}

func SignArchiveArtifacts(archivePath, sbomPath string, sbomBytes []byte, keys *SigningKeys, created time.Time) error {
	if err := WriteSHA256Sidecar(archivePath); err != nil {
		return err
	}
	archiveEnvelope, err := SignFileSubject(filepath.Base(archivePath), SubjectTypeArchive, archivePath, keys, created)
	if err != nil {
		return err
	}
	if err := atomicWriteFile(archivePath+".sig.json", archiveEnvelope, 0o644); err != nil {
		return err
	}
	return SignSBOMSidecar(archivePath, sbomPath, sbomBytes, keys, created)
}

func SignSBOMSidecar(archivePath, sbomPath string, sbomBytes []byte, keys *SigningKeys, created time.Time) error {
	envelope, err := SignSubject(sbomPath, SubjectTypeSBOM, sbomBytes, keys, created)
	if err != nil {
		return err
	}
	return atomicWriteFile(archivePath+".sbom.sig.json", envelope, 0o644)
}

// RecordedSignatureAlgorithm reads the signature algorithm recorded in a
// package's metadata without verifying its signatures.
func RecordedSignatureAlgorithm(archivePath string) (string, error) {
	lower := strings.ToLower(archivePath)
	if strings.HasSuffix(lower, ".kodapp") {
		inspected, err := inspectPackageArchive(archivePath)
		if err != nil {
			return "", err
		}
		return recordedAlgorithmFromAppMetadata(inspected.AppMetadata)
	}
	if strings.HasSuffix(lower, ".kodpkg") {
		inspected, err := inspectPackageArchive(archivePath)
		if err != nil {
			return "", err
		}
		return recordedAlgorithmFromPackageMetadata(inspected.PackageMetadata)
	}
	return "", fmt.Errorf("unsupported package type for recorded signature algorithm: %s", archivePath)
}

// ReadPackageSBOM returns the SBOM path and bytes embedded in a .kodpkg or
// .kodapp archive without verifying signatures.
func ReadPackageSBOM(archivePath string) (string, []byte, error) {
	lower := strings.ToLower(archivePath)
	if !strings.HasSuffix(lower, ".kodpkg") && !strings.HasSuffix(lower, ".kodapp") {
		return "", nil, fmt.Errorf("unsupported package type for SBOM read: %s", archivePath)
	}
	inspected, err := inspectPackageArchive(archivePath)
	if err != nil {
		return "", nil, err
	}
	if inspected.SBOMPath == "" || len(inspected.SBOM) == 0 {
		return "", nil, fmt.Errorf("package is missing an SBOM")
	}
	return inspected.SBOMPath, inspected.SBOM, nil
}

// RepairMissingFiles re-extracts only the listed missing regular files or
// symlinks from a verified archive into rootDir. Existing files are never
// overwritten and tampered or extra files are not repaired.
func RepairMissingFiles(archivePath, rootDir string, missing []string) error {
	remaining := map[string]bool{}
	for _, rel := range missing {
		if err := validateSubjectPath(rel); err != nil {
			return err
		}
		remaining[rel] = true
	}
	if len(remaining) == 0 {
		return nil
	}
	extractErr := streamTar(archivePath, func(name string, header *tar.Header, reader io.Reader) error {
		clean, err := cleanArchivePath(name)
		if err != nil {
			return err
		}
		parts := strings.SplitN(clean, "/", 2)
		if len(parts) != 2 {
			return nil
		}
		rel := parts[1]
		if !remaining[rel] {
			return nil
		}
		destPath := filepath.Join(rootDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return err
		}
		if header.Typeflag == tar.TypeSymlink {
			if strings.HasPrefix(header.Linkname, "/") || strings.ContainsRune(header.Linkname, '\x00') || strings.Contains(header.Linkname, `\`) {
				return fmt.Errorf("unsafe symlink target %q for %q", header.Linkname, rel)
			}
			if err := os.Symlink(header.Linkname, destPath); err != nil {
				return fmt.Errorf("repairing symlink %q: %w", rel, err)
			}
			delete(remaining, rel)
			return nil
		}
		out, err := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return fmt.Errorf("repairing %q without overwriting existing files: %w", rel, err)
		}
		_, copyErr := io.Copy(out, reader)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		delete(remaining, rel)
		return nil
	})
	if extractErr != nil {
		return extractErr
	}
	if len(remaining) > 0 {
		var names []string
		for rel := range remaining {
			names = append(names, rel)
		}
		return fmt.Errorf("archive is missing files required for repair: %s", strings.Join(names, ", "))
	}
	return nil
}
