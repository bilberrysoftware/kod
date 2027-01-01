/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package cmd

import (
	"fmt"
	"os"
	"strings"
	"time"

	"kod/internal"
	"kod/internal/supplychain"
	"kod/types"
)

func sbomComponentsForContainers(containers []types.ContainerImage) []supplychain.SBOMComponent {
	components := make([]supplychain.SBOMComponent, 0, len(containers))
	for _, ctr := range containers {
		version := strings.TrimSpace(ctr.Tag)
		if version == "" {
			version = "NOASSERTION"
		}
		digest := strings.TrimSpace(ctr.Digest)
		comment := "knownUnknown=supplier,licence"
		if digest != "" {
			comment = "digest=" + digest + "; knownUnknown=supplier,licence"
		}
		if ctr.RequestedTag != "" {
			comment = "requestedTag=" + ctr.RequestedTag + "; " + comment
		}
		if ctr.AliasTag != "" {
			comment = "aliasTag=" + ctr.AliasTag + "; " + comment
		}
		if ctr.LatestResolution != "" {
			comment = "latestResolution=" + ctr.LatestResolution + "; " + comment
		}
		purl := "pkg:oci/" + strings.ReplaceAll(strings.TrimPrefix(ctr.Repository, "/"), "/", "%2F") + "@" + version
		if digest != "" {
			purl = "pkg:oci/" + strings.ReplaceAll(strings.TrimPrefix(ctr.Repository, "/"), "/", "%2F") + "@" + digest
		}
		if strings.TrimSpace(ctr.Registry) != "" {
			purl += "?repository_url=" + ctr.Registry
		}
		checksum := ""
		if strings.HasPrefix(digest, "sha256:") && len(digest) == len("sha256:")+64 {
			checksum = strings.TrimPrefix(digest, "sha256:")
		}
		components = append(components, supplychain.SBOMComponent{
			Kind:    "container",
			Name:    ctr.Repository,
			Version: version,
			PURL:    purl,
			SHA256:  checksum,
			Comment: comment,
		})
	}
	return components
}

func sbomComponentsForHelmfileCharts(charts []types.HelmfileChart) []supplychain.SBOMComponent {
	components := make([]supplychain.SBOMComponent, 0, len(charts))
	for _, chart := range charts {
		components = append(components, supplychain.SBOMComponent{
			Kind:    "chart",
			Name:    chart.Name,
			Version: chart.Version,
			PURL:    "pkg:helm/" + chart.Name + "@" + chart.Version,
			Comment: "knownUnknown=supplier,licence",
		})
	}
	return components
}

func writePackageSBOM(root, name, packageVersion, pkgType, platform, generationContext, signatureAlgorithm string, components []supplychain.SBOMComponent, knownUnknowns []string) (string, []byte, error) {
	if root == "" || name == "" || packageVersion == "" {
		return "", nil, fmt.Errorf("SBOM generation requires root, package name and version")
	}
	return supplychain.WriteSPDXSBOM(root, supplychain.SBOMInput{
		Name:               name,
		Version:            packageVersion,
		Platform:           platform,
		PackageType:        pkgType,
		GenerationContext:  generationContext,
		ToolVersion:        version,
		SignatureAlgorithm: signatureAlgorithm,
		Components:         components,
		KnownUnknowns:      knownUnknowns,
	})
}

func signingTimestamp() time.Time { return time.Now().UTC() }

func verifyPackageForCommand(path string) error {
	if _, err := supplychain.VerifyArchive(path, supplychain.VerifyOptions{TrustAnchorPath: trustAnchorPath}); err != nil {
		return err
	}
	return nil
}

func signPackageArtifacts(archivePath, sbomPath string, sbomBytes []byte, keys *supplychain.SigningKeys) error {
	if keys == nil {
		return fmt.Errorf("signing keys are required")
	}
	return supplychain.SignArchiveArtifacts(archivePath, sbomPath, sbomBytes, keys, signingTimestamp())
}

func createSignedOCIWrapper(packagePath, outputPath, targetArch string, keys *supplychain.SigningKeys, sbomPath string, sbomBytes []byte) (internal.OCIPackResult, error) {
	result, err := internal.PackOCIFromKodpkg(packagePath, outputPath, internal.OCIPackOptions{
		Architecture:       targetArch,
		ArchitectureSource: "package",
		CreatorVersion:     version,
		PlatformFilename:   true,
	})
	if err != nil {
		return result, err
	}
	if err := signPackageArtifacts(result.OutputPath, sbomPath, sbomBytes, keys); err != nil {
		_ = os.Remove(result.OutputPath)
		_ = os.Remove(result.OutputPath + ".sha256")
		_ = os.Remove(result.OutputPath + ".sig.json")
		_ = os.Remove(result.OutputPath + ".sbom.sig.json")
		return result, fmt.Errorf("signing OCI wrapper: %w", err)
	}
	return result, nil
}
