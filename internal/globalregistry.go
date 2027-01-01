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

// FindGlobalImageRegistryOverride returns a non-empty global.imageRegistry or
// global.image.registry value, which charts use to override the registry of
// their component container images.
func FindGlobalImageRegistryOverride(valuesMap map[string]interface{}) string {
	globalValue, ok := valuesMap["global"]
	if !ok || globalValue == nil {
		return ""
	}
	global, ok := globalValue.(map[string]interface{})
	if !ok {
		return ""
	}
	if registryValue, ok := global["imageRegistry"]; ok && registryValue != nil {
		if registry, ok := registryValue.(string); ok {
			if trimmed := strings.TrimSpace(registry); trimmed != "" {
				return trimmed
			}
		}
	}
	return findNestedGlobalImageRegistryOverride(global)
}

func findNestedGlobalImageRegistryOverride(global map[string]interface{}) string {
	imageValue, ok := global["image"]
	if !ok || imageValue == nil {
		return ""
	}
	image, ok := imageValue.(map[string]interface{})
	if !ok {
		return ""
	}
	// Some charts (for example Argo CD) use global.image as an actual image
	// block with a repository and tag. Only a registry-only global.image map
	// is a global registry override.
	if repository, ok := image["repository"]; ok && repository != nil {
		if strings.TrimSpace(fmt.Sprint(repository)) != "" {
			return ""
		}
	}
	registryValue, ok := image["registry"]
	if !ok || registryValue == nil {
		return ""
	}
	registry, ok := registryValue.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(registry)
}

// IsNestedGlobalImageRegistryOverride reports whether the chart uses the
// Kyverno-style global.image.registry value rather than global.imageRegistry.
func IsNestedGlobalImageRegistryOverride(valuesMap map[string]interface{}) bool {
	globalValue, ok := valuesMap["global"]
	if !ok || globalValue == nil {
		return false
	}
	global, ok := globalValue.(map[string]interface{})
	if !ok {
		return false
	}
	if registryValue, ok := global["imageRegistry"]; ok && registryValue != nil {
		if registry, ok := registryValue.(string); ok && strings.TrimSpace(registry) != "" {
			return false
		}
	}
	return findNestedGlobalImageRegistryOverride(global) != ""
}

// ApplyNestedGlobalImageRegistryOverride applies a chart's global.image.registry
// value to component images that do not declare their own registry. Hints are
// pointed at the per-image registry path so deploy-time registry overrides take
// precedence over the chart's global value.
func ApplyNestedGlobalImageRegistryOverride(registry string, containers *[]types.ContainerImage, hints *types.HintsFile) {
	registry = strings.TrimSpace(registry)
	if registry == "" {
		return
	}
	if hints != nil {
		for idx := range hints.Images {
			hint := &hints.Images[idx]
			if hint.RegistryPath == "registry" {
				continue
			}
			previous := hint.PackagedImage
			hint.PackagedImage.Registry = registry
			hint.RegistryPath = "registry"
			if containers != nil {
				for cIdx := range *containers {
					container := &(*containers)[cIdx]
					if container.Registry == previous.Registry && container.Repository == previous.Repository && container.Tag == previous.Tag && container.Digest == previous.Digest {
						container.Registry = registry
					}
				}
			}
		}
	}
}

// ApplyGlobalImageRegistryOverride applies a chart's global.imageRegistry override
// to the images and hints discovered by the existing detection routines.
func ApplyGlobalImageRegistryOverride(registry string, containers *[]types.ContainerImage, hints *types.HintsFile) {
	registry = strings.TrimSpace(registry)
	if registry == "" {
		return
	}
	for idx := range *containers {
		(*containers)[idx].Registry = registry
	}
	if hints != nil {
		for idx := range hints.Images {
			hints.Images[idx].PackagedImage.Registry = registry
		}
	}
}

// ApplyGlobalImageRegistryOverrideToChildren propagates a parent chart's
// global.imageRegistry override to its already-processed dependency charts.
func ApplyGlobalImageRegistryOverrideToChildren(registry string, result *types.HelmChartProcessingResult) {
	if strings.TrimSpace(registry) == "" || result == nil {
		return
	}
	for idx := range result.Children {
		child := &result.Children[idx]
		ApplyGlobalImageRegistryOverride(registry, &child.Containers, &child.HintsFile)
		ApplyGlobalImageRegistryOverrideToChildren(registry, child)
	}
}
