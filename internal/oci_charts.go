/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package internal

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"

	"kod/types"

	"gopkg.in/yaml.v3"
)

const (
	// DefaultHelmChartProject is the default repository path for Helm chart
	// OCI artefacts stored and consumed by Kod.
	DefaultHelmChartProject = "kod/charts"
	maximumKodOCiChartsSize = 1024 * 1024
)

var ociArchiveSHA256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// SingleChartKey returns the chart key used for a single Helm chart package.
func SingleChartKey(pkg *types.Package) string {
	if pkg == nil {
		return ""
	}
	return pkg.Name + "-" + pkg.Version
}

func packageChartExpectations(pkg *types.Package) (map[string]types.KodOCiChart, error) {
	if pkg == nil {
		return nil, fmt.Errorf("package metadata is required")
	}
	NormalisePackageMetadata(pkg)
	expected := map[string]types.KodOCiChart{}
	if pkg.Helmfile != nil {
		for _, chart := range pkg.Helmfile.Charts {
			key := strings.TrimSpace(chart.Key)
			if key == "" {
				return nil, fmt.Errorf("helmfile chart metadata has an empty chart key")
			}
			if _, dup := expected[key]; dup {
				return nil, fmt.Errorf("helmfile chart metadata has duplicate chart key %q", key)
			}
			expected[key] = types.KodOCiChart{Key: key, Name: strings.TrimSpace(chart.Name), Version: strings.TrimSpace(chart.Version)}
		}
		return expected, nil
	}
	if pkg.Type != "helm" {
		return nil, fmt.Errorf("package type %q does not contain Helm charts", pkg.Type)
	}
	key := SingleChartKey(pkg)
	expected[key] = types.KodOCiChart{Key: key, Name: strings.TrimSpace(pkg.Name), Version: strings.TrimSpace(pkg.Version)}
	return expected, nil
}

func validateOCIRepositoryPath(value, label string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fmt.Errorf("%s is required", label)
	}
	if trimmed != value || strings.HasPrefix(trimmed, "/") || strings.HasSuffix(trimmed, "/") {
		return fmt.Errorf("%s %q must not have leading/trailing whitespace or slashes", label, value)
	}
	if strings.ContainsAny(trimmed, `\?#@`) || strings.Contains(trimmed, "..") || strings.Contains(trimmed, "://") {
		return fmt.Errorf("%s %q is invalid", label, value)
	}
	for _, segment := range strings.Split(trimmed, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("%s %q contains an invalid path segment", label, value)
		}
	}
	return nil
}

// ValidateKodOCiCharts checks an optional kod-oci-charts.yaml document against
// the package chart metadata. A document must list every packaged chart once.
func ValidateKodOCiCharts(doc *types.KodOCiCharts, pkg *types.Package) error {
	if doc == nil {
		return fmt.Errorf("kod-oci-charts metadata is nil")
	}
	if doc.Format != types.KodOCiChartsFormat {
		return fmt.Errorf("kod-oci-charts format %q is not %q", doc.Format, types.KodOCiChartsFormat)
	}
	if doc.FormatVersion != types.KodOCiChartsFormatVersion {
		return fmt.Errorf("kod-oci-charts formatVersion %q is not %q", doc.FormatVersion, types.KodOCiChartsFormatVersion)
	}
	host := strings.TrimSpace(doc.Registry.Host)
	if host == "" || host != doc.Registry.Host || strings.ContainsAny(host, "@/\\?#") || strings.Contains(host, "://") || strings.ContainsAny(host, " \t\r\n") {
		return fmt.Errorf("kod-oci-charts registry.host %q is invalid", doc.Registry.Host)
	}
	if err := validateOCIRepositoryPath(doc.Registry.HelmProject, "kod-oci-charts registry.helmProject"); err != nil {
		return err
	}
	expected, err := packageChartExpectations(pkg)
	if err != nil {
		return err
	}
	if len(doc.Charts) == 0 {
		return fmt.Errorf("kod-oci-charts charts list is empty")
	}
	seen := map[string]struct{}{}
	for idx, chart := range doc.Charts {
		key := strings.TrimSpace(chart.Key)
		if key == "" || key != chart.Key {
			return fmt.Errorf("kod-oci-charts charts[%d].key is invalid", idx)
		}
		if _, dup := seen[key]; dup {
			return fmt.Errorf("kod-oci-charts contains duplicate chart key %q", key)
		}
		seen[key] = struct{}{}
		want, ok := expected[key]
		if !ok {
			return fmt.Errorf("kod-oci-charts chart key %q is not present in the package", key)
		}
		if strings.TrimSpace(chart.Name) != want.Name || strings.TrimSpace(chart.Version) != want.Version {
			return fmt.Errorf("kod-oci-charts chart %q name/version does not match package metadata", key)
		}
		ref := strings.TrimSpace(chart.Ref)
		parsed, parseErr := url.Parse(ref)
		if parseErr != nil || parsed.Scheme != "oci" || parsed.User != nil || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" || strings.Contains(ref, "@") {
			return fmt.Errorf("kod-oci-charts chart %q ref %q must be an oci:// registry reference without credentials, query or fragment", key, chart.Ref)
		}
		wantPath := "/" + doc.Registry.HelmProject + "/" + want.Name
		if parsed.Host != host || parsed.Path != wantPath {
			return fmt.Errorf("kod-oci-charts chart %q ref %q must be oci://%s%s", key, chart.Ref, host, wantPath)
		}
		if chart.ManifestDigest != "" && !kodAppDigestPattern.MatchString(chart.ManifestDigest) {
			return fmt.Errorf("kod-oci-charts chart %q has invalid manifestDigest %q", key, chart.ManifestDigest)
		}
		if chart.ArchiveSHA256 != "" && !ociArchiveSHA256Pattern.MatchString(chart.ArchiveSHA256) {
			return fmt.Errorf("kod-oci-charts chart %q has invalid archiveSHA256 %q", key, chart.ArchiveSHA256)
		}
	}
	for key := range expected {
		if _, ok := seen[key]; !ok {
			return fmt.Errorf("kod-oci-charts is missing chart key %q", key)
		}
	}
	return nil
}

// ParseKodOCiCharts parses and strictly validates optional chart OCI metadata.
// A missing file returns (nil, nil).
func ParseKodOCiCharts(path string, pkg *types.Package) (*types.KodOCiCharts, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading kod-oci-charts metadata: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("kod-oci-charts metadata %q is not a regular file", path)
	}
	if info.Size() > maximumKodOCiChartsSize {
		return nil, fmt.Errorf("kod-oci-charts metadata is too large (%d bytes; limit %d)", info.Size(), maximumKodOCiChartsSize)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading kod-oci-charts metadata: %w", err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	doc := types.KodOCiCharts{}
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("invalid kod-oci-charts metadata: %w", err)
	}
	var extra interface{}
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("invalid kod-oci-charts metadata: %w", err)
		}
		return nil, fmt.Errorf("invalid kod-oci-charts metadata: multiple YAML documents are not supported")
	}
	if err := ValidateKodOCiCharts(&doc, pkg); err != nil {
		return nil, err
	}
	return &doc, nil
}

// ParseKodOCiChartsMap returns chart key to entry for deploy lookups.
func ParseKodOCiChartsMap(path string, pkg *types.Package) (map[string]types.KodOCiChart, error) {
	doc, err := ParseKodOCiCharts(path, pkg)
	if err != nil || doc == nil {
		return nil, err
	}
	result := make(map[string]types.KodOCiChart, len(doc.Charts))
	for _, chart := range doc.Charts {
		result[chart.Key] = chart
	}
	return result, nil
}
