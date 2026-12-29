package internal

import (
	"strings"

	"kod/types"
)

// FindGlobalImageRegistryOverride returns a non-empty global.imageRegistry value,
// which charts use to override the registry of their component container images.
func FindGlobalImageRegistryOverride(valuesMap map[string]interface{}) string {
	globalValue, ok := valuesMap["global"]
	if !ok || globalValue == nil {
		return ""
	}
	global, ok := globalValue.(map[string]interface{})
	if !ok {
		return ""
	}
	registryValue, ok := global["imageRegistry"]
	if !ok || registryValue == nil {
		return ""
	}
	registry, ok := registryValue.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(registry)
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
