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

	"kod/types"

	"gopkg.in/yaml.v3"
)

// ResolvedSubchart describes how a parent chart dependency is located in the
// source chart and where it should be placed in the kod package charts folder.
type ResolvedSubchart struct {
	SourceDirName     string
	SourcePath        string
	PackageKey        string
	ExactVersion      string
	PackageFolderName string
}

// ResolveSubchartDependency resolves alias/name folder placement and the exact
// bundled chart version (including for wildcard dependency constraints).
func ResolveSubchartDependency(chartCopyPath string, dep types.HelmChartDependency) (ResolvedSubchart, error) {
	resolved := ResolvedSubchart{}
	candidates := []string{}
	if alias := strings.TrimSpace(dep.Alias); alias != "" {
		candidates = append(candidates, alias)
	}
	if name := strings.TrimSpace(dep.Name); name != "" && name != strings.TrimSpace(dep.Alias) {
		candidates = append(candidates, name)
	}
	for _, candidate := range candidates {
		candidatePath := filepath.Join(chartCopyPath, "charts", candidate)
		if info, err := os.Stat(candidatePath); err == nil && info.IsDir() {
			resolved.SourceDirName = candidate
			resolved.SourcePath = candidatePath
			break
		}
	}
	if resolved.SourcePath == "" {
		return resolved, fmt.Errorf("dependency chart folder not found for name %q alias %q in %s/charts", dep.Name, dep.Alias, chartCopyPath)
	}

	chartDef := types.HelmChart{}
	chartYaml, err := os.ReadFile(filepath.Join(resolved.SourcePath, "Chart.yaml"))
	if err != nil {
		return resolved, fmt.Errorf("error reading dependency Chart.yaml at %s: %w", resolved.SourcePath, err)
	}
	if err := yaml.Unmarshal(chartYaml, &chartDef); err != nil {
		return resolved, fmt.Errorf("error parsing dependency Chart.yaml at %s: %w", resolved.SourcePath, err)
	}

	resolved.PackageKey = strings.TrimSpace(dep.Alias)
	if resolved.PackageKey == "" {
		resolved.PackageKey = strings.TrimSpace(dep.Name)
	}
	if resolved.PackageKey == "" {
		resolved.PackageKey = strings.TrimSpace(chartDef.Name)
	}
	if resolved.PackageKey == "" {
		return resolved, fmt.Errorf("dependency in %s has no usable name or alias", chartCopyPath)
	}
	resolved.ExactVersion = strings.TrimSpace(chartDef.Version)
	if resolved.ExactVersion == "" {
		resolved.ExactVersion = strings.TrimSpace(dep.Version)
	}
	if resolved.ExactVersion == "" {
		return resolved, fmt.Errorf("dependency %q in %s has no exact version in Chart.yaml or parent dependency", resolved.PackageKey, chartCopyPath)
	}
	folderKey := strings.TrimSpace(dep.Name)
	if folderKey == "" {
		folderKey = strings.TrimSpace(chartDef.Name)
	}
	if folderKey == "" {
		folderKey = resolved.PackageKey
	}
	resolved.PackageFolderName = fmt.Sprintf("%s-%s", folderKey, resolved.ExactVersion)
	return resolved, nil
}
