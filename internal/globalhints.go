/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package internal

import (
	"strings"

	"kod/types"
)

// HasRootGlobalImagePullSecretsHint reports whether the root hints contain the
// root-level global.imagePullSecrets declaration.
func HasRootGlobalImagePullSecretsHint(hints *types.HintsFile) bool {
	if hints == nil {
		return false
	}
	for _, secretHint := range hints.ImagePullSecrets {
		if isRootGlobalImagePullSecretsPath(secretHint.SecretArrayPath) ||
			isRootGlobalImagePullSecretsPath(secretHint.SecretNamePath) ||
			isRootGlobalImagePullSecretsPath(secretHint.EnabledFlagPath) {
			return true
		}
	}
	return false
}

func isRootGlobalImagePullSecretsPath(path string) bool {
	return path == "global.imagePullSecrets" || strings.HasPrefix(path, "global.imagePullSecrets.")
}

func isDependencyGlobalImagePullSecretsHint(secretHint types.SecretHint) bool {
	for _, path := range []string{secretHint.SecretArrayPath, secretHint.SecretNamePath, secretHint.EnabledFlagPath} {
		if strings.Contains(path, ".global.imagePullSecrets") {
			return true
		}
	}
	return false
}

func isDependencyGlobalImageRegistryHint(hint types.ContainerImageHint) bool {
	if hint.ParentPath == "" {
		return false
	}
	if hint.RegistryPath == "global.imageRegistry" || hint.RepositoryPath == "global.imageRegistry" ||
		hint.TagPath == "global.imageRegistry" || hint.DigestPath == "global.imageRegistry" {
		return true
	}
	return strings.Contains(hint.ParentPath, "global.imageRegistry")
}

// NormaliseDependencyGlobalHints removes dependency-level copies of global
// image settings when the root chart already supplies the setting.
func NormaliseDependencyGlobalHints(hints *types.HintsFile, hasRootGlobalPullSecrets bool, hasRootGlobalRegistry bool) {
	if hints == nil {
		return
	}
	if hasRootGlobalPullSecrets {
		filteredSecrets := make([]types.SecretHint, 0, len(hints.ImagePullSecrets))
		for _, secretHint := range hints.ImagePullSecrets {
			if !isDependencyGlobalImagePullSecretsHint(secretHint) {
				filteredSecrets = append(filteredSecrets, secretHint)
			}
		}
		hints.ImagePullSecrets = filteredSecrets
	}
	if hasRootGlobalRegistry {
		filteredImages := make([]types.ContainerImageHint, 0, len(hints.Images))
		for _, hint := range hints.Images {
			if !isDependencyGlobalImageRegistryHint(hint) {
				filteredImages = append(filteredImages, hint)
			}
		}
		hints.Images = filteredImages
	}
}
