/*
Copyright © 2026 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"runtime"
	"strings"

	"kod/types"
)

// NormalisePackageMetadata fills legacy format defaults for kod-package.yaml.
func NormalisePackageMetadata(pkg *types.Package) {
	if pkg == nil {
		return
	}
	if strings.TrimSpace(pkg.Format) == "" || pkg.Format == "kodpkg" {
		pkg.Format = types.KodpkgFormat
	}
	if strings.TrimSpace(pkg.FormatVersion) == "" {
		pkg.FormatVersion = types.KodpkgLegacyFormatVersion
	}
	if strings.TrimSpace(pkg.Arch) == "" {
		pkg.Arch = runtime.GOARCH
	} else if normalized, err := normalizeArchitecture(pkg.Arch); err == nil {
		pkg.Arch = normalized
	}
}

// ValidatePackageMetadata validates kod-package.yaml format metadata.
func ValidatePackageMetadata(pkg *types.Package) error {
	if pkg == nil {
		return fmt.Errorf("kod-package metadata is nil")
	}
	if pkg.Format != types.KodpkgFormat {
		return fmt.Errorf("unsupported kod-package format %q", pkg.Format)
	}
	if pkg.FormatVersion != types.KodpkgFormatVersion && pkg.FormatVersion != types.KodpkgLegacyFormatVersion {
		return fmt.Errorf("unsupported kod-package formatVersion %q", pkg.FormatVersion)
	}
	if _, err := normalizeArchitecture(pkg.Arch); err != nil {
		return fmt.Errorf("invalid kod-package arch %q: %w", pkg.Arch, err)
	}
	return nil
}

// NormaliseHintsMetadata fills legacy format defaults for chart hints files.
func NormaliseHintsMetadata(hints *types.HintsFile) {
	if hints == nil {
		return
	}
	if strings.TrimSpace(hints.Format) == "" {
		hints.Format = types.KodHintsFormat
	}
	if strings.TrimSpace(hints.FormatVersion) == "" {
		hints.FormatVersion = types.KodHintsFormatVersion
	}
}

// ValidateHintsMetadata validates generated chart hints format metadata.
func ValidateHintsMetadata(hints *types.HintsFile) error {
	if hints == nil {
		return fmt.Errorf("kod-hints metadata is nil")
	}
	if hints.Format != types.KodHintsFormat {
		return fmt.Errorf("unsupported kod-hints format %q", hints.Format)
	}
	if hints.FormatVersion != types.KodHintsFormatVersion {
		return fmt.Errorf("unsupported kod-hints formatVersion %q", hints.FormatVersion)
	}
	return nil
}

// NormaliseComplianceReportMetadata fills legacy format defaults for compliance reports.
func NormaliseComplianceReportMetadata(report *types.ComplianceReport) {
	if report == nil {
		return
	}
	if strings.TrimSpace(report.Format) == "" {
		report.Format = types.KodComplianceReportFormat
	}
	if strings.TrimSpace(report.FormatVersion) == "" {
		report.FormatVersion = types.KodComplianceReportFormatVersion
	}
}

// ValidateComplianceReportMetadata validates compliance report format metadata.
func ValidateComplianceReportMetadata(report *types.ComplianceReport) error {
	if report == nil {
		return fmt.Errorf("kod-compliance-report metadata is nil")
	}
	if report.Format != types.KodComplianceReportFormat {
		return fmt.Errorf("unsupported kod-compliance-report format %q", report.Format)
	}
	if report.FormatVersion != types.KodComplianceReportFormatVersion {
		return fmt.Errorf("unsupported kod-compliance-report formatVersion %q", report.FormatVersion)
	}
	return nil
}

// NormaliseKodPackageLocalMetadata fills legacy format defaults for local overlays.
func NormaliseKodPackageLocalMetadata(local *types.KodPackageLocal) {
	if local == nil {
		return
	}
	if strings.TrimSpace(local.Format) == "" {
		local.Format = types.KodPackageLocalFormat
	}
	if strings.TrimSpace(local.FormatVersion) == "" {
		local.FormatVersion = types.KodPackageLocalFormatVersion
	}
	if strings.TrimSpace(local.Arch) == "" {
		local.Arch = runtime.GOARCH
	} else if normalized, err := normalizeArchitecture(local.Arch); err == nil {
		local.Arch = normalized
	}
}

// NormaliseKodAppMetadata fills legacy format defaults for minimal kod-app.yaml metadata.
func NormaliseKodAppMetadata(meta *types.KodAppMetadata) {
	if meta == nil {
		return
	}
	if strings.TrimSpace(meta.Format) == "" || meta.Format == "kodapp" {
		meta.Format = types.KodAppFormat
	}
	if strings.TrimSpace(meta.FormatVersion) == "" {
		meta.FormatVersion = types.KodAppFormatVersion
	}
	if strings.TrimSpace(meta.Arch) == "" {
		meta.Arch = runtime.GOARCH
	} else if normalized, err := normalizeArchitecture(meta.Arch); err == nil {
		meta.Arch = normalized
	}
}

// NormaliseKodAppManifest fills legacy format defaults for the current runtime kod-app.yaml.
func NormaliseKodAppManifest(manifest *types.KodAppManifest) {
	if manifest == nil {
		return
	}
	if strings.TrimSpace(manifest.Format) == "" || manifest.Format == "kodapp" {
		manifest.Format = types.KodAppFormat
	}
	if strings.TrimSpace(manifest.FormatVersion) == "" {
		manifest.FormatVersion = types.KodAppFormatVersion
	}
}
