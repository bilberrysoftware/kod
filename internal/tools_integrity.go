/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kod/internal/supplychain"
	"kod/types"

	"gopkg.in/yaml.v3"
)

type ToolIntegrityResult struct {
	Kind            string
	KodSigned       bool
	GenericExternal bool
	Algorithm       string
	Signer          *supplychain.VerifiedSigner
	Warnings        []string
}

func toolArchiveHasSidecar(archivePath string) bool {
	for _, suffix := range []string{".sha256", ".sig.json", ".sbom.sig.json"} {
		if _, err := os.Stat(archivePath + suffix); err == nil {
			return true
		}
	}
	return false
}

func toolArchiveMarkersAndKind(archivePath string) (*supplychain.ToolArchiveMarkers, string, bool, error) {
	markers, err := supplychain.ScanToolArchiveMarkers(archivePath)
	if err != nil {
		return nil, "", false, err
	}
	base := filepath.Base(archivePath)
	rootTools := strings.HasPrefix(markers.Root, "kod-tools-")
	rootZot := strings.HasPrefix(markers.Root, "kod-zot-")
	kodLooking := markers.HasToolsManifest || markers.HasZotManifest || markers.HasSumfile || markers.HasSBOM || toolArchiveHasSidecar(archivePath) ||
		strings.HasPrefix(base, "kod-tools-") || strings.HasPrefix(base, "kod-zot-") || rootTools || rootZot
	kind := ""
	switch {
	case markers.HasZotManifest || strings.HasPrefix(base, "kod-zot-") || rootZot:
		kind = "zot"
	case markers.HasToolsManifest || strings.HasPrefix(base, "kod-tools-") || rootTools:
		kind = "tools"
	}
	return markers, kind, kodLooking, nil
}

func VerifyToolsArchive(archivePath, trustAnchorPath string) (*ToolIntegrityResult, error) {
	return verifyToolArchive(archivePath, trustAnchorPath, "tools", true)
}

func VerifyZotArchive(archivePath, trustAnchorPath string) (*ToolIntegrityResult, error) {
	return verifyToolArchive(archivePath, trustAnchorPath, "zot", false)
}

// VerifyToolArchiveAuto detects the Kod archive kind and applies the approved
// generic external tools policy. It is used by kod verify -p.
func VerifyToolArchiveAuto(archivePath, trustAnchorPath string) (*ToolIntegrityResult, error) {
	markers, kind, kodLooking, err := toolArchiveMarkersAndKind(archivePath)
	if err != nil {
		return nil, err
	}
	if !kodLooking {
		if markers.HasInstall {
			return &ToolIntegrityResult{
				Kind:            "tools",
				GenericExternal: true,
				Warnings:        []string{genericExternalToolsWarning},
			}, nil
		}
		return nil, fmt.Errorf("archive is not a Kod-signed tools or Zot archive (no Kod metadata or install.sh found)")
	}
	if kind == "" {
		kind = "tools"
	}
	if markers.HasToolsManifest && markers.HasZotManifest {
		return nil, fmt.Errorf("archive contains both kod-tools.yaml and kod-zot.yaml metadata")
	}
	return verifyToolArchive(archivePath, trustAnchorPath, kind, false)
}

const genericExternalToolsWarning = "WARNING: generic external tools archive has no Kod integrity metadata and is not Kod-signed; proceeding with safe extraction only (an unmarked install.sh archive could be a stripped Kod archive and is only warned about, not verified)"

func verifyToolArchive(archivePath, trustAnchorPath, kind string, allowGeneric bool) (*ToolIntegrityResult, error) {
	markers, detectedKind, kodLooking, err := toolArchiveMarkersAndKind(archivePath)
	if err != nil {
		return nil, err
	}
	if !kodLooking {
		if kind == "zot" {
			return nil, fmt.Errorf("Zot archive is missing Kod metadata (kod-zot.yaml and kod-zot- root); fail-closed policy does not accept generic external Zot archives")
		}
		if !allowGeneric {
			return nil, fmt.Errorf("archive is not a Kod-signed tools archive")
		}
		if !markers.HasInstall {
			return nil, fmt.Errorf("tools archive must contain install.sh")
		}
		return &ToolIntegrityResult{Kind: "tools", GenericExternal: true, Warnings: []string{genericExternalToolsWarning}}, nil
	}
	if detectedKind != "" && detectedKind != kind {
		return nil, fmt.Errorf("archive metadata identifies a %s archive, not a %s archive", detectedKind, kind)
	}
	if markers.HasToolsManifest && markers.HasZotManifest {
		return nil, fmt.Errorf("archive contains both kod-tools.yaml and kod-zot.yaml metadata")
	}
	// Authenticate the final archive bytes before trusting manifest/SBOM content.
	sidecarPresent, err := supplychain.VerifySHA256Sidecar(archivePath)
	if err != nil {
		return nil, err
	}
	if !sidecarPresent {
		return nil, fmt.Errorf("missing %s.sha256 sidecar for Kod archive", archivePath)
	}
	anchorPath := strings.TrimSpace(trustAnchorPath)
	if anchorPath == "" {
		anchorPath = strings.TrimSpace(os.Getenv(supplychain.EnvTrustAnchorFile))
	}
	if anchorPath == "" {
		return nil, fmt.Errorf("verification is unconfigured: provide --trust-anchor FILE or %s; unsigned or unanchored Kod archives are not accepted", supplychain.EnvTrustAnchorFile)
	}
	anchor, err := supplychain.LoadTrustAnchor(anchorPath)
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
	archiveHash, archiveSize, err := supplychain.HashFile(archivePath)
	if err != nil {
		return nil, err
	}
	signer, err := supplychain.VerifyEnvelopeWithSubject(archiveSigData, archiveHash, uint64(archiveSize), filepath.Base(archivePath), supplychain.SubjectTypeArchive, anchor, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("archive signature verification failed: %w", err)
	}
	inspection, err := supplychain.InspectToolArchive(archivePath)
	if err != nil {
		return nil, err
	}
	if inspection.Root == "" {
		return nil, fmt.Errorf("Kod archive must contain a single top-level root directory")
	}
	expectedPrefix := "kod-tools-"
	manifestName := "kod-tools.yaml"
	if kind == "zot" {
		expectedPrefix = "kod-zot-"
		manifestName = "kod-zot.yaml"
	}
	if !strings.HasPrefix(inspection.Root, expectedPrefix) {
		return nil, fmt.Errorf("%s archive root %q does not start with %s", kind, inspection.Root, expectedPrefix)
	}
	if inspection.ManifestPath != manifestName || len(inspection.Manifest) == 0 {
		return nil, fmt.Errorf("%s archive is missing %s", kind, manifestName)
	}
	var recordedAlgorithm string
	switch kind {
	case "tools":
		var manifest types.ToolsManifest
		if err := yaml.Unmarshal(inspection.Manifest, &manifest); err != nil {
			return nil, fmt.Errorf("parsing %s: %w", manifestName, err)
		}
		if manifest.Format != types.KodToolsFormat || manifest.FormatVersion != types.KodToolsFormatVersion {
			return nil, fmt.Errorf("unsupported tools manifest format/version")
		}
		recordedAlgorithm = strings.TrimSpace(manifest.SignatureAlgorithm)
	case "zot":
		var manifest types.ZotManifest
		if err := yaml.Unmarshal(inspection.Manifest, &manifest); err != nil {
			return nil, fmt.Errorf("parsing %s: %w", manifestName, err)
		}
		if manifest.Format != types.KodZotFormat || manifest.FormatVersion != types.KodZotFormatVersion {
			return nil, fmt.Errorf("unsupported Zot manifest format/version")
		}
		recordedAlgorithm = strings.TrimSpace(manifest.SignatureAlgorithm)
	default:
		return nil, fmt.Errorf("unsupported Kod archive kind %q", kind)
	}
	if recordedAlgorithm == "" {
		return nil, fmt.Errorf("%s is missing recorded signatureAlgorithm", manifestName)
	}
	normalized, err := supplychain.NormalizeSignatureAlgorithm(recordedAlgorithm)
	if err != nil {
		return nil, err
	}
	if normalized != signer.Tier {
		return nil, fmt.Errorf("%s records signature algorithm %q but signed archive statement tier is %q", manifestName, normalized, signer.Tier)
	}
	if len(inspection.Sumfile) == 0 {
		return nil, fmt.Errorf("%s archive is missing %s", kind, supplychain.SumfileName)
	}
	sumfile, err := supplychain.ParseSumfile(inspection.Sumfile)
	if err != nil {
		return nil, err
	}
	if _, err := supplychain.VerifySumfileAgainstRecords(sumfile, inspection.Records, false); err != nil {
		return nil, err
	}
	if inspection.SBOMPath == "" || len(inspection.SBOM) == 0 {
		return nil, fmt.Errorf("%s archive is missing an SBOM", kind)
	}
	sbomSigPath := archivePath + ".sbom.sig.json"
	sbomSigData, err := os.ReadFile(sbomSigPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("missing required SBOM signature sidecar %s", sbomSigPath)
		}
		return nil, err
	}
	sbomSigner, err := supplychain.VerifyEnvelopeWithSubjectForTier(sbomSigData, sha256HexString(inspection.SBOM), uint64(len(inspection.SBOM)), inspection.SBOMPath, supplychain.SubjectTypeSBOM, anchor, time.Now().UTC(), normalized)
	if err != nil {
		return nil, fmt.Errorf("SBOM signature verification failed: %w", err)
	}
	if sbomSigner.Identity != signer.Identity || sbomSigner.Tier != signer.Tier || sbomSigner.KeyIDP521 != signer.KeyIDP521 || sbomSigner.KeyIDP384 != signer.KeyIDP384 || sbomSigner.KeyIDMLDSA87 != signer.KeyIDMLDSA87 {
		return nil, fmt.Errorf("SBOM and archive signatures do not use the same signer identity/key set and algorithm")
	}
	if err := supplychain.ValidateSPDXSBOMForAlgorithm(inspection.SBOM, normalized); err != nil {
		return nil, fmt.Errorf("SBOM validation failed: %w", err)
	}
	return &ToolIntegrityResult{Kind: kind, KodSigned: true, Algorithm: normalized, Signer: signer}, nil
}

func sha256HexString(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
