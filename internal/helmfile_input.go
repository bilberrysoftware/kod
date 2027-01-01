/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type HelmfileRepository struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

type HelmfileReleaseInput struct {
	Name            string        `yaml:"name"`
	Namespace       string        `yaml:"namespace,omitempty"`
	CreateNamespace bool          `yaml:"createNamespace,omitempty"`
	Chart           string        `yaml:"chart"`
	Version         string        `yaml:"version,omitempty"`
	Values          []interface{} `yaml:"values,omitempty"`
}

type HelmfileInput struct {
	Repositories []HelmfileRepository   `yaml:"repositories,omitempty"`
	Releases     []HelmfileReleaseInput `yaml:"releases"`
}

// IsHelmfileInput reports whether path looks like a local Helmfile YAML file.
func IsHelmfileInput(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".gotmpl") {
		return true
	}
	if !strings.HasSuffix(lower, ".yaml") && !strings.HasSuffix(lower, ".yml") {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	raw := map[string]interface{}{}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return false
	}
	// A local Helmfile may be a root containing only local sub-Helmfiles, bases,
	// environments, release templates or default-inheritance declarations; the
	// resolved Helmfile packaging path validates the resulting tree in full.
	for _, key := range []string{"releases", "helmfiles", "bases", "environments", "templates", "defaultInherit"} {
		if _, exists := raw[key]; exists {
			return true
		}
	}
	return false
}

// ParseHelmfileInput loads and validates a static local Helmfile.
func ParseHelmfileInput(path string) (HelmfileInput, error) {
	result := HelmfileInput{}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return result, fmt.Errorf("failed to resolve Helmfile path: %w", err)
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return result, fmt.Errorf("Helmfile %q does not exist: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return result, fmt.Errorf("Helmfile %q is not a regular file", path)
	}
	if strings.HasSuffix(strings.ToLower(absPath), ".gotmpl") {
		return result, fmt.Errorf("templated Helmfile %q is not supported in this sprint; provide a static helmfile.yaml", path)
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return result, fmt.Errorf("failed to read Helmfile %q: %w", path, err)
	}
	raw := map[string]interface{}{}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return result, fmt.Errorf("failed to parse Helmfile %q: %w", path, err)
	}
	for _, unsupported := range []string{"bases", "environments", "templates", "hooks"} {
		if _, exists := raw[unsupported]; exists {
			return result, fmt.Errorf("Helmfile %q uses unsupported construct %q in this sprint", path, unsupported)
		}
	}
	if err := yaml.Unmarshal(data, &result); err != nil {
		return result, fmt.Errorf("failed to parse Helmfile %q: %w", path, err)
	}
	if len(result.Releases) == 0 {
		return result, fmt.Errorf("Helmfile %q has no releases", path)
	}
	repoNames := map[string]string{}
	for idx, repo := range result.Repositories {
		name := strings.TrimSpace(repo.Name)
		url := strings.TrimSpace(repo.URL)
		if name == "" || url == "" {
			return result, fmt.Errorf("Helmfile repository %d requires name and url", idx+1)
		}
		if _, exists := repoNames[name]; exists {
			return result, fmt.Errorf("Helmfile repository name %q is duplicated", name)
		}
		repoNames[name] = url
	}
	releaseNames := map[string]struct{}{}
	for idx, release := range result.Releases {
		name := strings.TrimSpace(release.Name)
		if name == "" {
			return result, fmt.Errorf("Helmfile release %d requires a name", idx+1)
		}
		if _, exists := releaseNames[name]; exists {
			return result, fmt.Errorf("Helmfile release name %q is duplicated", name)
		}
		releaseNames[name] = struct{}{}
		if strings.TrimSpace(release.Chart) == "" {
			return result, fmt.Errorf("Helmfile release %q requires a chart", name)
		}
		for _, value := range release.Values {
			switch v := value.(type) {
			case string:
				if strings.TrimSpace(v) == "" {
					return result, fmt.Errorf("Helmfile release %q has an empty values path", name)
				}
			case map[string]interface{}:
				if len(v) == 0 {
					return result, fmt.Errorf("Helmfile release %q has an empty inline values map", name)
				}
			default:
				return result, fmt.Errorf("Helmfile release %q has unsupported values entry %T", name, value)
			}
		}
	}
	return result, nil
}

func HelmfileRepositoryURL(input HelmfileInput, chartRef string) (string, bool) {
	parts := strings.SplitN(strings.TrimSpace(chartRef), "/", 2)
	if len(parts) != 2 {
		return "", false
	}
	for _, repo := range input.Repositories {
		if strings.TrimSpace(repo.Name) == parts[0] {
			return strings.TrimSpace(repo.URL), true
		}
	}
	return "", false
}
