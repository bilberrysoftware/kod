/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"strings"

	"kod/types"
)

// ValidateKodAppMetadata validates the minimal kod-app.yaml metadata delta.
func ValidateKodAppMetadata(manifest *types.KodAppMetadata) error {
	if manifest == nil {
		return fmt.Errorf("kod-app.yaml manifest is nil")
	}
	if manifest.Format != types.KodAppFormat {
		return fmt.Errorf("unsupported kod-app format %q", manifest.Format)
	}
	if manifest.FormatVersion != types.KodAppFormatVersion {
		return fmt.Errorf("unsupported kod-app formatVersion %q", manifest.FormatVersion)
	}
	if _, err := normalizeArchitecture(manifest.Arch); err != nil {
		return fmt.Errorf("kod-app.yaml has invalid arch %q: %w", manifest.Arch, err)
	}
	if strings.TrimSpace(manifest.Created) == "" {
		return fmt.Errorf("kod-app.yaml is missing created timestamp")
	}
	if strings.TrimSpace(manifest.Creator.Name) == "" || strings.TrimSpace(manifest.Creator.Version) == "" {
		return fmt.Errorf("kod-app.yaml is missing creator name or version")
	}
	if !validKodPackageLocalFilename(manifest.Package.Filename) {
		return fmt.Errorf("kod-app.yaml has invalid package.filename %q", manifest.Package.Filename)
	}
	if strings.TrimSpace(manifest.Package.FormatVersion) == "" {
		return fmt.Errorf("kod-app.yaml is missing package.formatVersion")
	}
	if !kodAppDigestPattern.MatchString(manifest.Package.SHA256) {
		return fmt.Errorf("kod-app.yaml has invalid package.sha256 %q", manifest.Package.SHA256)
	}
	host := strings.TrimSpace(manifest.Registry.Host)
	if host == "" || strings.Contains(host, "://") || strings.ContainsAny(host, "@/\\") {
		return fmt.Errorf("kod-app.yaml has invalid registry.host %q", manifest.Registry.Host)
	}
	project := strings.TrimSpace(manifest.Registry.Project)
	if project == "" || strings.HasPrefix(project, "/") || strings.HasSuffix(project, "/") || strings.Contains(project, "..") || strings.Contains(project, `\`) {
		return fmt.Errorf("kod-app.yaml has invalid registry.project %q", manifest.Registry.Project)
	}
	if manifest.Values.File != "kod-values.yaml" {
		return fmt.Errorf("kod-app.yaml has unsupported values.file %q", manifest.Values.File)
	}
	if manifest.Wrapper != nil {
		wrapper := manifest.Wrapper
		if !validKodPackageLocalFilename(wrapper.Filename) {
			return fmt.Errorf("kod-app.yaml has invalid wrapper.filename %q", wrapper.Filename)
		}
		if !kodAppDigestPattern.MatchString(wrapper.ManifestDigest) {
			return fmt.Errorf("kod-app.yaml has invalid wrapper.manifestDigest %q", wrapper.ManifestDigest)
		}
		if !kodAppDigestPattern.MatchString(wrapper.KodpkgLayerDigest) {
			return fmt.Errorf("kod-app.yaml has invalid wrapper.kodpkgLayerDigest %q", wrapper.KodpkgLayerDigest)
		}
		if wrapper.KodpkgLayerDigest != manifest.Package.SHA256 {
			return fmt.Errorf("kod-app.yaml wrapper.kodpkgLayerDigest %q does not match package.sha256 %q", wrapper.KodpkgLayerDigest, manifest.Package.SHA256)
		}
	}
	return nil
}

// ValidateKodAppMetadataAgainstPackage checks arch and source package
// metadata consistency between minimal kod-app.yaml metadata and the preserved
// kod-package.yaml copy.
func ValidateKodAppMetadataAgainstPackage(manifest *types.KodAppMetadata, pkg *types.Package) error {
	if manifest == nil || pkg == nil {
		return fmt.Errorf("kod-app.yaml metadata and kod-package.yaml must both be provided")
	}
	NormalisePackageMetadata(pkg)
	if strings.TrimSpace(manifest.Arch) == "" {
		manifest.Arch = pkg.Arch
	}
	NormaliseKodAppMetadata(manifest)
	if err := ValidateKodAppMetadata(manifest); err != nil {
		return err
	}
	if err := ValidatePackageMetadata(pkg); err != nil {
		return err
	}
	if manifest.Arch != pkg.Arch {
		return fmt.Errorf("kod-app.yaml arch %q does not match kod-package.yaml arch %q", manifest.Arch, pkg.Arch)
	}
	if manifest.Package.FormatVersion != pkg.FormatVersion {
		return fmt.Errorf("kod-app.yaml package.formatVersion %q does not match kod-package.yaml formatVersion %q", manifest.Package.FormatVersion, pkg.FormatVersion)
	}
	return nil
}
