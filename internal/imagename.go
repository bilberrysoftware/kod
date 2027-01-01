/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"strings"

	"kod/types"
)

func joinValuesPath(parentPath, key string) string {
	if parentPath == "" {
		return key
	}
	return parentPath + "." + key
}

func addImageNameTagHint(chartDef types.HelmChart, parentPath, imageName, tag, tagPath string, containers *[]types.ContainerImage, hints *types.HintsFile) error {
	imageChildValues := map[string]interface{}{
		"repository": imageName,
		"tag":        tag,
	}
	firstHint := len(hints.Images)
	if err := FindContainerImagesByImageChildValues(chartDef, parentPath, &imageChildValues, containers, hints); err != nil {
		return err
	}
	for idx := firstHint; idx < len(hints.Images); idx++ {
		hint := &hints.Images[idx]
		hint.RegistryPath = "imageName./"
		hint.RepositoryPath = "imageName"
		hint.TagPath = tagPath
	}
	return nil
}

// FindContainerImagesByImageNameAndTag supports the older Helm convention of
// COMPONENT.imageName plus imageTag (default Chart.AppVersion) and an optional
// initContainerImageTag sharing the same imageName. It also captures
// COMPONENT.imagePullSecrets in the same section.
func FindContainerImagesByImageNameAndTag(chartDef types.HelmChart, parentPath string, valuesMap *map[string]interface{}, containers *[]types.ContainerImage, hints *types.HintsFile) error {
	for key, value := range *valuesMap {
		if value == nil {
			continue
		}
		valueMap, ok := value.(map[string]interface{})
		if !ok {
			continue
		}
		valuePath := joinValuesPath(parentPath, key)
		if imageNameValue, exists := valueMap["imageName"]; exists && imageNameValue != nil {
			imageName := imageValueAsString(imageNameValue)
			if imageName != "" {
				imageTag := ""
				if tagValue, exists := valueMap["imageTag"]; exists {
					imageTag = imageValueAsString(tagValue)
				}
				if imageTag == "" {
					imageTag = strings.TrimSpace(chartDef.AppVersion)
				}
				if err := addImageNameTagHint(chartDef, valuePath, imageName, imageTag, "imageTag", containers, hints); err != nil {
					return err
				}
				if initTagValue, exists := valueMap["initContainerImageTag"]; exists {
					initTag := imageValueAsString(initTagValue)
					if initTag == "" {
						initTag = imageTag
					}
					if err := addImageNameTagHint(chartDef, valuePath, imageName, initTag, "initContainerImageTag", containers, hints); err != nil {
						return err
					}
				}
				if ipsEl, exists := valueMap["imagePullSecrets"]; exists {
					AppendImagePullSecretsHint(ipsEl, valuePath+".imagePullSecrets", hints)
				}
			}
		}
		if err := FindContainerImagesByImageNameAndTag(chartDef, valuePath, &valueMap, containers, hints); err != nil {
			return err
		}
	}
	return nil
}
