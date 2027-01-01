/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/
package cmd

import (
	"strings"

	"kod/internal"
	"kod/types"
)

func containerImageReference(ctr types.ContainerImage) string {
	registry := strings.TrimSpace(ctr.Registry)
	repository := strings.TrimSpace(ctr.Repository)
	tag := strings.TrimSpace(ctr.Tag)
	ref := repository
	if registry != "" {
		ref = registry + "/" + repository
	}
	if tag != "" {
		ref += ":" + tag
	}
	return ref
}

// validateContainerTagList applies the default no-latest-tag policy to package
// container entries. digestsEnabled reflects whether deployment values will
// include the recorded digest (false for --no-digests).
func validateContainerTagList(containers []types.ContainerImage, digestsEnabled, allowLatest bool) error {
	for _, ctr := range containers {
		digest := ""
		if digestsEnabled {
			digest = ctr.Digest
		}
		if err := internal.ValidateContainerTagPolicy(containerImageReference(ctr), ctr.Tag, digest, "", allowLatest); err != nil {
			return err
		}
	}
	return nil
}

func validateLocalOverlayContainerTags(local types.KodPackageLocal, digestsEnabled, allowLatest bool) error {
	containers := make([]types.ContainerImage, 0, len(local.Containers))
	for _, ctr := range local.Containers {
		containers = append(containers, ctr.Local)
	}
	return validateContainerTagList(containers, digestsEnabled, allowLatest)
}
