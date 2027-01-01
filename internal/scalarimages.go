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

// NormaliseInternalDefaultsWrapper flattens Helm charts that keep user-facing
// defaults under _internal_defaults_do_not_set and promote them at render
// time. Detection and generated override paths then target the normal values
// tree rather than the internal wrapper. Caller-supplied values at the top
// level take precedence over the wrapped defaults.
func NormaliseInternalDefaultsWrapper(valuesMap map[string]interface{}) map[string]interface{} {
	if valuesMap == nil {
		return valuesMap
	}
	wrapper, exists := valuesMap["_internal_defaults_do_not_set"]
	if !exists {
		return valuesMap
	}
	defaults, ok := wrapper.(map[string]interface{})
	if !ok {
		return valuesMap
	}
	root := make(map[string]interface{}, len(valuesMap))
	for key, value := range valuesMap {
		if key != "_internal_defaults_do_not_set" {
			root[key] = value
		}
	}
	return MergeMaps(defaults, root)
}

// FindContainerImagesByHubTagScalarImage detects chart values using the
// Istio-style convention where a short image name (for example "pilot" or
// "proxyv2") is combined with a hub and tag. The effective hub and tag are
// inherited down the values tree, so global.proxy.image can use global.hub and
// global.tag while a top-level image can use either top-level or global values.
func FindContainerImagesByHubTagScalarImage(chartDef types.HelmChart, parentPath string, valuesMap *map[string]interface{}, containers *[]types.ContainerImage, hints *types.HintsFile) error {
	if valuesMap == nil {
		return nil
	}
	root := *valuesMap
	rootHub := hubTagScalarValue(root["hub"])
	rootTag := hubTagScalarValue(root["tag"])
	if global, ok := root["global"].(map[string]interface{}); ok {
		if rootHub == "" {
			rootHub = hubTagScalarValue(global["hub"])
		}
		if rootTag == "" {
			rootTag = hubTagScalarValue(global["tag"])
		}
	}
	return walkHubTagScalarImages(chartDef, parentPath, valuesMap, rootHub, rootTag, containers, hints)
}

// hubTagScalarValue accepts only scalar hub/tag values. Charts may use the same
// key names for structured values (for example Traefik's hub and oci_meta
// image maps); those must not be inherited as hub/tag strings.
func hubTagScalarValue(value interface{}) string {
	switch value.(type) {
	case string, float64, float32, int, int64:
		return imageValueAsString(value)
	default:
		return ""
	}
}

func walkHubTagScalarImages(chartDef types.HelmChart, parentPath string, valuesMap *map[string]interface{}, inheritedHub, inheritedTag string, containers *[]types.ContainerImage, hints *types.HintsFile) error {
	values := *valuesMap
	hub := inheritedHub
	if currentHub := hubTagScalarValue(values["hub"]); currentHub != "" {
		hub = currentHub
	}
	tag := inheritedTag
	if currentTag := hubTagScalarValue(values["tag"]); currentTag != "" {
		tag = currentTag
	}
	if imageEl, exists := values["image"]; exists {
		if imageName, ok := imageEl.(string); ok {
			imageName = strings.TrimSpace(imageName)
			if imageName != "" && imageName != "auto" && !strings.Contains(imageName, "/") {
				if hub != "" && tag != "" {
					if err := addHubTagScalarImageHint(chartDef, parentPath, "image", hub, imageName, tag, containers, hints); err != nil {
						return err
					}
				} else {
					fmt.Println(" - Scalar image", imageName, "at", joinValuesPath(parentPath, "image"), "has no complete hub/tag; skipping")
				}
			}
		}
	}
	for key, value := range values {
		if key == "image" || key == "hub" || key == "tag" {
			continue
		}
		if child, ok := value.(map[string]interface{}); ok {
			if err := walkHubTagScalarImages(chartDef, joinValuesPath(parentPath, key), &child, hub, tag, containers, hints); err != nil {
				return err
			}
		}
	}
	return nil
}

func addHubTagScalarImageHint(chartDef types.HelmChart, parentPath, imageKey, hub, imageName, tag string, containers *[]types.ContainerImage, hints *types.HintsFile) error {
	fullRepository := strings.TrimRight(strings.TrimSpace(hub), "/") + "/" + strings.TrimSpace(imageName)
	imageChildValues := map[string]interface{}{
		"repository": fullRepository,
		"tag":        tag,
	}
	firstHint := len(hints.Images)
	if err := FindContainerImagesByImageChildValues(chartDef, parentPath, &imageChildValues, containers, hints); err != nil {
		return err
	}
	for idx := firstHint; idx < len(hints.Images); idx++ {
		hint := &hints.Images[idx]
		hint.RegistryPath = imageKey + "./"
		hint.RepositoryPath = imageKey
		hint.TagPath = imageKey + ".:"
		hint.DigestPath = ""
	}
	return nil
}

// FindContainerImagesBySnakeCaseImageName detects the snake_case image_name,
// image_version and optional image_tag convention, plus snake_case
// image_pull_secrets arrays. Kiali uses this convention for both its image and
// pull secrets.
func FindContainerImagesBySnakeCaseImageName(chartDef types.HelmChart, parentPath string, valuesMap *map[string]interface{}, containers *[]types.ContainerImage, hints *types.HintsFile) error {
	if valuesMap == nil {
		return nil
	}
	return walkSnakeCaseImageNames(chartDef, parentPath, valuesMap, containers, hints)
}

func walkSnakeCaseImageNames(chartDef types.HelmChart, parentPath string, valuesMap *map[string]interface{}, containers *[]types.ContainerImage, hints *types.HintsFile) error {
	values := *valuesMap
	if imageNameEl, exists := values["image_name"]; exists {
		if imageName, ok := imageNameEl.(string); ok && strings.TrimSpace(imageName) != "" {
			tagKey := "image_version"
			imageTag := imageValueAsString(values["image_version"])
			if imageTag == "" {
				if candidate := imageValueAsString(values["image_tag"]); candidate != "" {
					imageTag = candidate
					tagKey = "image_tag"
				}
			}
			if imageTag == "" {
				imageTag = strings.TrimSpace(chartDef.AppVersion)
			}
			imageChildValues := map[string]interface{}{
				"repository": strings.TrimSpace(imageName),
				"tag":        imageTag,
			}
			firstHint := len(hints.Images)
			if err := FindContainerImagesByImageChildValues(chartDef, parentPath, &imageChildValues, containers, hints); err != nil {
				return err
			}
			for idx := firstHint; idx < len(hints.Images); idx++ {
				hint := &hints.Images[idx]
				hint.RegistryPath = "image_name./"
				hint.RepositoryPath = "image_name"
				hint.TagPath = tagKey
				hint.DigestPath = ""
			}
		}
	}
	if pullSecretsEl, exists := values["image_pull_secrets"]; exists && pullSecretsEl != nil {
		AppendStringImagePullSecretsHint(pullSecretsEl, joinValuesPath(parentPath, "image_pull_secrets"), hints)
	}
	for key, value := range values {
		if key == "image_name" || key == "image_pull_secrets" {
			continue
		}
		if child, ok := value.(map[string]interface{}); ok {
			if err := walkSnakeCaseImageNames(chartDef, joinValuesPath(parentPath, key), &child, containers, hints); err != nil {
				return err
			}
		}
	}
	return nil
}

// AppendStringImagePullSecretsHint records an image_pull_secrets value path
// whose chart template expects a list of strings rather than a list of
// {name: ...} objects.
func AppendStringImagePullSecretsHint(ipsEl interface{}, path string, hints *types.HintsFile) {
	if ipsEl == nil || hints == nil || path == "" {
		return
	}
	ipsh := types.SecretHint{
		SecretArrayPath:   path,
		SecretArrayFormat: types.SecretArrayFormatStrings,
		PackagedSecrets:   []types.SecretReference{},
	}
	switch value := ipsEl.(type) {
	case []string:
		for _, secretName := range value {
			if secretName != "" {
				ipsh.PackagedSecrets = append(ipsh.PackagedSecrets, types.SecretReference{Name: secretName})
			}
		}
	case []interface{}:
		for _, item := range value {
			if element, ok := item.(string); ok && element != "" {
				ipsh.PackagedSecrets = append(ipsh.PackagedSecrets, types.SecretReference{Name: element})
			} else if elementMap, ok := item.(map[string]interface{}); ok {
				if name, ok := elementMap["name"].(string); ok && name != "" {
					ipsh.PackagedSecrets = append(ipsh.PackagedSecrets, types.SecretReference{Name: name})
				}
			}
		}
	case string:
		if strings.TrimSpace(value) != "" {
			ipsh.PackagedSecrets = append(ipsh.PackagedSecrets, types.SecretReference{Name: strings.TrimSpace(value)})
		}
	}
	hints.ImagePullSecrets = append(hints.ImagePullSecrets, ipsh)
}
