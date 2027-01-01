/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kod/types"

	"gopkg.in/yaml.v3"
)

type CustomHintsFile struct {
	FileName string
	Contents []byte
	Hints    types.HintsFile
}

// DiscoverCustomHintsFiles finds chart-local hints files: kod-hints.yaml and any
// ordered kod-hints-*.yaml files alongside the chart's values.yaml.
func DiscoverCustomHintsFiles(chartFolder string) ([]string, error) {
	files := []string{}
	defaultPath := filepath.Join(chartFolder, "kod-hints.yaml")
	if info, err := os.Stat(defaultPath); err == nil && !info.IsDir() {
		files = append(files, defaultPath)
	}
	numbered, err := filepath.Glob(filepath.Join(chartFolder, "kod-hints-*.yaml"))
	if err != nil {
		return nil, err
	}
	sort.Strings(numbered)
	files = append(files, numbered...)
	return files, nil
}

// ParseCustomHints parses and validates a chart's kod-hints.yaml content.
func ParseCustomHints(contents []byte, chartDef types.HelmChart) (types.HintsFile, error) {
	hints := types.HintsFile{}
	if err := yaml.Unmarshal(contents, &hints); err != nil {
		return hints, fmt.Errorf("error parsing custom hints file: %w", err)
	}
	hints.ChartRef = types.HelmChartReference{Name: chartDef.Name, Version: chartDef.Version}
	for idx := range hints.Images {
		hint := &hints.Images[idx]
		hint.ParentPath = strings.TrimSpace(hint.ParentPath)
		hint.RegistryPath = strings.TrimSpace(hint.RegistryPath)
		hint.RepositoryPath = strings.TrimSpace(hint.RepositoryPath)
		hint.TagPath = strings.TrimSpace(hint.TagPath)
		hint.DigestPath = strings.TrimSpace(hint.DigestPath)
		hint.PackagedImage.Registry = strings.TrimSpace(hint.PackagedImage.Registry)
		hint.PackagedImage.Repository = strings.TrimSpace(hint.PackagedImage.Repository)
		hint.PackagedImage.Tag = strings.TrimSpace(hint.PackagedImage.Tag)
		hint.PackagedImage.Digest = strings.TrimSpace(hint.PackagedImage.Digest)
		if hint.RegistryPath == "" {
			return hints, fmt.Errorf("custom hints image %d (%q) is missing registryPath", idx+1, hint.ParentPath)
		}
		if hint.RepositoryPath == "" {
			return hints, fmt.Errorf("custom hints image %d (%q) is missing repositoryPath", idx+1, hint.ParentPath)
		}
		if hint.PackagedImage.Repository == "" {
			return hints, fmt.Errorf("custom hints image %d (%q) is missing packagedImage.repository", idx+1, hint.ParentPath)
		}
		if hint.PackagedImage.Registry == "" {
			hint.PackagedImage.Registry = "docker.io"
		}
		if hint.PackagedImage.Tag == "" {
			hint.PackagedImage.Tag = strings.TrimSpace(chartDef.AppVersion)
		}
		if hint.PackagedImage.Tag == "" {
			return hints, fmt.Errorf("custom hints image %d (%q) is missing packagedImage.tag and chart appVersion is empty", idx+1, hint.ParentPath)
		}
	}
	for idx := range hints.IgnoreImages {
		ignore := &hints.IgnoreImages[idx]
		ignore.Registry = strings.TrimSpace(ignore.Registry)
		ignore.Repository = strings.TrimSpace(ignore.Repository)
		ignore.Tag = strings.TrimSpace(ignore.Tag)
		ignore.Digest = strings.TrimSpace(ignore.Digest)
		if ignore.Registry == "" && ignore.Repository == "" {
			return hints, fmt.Errorf("custom hints ignoreImages entry %d must specify registry and/or repository", idx+1)
		}
	}
	return hints, nil
}

// LoadCustomHintsFiles loads all chart-local custom hints files and merges their declarations.
func LoadCustomHintsFiles(chartFolder string, chartDef types.HelmChart) (types.HintsFile, []CustomHintsFile, error) {
	merged := types.HintsFile{Format: types.KodHintsFormat, FormatVersion: types.KodHintsFormatVersion, ChartRef: types.HelmChartReference{Name: chartDef.Name, Version: chartDef.Version}}
	paths, err := DiscoverCustomHintsFiles(chartFolder)
	if err != nil {
		return merged, nil, err
	}
	loaded := make([]CustomHintsFile, 0, len(paths))
	for _, path := range paths {
		contents, err := os.ReadFile(path)
		if err != nil {
			return merged, loaded, fmt.Errorf("error reading custom hints file %s: %w", path, err)
		}
		hints, err := ParseCustomHints(contents, chartDef)
		if err != nil {
			return merged, loaded, fmt.Errorf("%s: %w", path, err)
		}
		loaded = append(loaded, CustomHintsFile{
			FileName: filepath.Base(path),
			Contents: contents,
			Hints:    hints,
		})
		merged.Images = append(merged.Images, hints.Images...)
		merged.ImagePullSecrets = append(merged.ImagePullSecrets, hints.ImagePullSecrets...)
		for _, ignore := range hints.IgnoreImages {
			if !containsContainerImage(merged.IgnoreImages, ignore) {
				merged.IgnoreImages = append(merged.IgnoreImages, ignore)
			}
		}
	}
	return merged, loaded, nil
}

// LoadCustomHintsFromPaths loads explicit custom hints files (for example from
// a .kodinfo or Helmfile chartKodinfo) and merges their declarations. A
// non-empty chartRef in a file must match the chart name/version.
func LoadCustomHintsFromPaths(paths []string, chartDef types.HelmChart) (types.HintsFile, []CustomHintsFile, error) {
	merged := types.HintsFile{Format: types.KodHintsFormat, FormatVersion: types.KodHintsFormatVersion, ChartRef: types.HelmChartReference{Name: chartDef.Name, Version: chartDef.Version}}
	loaded := make([]CustomHintsFile, 0, len(paths))
	for _, path := range paths {
		contents, err := os.ReadFile(path)
		if err != nil {
			return merged, loaded, fmt.Errorf("error reading custom hints file %s: %w", path, err)
		}
		raw := types.HintsFile{}
		if err := yaml.Unmarshal(contents, &raw); err != nil {
			return merged, loaded, fmt.Errorf("error parsing custom hints file %s: %w", path, err)
		}
		if raw.ChartRef.Name != "" && raw.ChartRef.Name != chartDef.Name {
			return merged, loaded, fmt.Errorf("custom hints file %s chartRef.name %q does not match chart name %q", path, raw.ChartRef.Name, chartDef.Name)
		}
		if raw.ChartRef.Version != "" && raw.ChartRef.Version != chartDef.Version {
			return merged, loaded, fmt.Errorf("custom hints file %s chartRef.version %q does not match chart version %q", path, raw.ChartRef.Version, chartDef.Version)
		}
		hints, err := ParseCustomHints(contents, chartDef)
		if err != nil {
			return merged, loaded, fmt.Errorf("%s: %w", path, err)
		}
		loaded = append(loaded, CustomHintsFile{FileName: filepath.Base(path), Contents: contents, Hints: hints})
		merged.Images = append(merged.Images, hints.Images...)
		merged.ImagePullSecrets = append(merged.ImagePullSecrets, hints.ImagePullSecrets...)
		for _, ignore := range hints.IgnoreImages {
			if !containsContainerImage(merged.IgnoreImages, ignore) {
				merged.IgnoreImages = append(merged.IgnoreImages, ignore)
			}
		}
	}
	return merged, loaded, nil
}

// CombineCustomHints merges two custom hints sets in order: first entries are
// applied before second entries (for example kodinfo hints before chart-local hints).
func CombineCustomHints(first, second types.HintsFile) types.HintsFile {
	combined := types.HintsFile{Format: types.KodHintsFormat, FormatVersion: types.KodHintsFormatVersion}
	combined.Images = append(combined.Images, first.Images...)
	combined.Images = append(combined.Images, second.Images...)
	combined.ImagePullSecrets = append(combined.ImagePullSecrets, first.ImagePullSecrets...)
	combined.ImagePullSecrets = append(combined.ImagePullSecrets, second.ImagePullSecrets...)
	for _, ignore := range first.IgnoreImages {
		if !containsContainerImage(combined.IgnoreImages, ignore) {
			combined.IgnoreImages = append(combined.IgnoreImages, ignore)
		}
	}
	for _, ignore := range second.IgnoreImages {
		if !containsContainerImage(combined.IgnoreImages, ignore) {
			combined.IgnoreImages = append(combined.IgnoreImages, ignore)
		}
	}
	return combined
}

func containsContainerImage(images []types.ContainerImage, candidate types.ContainerImage) bool {
	for _, image := range images {
		if containerImageKey(image) == containerImageKey(candidate) {
			return true
		}
	}
	return false
}

// MergeCustomHints appends custom image hints and image pull-secret hints to the
// discovered chart hints, preserving existing detection order.
func MergeCustomHints(hints *types.HintsFile, containers *[]types.ContainerImage, custom types.HintsFile) {
	for _, hint := range custom.Images {
		hints.Images = append(hints.Images, hint)
		*containers = append(*containers, hint.PackagedImage)
	}
	hints.ImagePullSecrets = append(hints.ImagePullSecrets, custom.ImagePullSecrets...)
	for _, ignore := range custom.IgnoreImages {
		if !containsContainerImage(hints.IgnoreImages, ignore) {
			hints.IgnoreImages = append(hints.IgnoreImages, ignore)
		}
	}
}

func containerImageMatchesIgnore(image types.ContainerImage, ignore types.ContainerImage) bool {
	if ignore.Registry != "" && ignore.Registry != image.Registry {
		return false
	}
	if ignore.Repository != "" && ignore.Repository != image.Repository {
		return false
	}
	if ignore.Tag != "" && ignore.Tag != image.Tag {
		return false
	}
	if ignore.Digest != "" && ignore.Digest != image.Digest {
		return false
	}
	return true
}

// IsContainerImageIgnored reports whether the image matches any explicit ignore entry.
func IsContainerImageIgnored(image types.ContainerImage, ignores []types.ContainerImage) bool {
	for _, ignore := range ignores {
		if containerImageMatchesIgnore(image, ignore) {
			return true
		}
	}
	return false
}

func FilterIgnoredContainerImages(containers []types.ContainerImage, ignores []types.ContainerImage) []types.ContainerImage {
	if len(ignores) == 0 {
		return containers
	}
	filtered := make([]types.ContainerImage, 0, len(containers))
	for _, container := range containers {
		if !IsContainerImageIgnored(container, ignores) {
			filtered = append(filtered, container)
		}
	}
	return filtered
}

func FilterIgnoredContainerImageHints(hints []types.ContainerImageHint, ignores []types.ContainerImage) []types.ContainerImageHint {
	if len(ignores) == 0 {
		return hints
	}
	filtered := make([]types.ContainerImageHint, 0, len(hints))
	for _, hint := range hints {
		if !IsContainerImageIgnored(hint.PackagedImage, ignores) {
			filtered = append(filtered, hint)
		}
	}
	return filtered
}

// FilterIgnoredImagesInResult recursively removes ignored images from every result node.
func FilterIgnoredImagesInResult(result *types.HelmChartProcessingResult, ignores []types.ContainerImage) {
	if len(ignores) == 0 || result == nil {
		return
	}
	result.Containers = FilterIgnoredContainerImages(result.Containers, ignores)
	result.HintsFile.Images = FilterIgnoredContainerImageHints(result.HintsFile.Images, ignores)
	for idx := range result.Children {
		FilterIgnoredImagesInResult(&result.Children[idx], ignores)
	}
}

// CopyCustomHintsFilesToPackage records the source custom hints files in the
// package charts folder as CHART-CHARTVER-hints-00N.yaml.
func CopyCustomHintsFilesToPackage(rootPackageFolder string, chartAndVersion string, files []CustomHintsFile) error {
	chartsDir := filepath.Join(rootPackageFolder, "charts")
	if err := os.MkdirAll(chartsDir, os.ModePerm); err != nil {
		return err
	}
	for idx, file := range files {
		target := filepath.Join(chartsDir, fmt.Sprintf("%s-hints-%03d.yaml", chartAndVersion, idx+1))
		if err := os.WriteFile(target, file.Contents, 0o644); err != nil {
			return err
		}
	}
	return nil
}
