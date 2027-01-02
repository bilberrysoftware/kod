/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"os"
	"path/filepath"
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
	for idx, container := range pkg.Containers {
		if _, err := NormalizeContainerImageFormat(container.ImageFormat); err != nil {
			return fmt.Errorf("invalid kod-package container %d imageFormat %q: %w", idx+1, container.ImageFormat, err)
		}
	}
	if pkg.Type == "helmfile" {
		if pkg.Deploy == nil {
			return fmt.Errorf("helmfile package is missing deploy.list")
		}
		if err := validateHelmfilePackageMetadata(pkg); err != nil {
			return err
		}
	} else if pkg.Deploy != nil {
		if err := validateSingleChartDeployList(pkg); err != nil {
			return err
		}
	}
	if pkg.Deploy != nil {
		if err := validateDeployListEntries(pkg); err != nil {
			return err
		}
	}
	return nil
}

func validateDeployListEntries(pkg *types.Package) error {
	if pkg.Deploy == nil {
		return nil
	}
	if len(pkg.Deploy.List) == 0 {
		return fmt.Errorf("deploy.list must not be empty")
	}
	seenNames := map[string]struct{}{}
	for idx, entry := range pkg.Deploy.List {
		if strings.TrimSpace(entry.Name) == "" || strings.TrimSpace(entry.Chart) == "" || strings.TrimSpace(entry.Version) == "" {
			return fmt.Errorf("deploy.list entry %d requires name, chart and version", idx+1)
		}
		if _, exists := seenNames[entry.Name]; exists {
			return fmt.Errorf("deploy.list entry %d duplicates release name %q", idx+1, entry.Name)
		}
		seenNames[entry.Name] = struct{}{}
		if pkg.Type == "helmfile" {
			if !isSafeRelativePath(entry.Chart) || strings.Contains(entry.Chart, "/") {
				return fmt.Errorf("deploy.list entry %q has invalid chart key %q", entry.Name, entry.Chart)
			}
		}
	}
	if pkg.Type != "helmfile" {
		return validateSingleChartDeployList(pkg)
	}
	if pkg.Helmfile == nil {
		return fmt.Errorf("helmfile package is missing helmfile metadata")
	}
	if len(pkg.Deploy.List) != len(pkg.Helmfile.Releases) {
		return fmt.Errorf("deploy.list has %d entries but helmfile.releases has %d", len(pkg.Deploy.List), len(pkg.Helmfile.Releases))
	}
	chartByKey := map[string]types.HelmfileChart{}
	for _, chart := range pkg.Helmfile.Charts {
		chartByKey[chart.Key] = chart
	}
	for idx, entry := range pkg.Deploy.List {
		release := pkg.Helmfile.Releases[idx]
		if entry.Name != release.Name {
			return fmt.Errorf("deploy.list entry %d name %q does not match Helmfile release %q (order must match Helmfile releases)", idx+1, entry.Name, release.Name)
		}
		if entry.Namespace != release.Namespace {
			return fmt.Errorf("deploy.list entry %q namespace %q does not match Helmfile release namespace %q", entry.Name, entry.Namespace, release.Namespace)
		}
		if entry.Chart != release.ChartKey {
			return fmt.Errorf("deploy.list entry %q chart %q does not match Helmfile release chart key %q", entry.Name, entry.Chart, release.ChartKey)
		}
		if entry.Version != release.ChartVersion {
			return fmt.Errorf("deploy.list entry %q version %q does not match packaged chart version %q", entry.Name, entry.Version, release.ChartVersion)
		}
		chart, exists := chartByKey[entry.Chart]
		if !exists {
			return fmt.Errorf("deploy.list entry %q references unknown packaged chart %q", entry.Name, entry.Chart)
		}
		if chart.Version != entry.Version {
			return fmt.Errorf("deploy.list entry %q version %q does not match packaged chart %q version %q", entry.Name, entry.Version, chart.Key, chart.Version)
		}
	}
	return nil
}

func validateSingleChartDeployList(pkg *types.Package) error {
	if pkg.Deploy == nil {
		return nil
	}
	if len(pkg.Deploy.List) != 1 {
		return fmt.Errorf("single-chart packages may only specify one deploy.list entry")
	}
	entry := pkg.Deploy.List[0]
	if entry.Name != pkg.Name || entry.Chart != pkg.Name+"-"+pkg.Version || entry.Version != pkg.Version || entry.Namespace != "" {
		return fmt.Errorf("single-chart deploy.list entry must match package name, chart key, version and have an empty namespace")
	}
	return nil
}

// ValidateHelmfilePackageFiles checks packaged chart, values and preserved
// Helmfile files exist before image copy or Helmfile deployment side effects.
func ValidateHelmfilePackageFiles(tmpFolder string, pkg *types.Package) error {
	if pkg == nil || pkg.Type != "helmfile" || pkg.Helmfile == nil {
		return nil
	}
	if pkg.Deploy == nil || len(pkg.Deploy.List) == 0 {
		return fmt.Errorf("helmfile package is missing deploy.list")
	}
	helmfilePath := filepath.Join(tmpFolder, filepath.FromSlash(pkg.Helmfile.File))
	if info, err := os.Stat(helmfilePath); err != nil || info.IsDir() {
		return fmt.Errorf("preserved Helmfile %q is missing from the package", pkg.Helmfile.File)
	}
	for _, chart := range pkg.Helmfile.Charts {
		chartPath := filepath.Join(tmpFolder, "charts", chart.Key, "Chart.yaml")
		if info, err := os.Stat(chartPath); err != nil || info.IsDir() {
			return fmt.Errorf("packaged chart %q is missing from charts/%s", chart.Key, chart.Key)
		}
	}
	releaseNames := map[string]struct{}{}
	for _, release := range pkg.Helmfile.Releases {
		releaseNames[release.Name] = struct{}{}
		for _, relValue := range release.Values {
			if !isSafeRelativePath(relValue) {
				return fmt.Errorf("release %q has unsafe values path %q", release.Name, relValue)
			}
			valuePath := filepath.Join(tmpFolder, filepath.FromSlash(relValue))
			if info, err := os.Stat(valuePath); err != nil || info.IsDir() {
				return fmt.Errorf("release %q values file %q is missing from the package", release.Name, relValue)
			}
		}
	}
	for _, entry := range pkg.Deploy.List {
		if _, ok := releaseNames[entry.Name]; !ok {
			return fmt.Errorf("deploy.list entry %q has no matching Helmfile release", entry.Name)
		}
		chartPath := filepath.Join(tmpFolder, "charts", entry.Chart, "Chart.yaml")
		if info, err := os.Stat(chartPath); err != nil || info.IsDir() {
			return fmt.Errorf("deploy.list entry %q chart %q is missing from the package", entry.Name, entry.Chart)
		}
	}
	return nil
}

func validateHelmfilePackageMetadata(pkg *types.Package) error {
	if pkg.Helmfile == nil {
		return fmt.Errorf("helmfile package is missing helmfile metadata")
	}
	if !isSafeRelativePath(pkg.Helmfile.File) {
		return fmt.Errorf("helmfile metadata file %q is not a safe relative path", pkg.Helmfile.File)
	}
	if len(pkg.Helmfile.Charts) == 0 {
		return fmt.Errorf("helmfile metadata has no packaged charts")
	}
	chartKeys := map[string]struct{}{}
	for idx, chart := range pkg.Helmfile.Charts {
		if !validKodAppPathSegment(chart.Key) || strings.TrimSpace(chart.Name) == "" || strings.TrimSpace(chart.Version) == "" {
			return fmt.Errorf("helmfile chart %d has invalid key, name or version", idx+1)
		}
		if _, exists := chartKeys[chart.Key]; exists {
			return fmt.Errorf("helmfile chart key %q is duplicated", chart.Key)
		}
		chartKeys[chart.Key] = struct{}{}
	}
	if len(pkg.Helmfile.Releases) == 0 {
		return fmt.Errorf("helmfile metadata has no releases")
	}
	releaseNames := map[string]struct{}{}
	for idx, release := range pkg.Helmfile.Releases {
		if strings.TrimSpace(release.Name) == "" {
			return fmt.Errorf("helmfile release %d is missing a name", idx+1)
		}
		if _, exists := releaseNames[release.Name]; exists {
			return fmt.Errorf("helmfile release name %q is duplicated", release.Name)
		}
		releaseNames[release.Name] = struct{}{}
		if _, ok := chartKeys[release.ChartKey]; !ok {
			return fmt.Errorf("helmfile release %q references unknown chart key %q", release.Name, release.ChartKey)
		}
		for _, valuePath := range release.Values {
			if !validKodAppPathSegment(valuePath) && !isSafeRelativePath(valuePath) {
				return fmt.Errorf("helmfile release %q has unsafe values path %q", release.Name, valuePath)
			}
		}
	}
	return nil
}

func isSafeRelativePath(value string) bool {
	if value == "" || strings.HasPrefix(value, "/") || strings.HasPrefix(value, `\`) || strings.Contains(value, `\`) || strings.Contains(value, "..") {
		return false
	}
	clean := filepath.ToSlash(filepath.Clean(value))
	return clean != "." && clean != ".." && !strings.HasPrefix(clean, "../")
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
